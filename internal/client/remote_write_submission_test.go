//go:build !js

package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestRemoteWriteSubmissionStagesDoNotReplay(t *testing.T) {
	slots := make(chan struct{}, 2)
	for _, mode := range []string{"complete", "dial-recover", "dial-persistent", "upload-close", "accepted-close", "accepted-cancel", "accepted-deadline"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			slots <- struct{}{}
			// Queue before creating deadlines and hold the slot through HTTP cleanup.
			t.Cleanup(func() { <-slots })
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			var dials, received, accepted atomic.Int32
			var uploaded, written atomic.Int64
			input := map[string]string{"text": strings.Repeat("x", 64<<10)}
			payload, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			address, base := pipeRemoteReadServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				received.Add(1)
				if r.Method != http.MethodPost || r.URL.Path != "/api/sessions/dial-session/prompt" || r.Header.Get("Authorization") != "Bearer test-token" || r.Header.Get("Content-Type") != "application/json" {
					t.Error("write changed method, path or request headers")
				}
				if mode == "upload-close" {
					// Consume only a prefix of a body larger than the transport's
					// buffers, then cut the connection without sending headers.
					prefix := make([]byte, 32)
					n, err := io.ReadFull(r.Body, prefix)
					uploaded.Add(int64(n))
					if err != nil || string(prefix) != string(payload[:32]) {
						t.Errorf("upload prefix bytes=%d error=%v", n, err)
					}
				} else {
					body, err := io.ReadAll(r.Body)
					uploaded.Add(int64(len(body)))
					if err != nil || string(body) != string(payload) {
						t.Errorf("submitted body bytes=%d error=%v", len(body), err)
						return
					}
					accepted.Add(1)
				}
				switch mode {
				case "upload-close", "accepted-close":
					conn, _, err := w.(http.Hijacker).Hijack()
					if err != nil {
						t.Errorf("hijack before response headers: %v", err)
						return
					}
					_ = conn.Close()
				case "accepted-cancel", "accepted-deadline":
					if mode == "accepted-cancel" {
						cancel()
					}
					<-r.Context().Done()
				default:
					_, _ = io.WriteString(w, `{"id":"applied"}`)
				}
			}))
			transport := base.(*http.Transport)
			dial := transport.DialContext
			transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				attempt := dials.Add(1)
				if mode == "dial-persistent" || (mode == "dial-recover" && attempt == 1) {
					return nil, &net.OpError{Op: "dial", Net: network, Err: syscall.ECONNREFUSED}
				}
				conn, err := dial(ctx, network, address)
				if err != nil {
					return nil, err
				}
				return &remoteWriteSubmissionConn{Conn: conn, written: &written}, nil
			}
			client, _, err := newRemoteClient(address, "test-token")
			if err != nil {
				t.Fatal(err)
			}
			defer client.close()
			client.ctx, client.http.Transport = ctx, transport
			traceRemoteRead(t, client)
			limit := 3 * time.Second
			if mode == "accepted-deadline" {
				limit = time.Second
			}
			out := struct{ ID string }{ID: "unchanged"}
			err = client.postWithin("/api/sessions/dial-session/prompt", input, &out, limit)
			wantDials, wantReceived, wantAccepted := int32(1), int32(1), int32(1)
			wantBytes, wantID := int64(len(payload)), "unchanged"
			switch mode {
			case "complete", "dial-recover":
				wantID = "applied"
				if mode == "dial-recover" {
					wantDials = 2
				}
				if err != nil {
					t.Errorf("successful submission: %v", err)
				}
			case "dial-persistent":
				wantDials, wantReceived, wantAccepted, wantBytes = 2, 0, 0, 0
				if !errors.Is(err, syscall.ECONNREFUSED) {
					t.Errorf("dial error = %v, want connection refused", err)
				}
			case "upload-close":
				wantAccepted, wantBytes = 0, 32
				if err == nil || written.Load() <= 0 || written.Load() >= int64(len(payload)) {
					t.Errorf("partial upload error=%v wire bytes=%d payload bytes=%d, want failure before the complete body was written", err, written.Load(), len(payload))
				}
			case "accepted-close":
				if !errors.Is(err, io.EOF) {
					t.Errorf("lost response headers error = %v, want EOF", err)
				}
			case "accepted-cancel":
				if !errors.Is(err, context.Canceled) {
					t.Errorf("accepted cancellation = %v, want context canceled", err)
				}
			case "accepted-deadline":
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("accepted timeout = %v, want deadline exceeded", err)
				}
			}
			t.Logf("write stage=%s error=%v dials=%d received=%d accepted=%d consumed=%d written=%d output=%s", mode, err, dials.Load(), received.Load(), accepted.Load(), uploaded.Load(), written.Load(), out.ID)
			if dials.Load() != wantDials || received.Load() != wantReceived || accepted.Load() != wantAccepted || uploaded.Load() != wantBytes || out.ID != wantID {
				t.Errorf("submission dials=%d received=%d accepted=%d consumed=%d output=%q, want %d/%d/%d/%d/%q", dials.Load(), received.Load(), accepted.Load(), uploaded.Load(), out.ID, wantDials, wantReceived, wantAccepted, wantBytes, wantID)
			}
		})
	}
}

type remoteWriteSubmissionConn struct {
	net.Conn
	written *atomic.Int64
}

func (conn *remoteWriteSubmissionConn) Write(p []byte) (int, error) {
	n, err := conn.Conn.Write(p)
	conn.written.Add(int64(n))
	return n, err
}
