//go:build !js

package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"example.com/pideck/internal/remotewire"
)

func TestRemoteReadResponseMustFinish(t *testing.T) {
	testRemoteReadResponseMustFinish(t, tcpRemoteReadServer, false)
}

func tcpRemoteReadServer(t *testing.T, handler http.Handler) (string, http.RoundTripper) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server.URL, nil
}

func testRemoteReadResponseMustFinish(t *testing.T, serve remoteReadServer, parallel bool) {
	slots := make(chan struct{}, 2)
	for _, mode := range []string{"complete", "truncated", "cancel", "parent-deadline", "client-deadline"} {
		for _, decode := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/decode=%v", mode, decode), func(t *testing.T) {
				if parallel {
					t.Parallel()
					slots <- struct{}{}
					// Release after the case's server and transport cleanup.
					t.Cleanup(func() { <-slots })
				}
				parentLimit := 5 * time.Second
				if mode == "parent-deadline" {
					parentLimit = time.Second
				}
				ctx, cancel := context.WithTimeout(context.Background(), parentLimit)
				defer cancel()
				var received atomic.Int32
				handlerDone := make(chan struct{})
				address, transport := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					defer close(handlerDone)
					if r.Method != http.MethodGet || r.URL.Path != "/api/state" || r.Header.Get("Authorization") != "Bearer first" {
						t.Errorf("received method=%s path=%s authorization matches=%v", r.Method, r.URL.Path, r.Header.Get("Authorization") == "Bearer first")
					}
					received.Add(1)
					const reply = `{"host":"desk"}`
					length := len(reply)
					if mode != "complete" {
						length++
					}
					w.Header().Set("Content-Length", strconv.Itoa(length))
					w.Header().Set(remotewire.TokenHeader, "rotated")
					_, _ = io.WriteString(w, reply)
					w.(http.Flusher).Flush()
					if mode != "complete" && mode != "truncated" {
						<-r.Context().Done()
					}
				}))
				client, _, err := newRemoteClient(address, "first")
				if err != nil {
					t.Fatal(err)
				}
				defer client.close()
				client.http.Transport = transport
				traceRemoteRead(t, client)
				if mode == "client-deadline" {
					client.http.Timeout = time.Second
				}
				headersSeen := false
				client.onToken = func(string) {
					// Rotation runs after the headers arrive and before ReadAll.
					headersSeen = true
					switch mode {
					case "cancel":
						cancel()
					case "parent-deadline":
						<-ctx.Done()
					case "client-deadline":
						<-handlerDone
					}
				}
				out := struct{ Host string }{Host: "unchanged"}
				var output any
				if decode {
					output = &out
				}
				err = client.get(ctx, "/api/state", output)
				t.Logf("get result err=%v parent=%v headers=%v received=%d", err, ctx.Err(), headersSeen, received.Load())
				if !headersSeen || received.Load() != 1 {
					t.Fatalf("response headers=%v requests=%d, want true and 1", headersSeen, received.Load())
				}
				var want error
				switch mode {
				case "truncated":
					want = io.ErrUnexpectedEOF
				case "cancel":
					want = context.Canceled
				case "parent-deadline", "client-deadline":
					want = context.DeadlineExceeded
				}
				if !errors.Is(err, want) {
					t.Fatalf("response read error = %v, want %v", err, want)
				}
				wantHost := "unchanged"
				if decode && mode == "complete" {
					wantHost = "desk"
				}
				if out.Host != wantHost {
					t.Fatalf("decoded host = %q, want %q without publishing an incomplete response", out.Host, wantHost)
				}
				if client.currentToken() != "rotated" {
					t.Fatal("response-header token rotation was lost")
				}
			})
		}
	}
}

func TestRemoteReadResponseRetryIsBounded(t *testing.T) {
	testRemoteReadResponseRetryIsBounded(t, tcpRemoteReadServer, false)
}

func testRemoteReadResponseRetryIsBounded(t *testing.T, serve remoteReadServer, parallel bool) {
	slots := make(chan struct{}, 2)
	for _, mode := range []string{"recover", "persistent", "cancel", "parent-deadline", "auth"} {
		t.Run(mode, func(t *testing.T) {
			if parallel {
				t.Parallel()
				slots <- struct{}{}
				// Queue before creating deadlines and hold the slot through HTTP cleanup.
				t.Cleanup(func() { <-slots })
			}
			limit := 5 * time.Second
			if mode == "parent-deadline" {
				limit = time.Second
			}
			ctx, cancel := context.WithTimeout(context.Background(), limit)
			defer cancel()
			var received atomic.Int32
			address, transport := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempt := received.Add(1)
				token := "first"
				if attempt > 1 {
					token = "rotated"
				}
				if r.Method != http.MethodGet || r.URL.Path != "/api/state" || r.Header.Get("Authorization") != "Bearer "+token {
					t.Errorf("attempt %d changed read path or authorization", attempt)
				}
				w.Header().Set(remotewire.TokenHeader, "rotated")
				reply := `{"host":"discarded","version":"tainted"}`
				length := len(reply) + 1
				if mode == "recover" && attempt == 2 {
					reply = `{"host":"desk"}`
					length = len(reply)
				}
				w.Header().Set("Content-Length", strconv.Itoa(length))
				if mode == "auth" {
					w.WriteHeader(http.StatusUnauthorized)
				}
				_, _ = io.WriteString(w, reply)
				w.(http.Flusher).Flush()
				if mode == "cancel" || mode == "parent-deadline" {
					<-r.Context().Done()
				}
			}))
			client, _, err := newRemoteClient(address, "first")
			if err != nil {
				t.Fatal(err)
			}
			defer client.close()
			client.http.Transport = transport
			traceRemoteRead(t, client)
			client.onToken = func(string) {
				switch mode {
				case "cancel":
					cancel()
				case "parent-deadline":
					<-ctx.Done()
				}
			}
			snap, err := client.stateContext(ctx)
			t.Logf("state result err=%v parent=%v received=%d", err, ctx.Err(), received.Load())
			var want error
			wantCount := int32(1)
			wantHost := ""
			switch mode {
			case "recover":
				wantCount, wantHost = 2, "desk"
			case "persistent":
				want, wantCount = io.ErrUnexpectedEOF, 2
			case "cancel":
				want = context.Canceled
			case "parent-deadline":
				want = context.DeadlineExceeded
			case "auth":
				want = errRemoteAuth
			}
			if !errors.Is(err, want) {
				t.Errorf("state read error = %v, want %v", err, want)
			}
			if received.Load() != wantCount {
				t.Errorf("read attempts = %d, want %d", received.Load(), wantCount)
			}
			if snap.Host != wantHost || snap.Version != "" {
				t.Errorf("snapshot host=%q version=%q, want host=%q without fields from a failed response", snap.Host, snap.Version, wantHost)
			}
			if client.currentToken() != "rotated" {
				t.Fatal("retry lost response-header token rotation")
			}
		})
	}
}
