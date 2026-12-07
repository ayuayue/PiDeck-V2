//go:build !js

package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestRemoteWriteRetryRequiresDialFailure(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil"},
		{name: "auth", err: errRemoteAuth},
		{name: "eof", err: io.EOF},
		{name: "dial text only", err: errors.New("dial failed")},
		{name: "url contains dial", err: &url.Error{Op: "Post", URL: "http://desk/api/sessions/dial/prompt", Err: io.EOF}},
		{name: "host contains dial", err: &url.Error{Op: "Post", URL: "http://dial.example/api/sessions/a/prompt", Err: io.EOF}},
		{name: "read error contains dial", err: &net.OpError{Op: "read", Net: "tcp", Err: errors.New("dial socket closed")}},
		{name: "write error contains dial", err: &net.OpError{Op: "write", Net: "tcp", Err: errors.New("dial socket closed")}},
		{name: "dial refused", err: &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}, want: true},
		{name: "wrapped dial refused", err: fmt.Errorf("connect: %w", &url.Error{Op: "Post", URL: "http://desk/api/sessions/a/prompt", Err: &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}}), want: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := undialed(tt.err); got != tt.want {
				t.Fatalf("undialed(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

func TestRemoteWriteLostResponseIsNotReplayed(t *testing.T) {
	for _, id := range []string{"session-a", "dial-session"} {
		t.Run(id, func(t *testing.T) {
			var received atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil || r.Method != http.MethodPost || r.URL.Path != "/api/sessions/"+id+"/prompt" || string(body) != `{"text":"once"}` {
					t.Errorf("received method=%s path=%s body=%q error=%v", r.Method, r.URL.Path, body, err)
				}
				// Record acceptance before losing the response. A second request
				// represents the same non-idempotent command running twice.
				received.Add(1)
				conn, _, err := w.(http.Hijacker).Hijack()
				if err != nil {
					t.Errorf("hijack response: %v", err)
					return
				}
				_ = conn.Close()
			}))
			defer server.Close()
			client, _, err := newRemoteClient(server.URL, "test-token")
			if err != nil {
				t.Fatal(err)
			}
			defer client.close()
			if err := client.prompt(id, "once"); !errors.Is(err, io.EOF) {
				t.Fatalf("lost response error = %v, want EOF", err)
			}
			if got := received.Load(); got != 1 {
				t.Fatalf("accepted commands = %d, want 1 after losing the response", got)
			}
		})
	}
}

func TestRemoteWriteDialRetryIsBounded(t *testing.T) {
	for _, recover := range []bool{true, false} {
		t.Run(fmt.Sprintf("recover=%v", recover), func(t *testing.T) {
			var received, attempts atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil || r.Header.Get("Authorization") != "Bearer test-token" || string(body) != `{"text":"once"}` {
					t.Errorf("retry changed command or authorization: body=%q error=%v", body, err)
				}
				received.Add(1)
				w.WriteHeader(http.StatusNoContent)
			}))
			defer server.Close()
			transport := &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				if attempts.Add(1) == 1 || !recover {
					return nil, &net.OpError{Op: "dial", Net: network, Err: syscall.ECONNREFUSED}
				}
				return (&net.Dialer{}).DialContext(ctx, network, address)
			}}
			defer transport.CloseIdleConnections()
			client := &remoteClient{base: server.URL, token: "test-token", http: &http.Client{Transport: transport, Timeout: time.Second}}
			err := client.prompt("session-a", "once")
			wantReceived := int32(0)
			if recover {
				wantReceived = 1
				if err != nil {
					t.Fatalf("retry after an undialed request: %v", err)
				}
			} else if err == nil || !errors.Is(err, syscall.ECONNREFUSED) {
				t.Fatalf("persistent dial failure = %v, want connection refused", err)
			}
			if attempts.Load() != 2 || received.Load() != wantReceived {
				t.Fatalf("dial attempts=%d accepted commands=%d, want 2 and %d", attempts.Load(), received.Load(), wantReceived)
			}
		})
	}
}

func TestRemoteWriteRejectionIsNotReplayed(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusServiceUnavailable} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var received atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				received.Add(1)
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{"error":"refused"}`)
			}))
			defer server.Close()
			client, _, err := newRemoteClient(server.URL, "test-token")
			if err != nil {
				t.Fatal(err)
			}
			defer client.close()
			err = client.prompt("dial-session", "once")
			if status == http.StatusUnauthorized {
				if !errors.Is(err, errRemoteAuth) {
					t.Fatalf("rejected write error = %v, want auth error", err)
				}
			} else if err == nil || err.Error() != "refused" {
				t.Fatalf("rejected write error = %v, want refused", err)
			}
			if received.Load() != 1 {
				t.Fatalf("rejected commands = %d, want 1", received.Load())
			}
		})
	}
}

func TestRemoteWriteRetryStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var attempts atomic.Int32
	transport := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
		attempts.Add(1)
		cancel()
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
	}}
	defer transport.CloseIdleConnections()
	client := &remoteClient{base: "http://desk.invalid", http: &http.Client{Transport: transport}, ctx: ctx}
	if err := client.prompt("session-a", "once"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled retry error = %v, want context canceled", err)
	}
	if attempts.Load() != 1 {
		t.Fatalf("canceled dial attempts = %d, want 1", attempts.Load())
	}
	if err := waitRemoteRetry(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled retry wait = %v, want context canceled", err)
	}
}
