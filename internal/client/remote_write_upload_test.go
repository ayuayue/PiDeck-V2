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
	"testing"
	"time"
)

func TestRemoteWriteUploadCancellationDoesNotReplay(t *testing.T) {
	slots := make(chan struct{}, 2)
	for _, mode := range []string{"cancel", "parent-deadline", "request-deadline"} {
		t.Run(mode, func(t *testing.T) {
			if mode != "cancel" {
				t.Parallel()
				slots <- struct{}{}
				// Release after this scenario's HTTP server and transport cleanup.
				t.Cleanup(func() { <-slots })
			}
			parentLimit, requestLimit := 5*time.Second, 3*time.Second
			if mode == "parent-deadline" {
				parentLimit = time.Second
			}
			if mode == "request-deadline" {
				requestLimit = time.Second
			}
			ctx, cancel := context.WithTimeout(context.Background(), parentLimit)
			defer cancel()
			var dials, received atomic.Int32
			var consumed, written atomic.Int64
			input := map[string]string{"text": strings.Repeat("x", 64<<10)}
			payload, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			release, handlerDone := make(chan struct{}), make(chan struct{})
			address, base := pipeRemoteReadServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if received.Add(1) != 1 {
					t.Error("stalled upload was replayed")
					return
				}
				defer close(handlerDone)
				if r.Method != http.MethodPost || r.URL.Path != "/api/sessions/dial-session/prompt" || r.Header.Get("Authorization") != "Bearer test-token" || r.Header.Get("Content-Type") != "application/json" {
					t.Error("upload changed method, path or request headers")
				}
				prefix := make([]byte, 32)
				n, err := io.ReadFull(r.Body, prefix)
				consumed.Add(int64(n))
				if err != nil || string(prefix) != string(payload[:32]) {
					t.Errorf("upload prefix bytes=%d error=%v", n, err)
					return
				}
				conn, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Errorf("hijack stalled upload: %v", err)
					return
				}
				defer conn.Close()
				if mode == "cancel" {
					cancel()
				}
				// Keep the peer open and stop consuming the body until after
				// postWithin returns; server closure must not cause its error.
				<-release
			}))
			t.Cleanup(func() {
				close(release)
				if received.Load() == 0 {
					return
				}
				select {
				case <-handlerDone:
				case <-time.After(5 * time.Second):
					t.Error("stalled upload handler did not release its connection")
				}
			})
			transport := base.(*http.Transport)
			dial := transport.DialContext
			transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
				dials.Add(1)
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
			out := struct{ ID string }{ID: "unchanged"}
			err = client.postWithin("/api/sessions/dial-session/prompt", input, &out, requestLimit)
			wantErr := context.DeadlineExceeded
			if mode == "cancel" {
				wantErr = context.Canceled
			}
			t.Logf("upload stage=%s error=%v parent=%v dials=%d received=%d consumed=%d written=%d output=%s", mode, err, ctx.Err(), dials.Load(), received.Load(), consumed.Load(), written.Load(), out.ID)
			if !errors.Is(err, wantErr) || dials.Load() != 1 || received.Load() != 1 || consumed.Load() != 32 || written.Load() <= 0 || written.Load() >= int64(len(payload)) || out.ID != "unchanged" {
				t.Errorf("stalled upload result error=%v dials=%d received=%d consumed=%d written=%d output=%q, want %v, 1/1/32, partial write and unchanged output", err, dials.Load(), received.Load(), consumed.Load(), written.Load(), out.ID, wantErr)
			}
			if mode == "request-deadline" && ctx.Err() != nil {
				t.Errorf("request deadline canceled parent: %v", ctx.Err())
			}
			if mode == "parent-deadline" && !errors.Is(ctx.Err(), context.DeadlineExceeded) {
				t.Errorf("parent deadline error = %v", ctx.Err())
			}
			select {
			case <-handlerDone:
				t.Error("server released the upload before client cancellation returned")
			default:
			}
		})
	}
}
