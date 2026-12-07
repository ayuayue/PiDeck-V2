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

func TestRemoteWriteResponseMustFinish(t *testing.T) {
	for _, mode := range []string{"complete", "truncated", "cancel", "parent-deadline", "request-deadline"} {
		for _, decode := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/decode=%v", mode, decode), func(t *testing.T) {
				parentLimit := 5 * time.Second
				if mode == "parent-deadline" {
					parentLimit = time.Second
				}
				ctx, cancel := context.WithTimeout(context.Background(), parentLimit)
				defer cancel()
				var received atomic.Int32
				handlerDone := make(chan struct{})
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					defer close(handlerDone)
					body, err := io.ReadAll(r.Body)
					if err != nil || r.Method != http.MethodPost || r.URL.Path != "/api/sessions/dial-session/prompt" || r.Header.Get("Authorization") != "Bearer first" || string(body) != `{"text":"once"}` {
						t.Errorf("received method=%s path=%s body=%q error=%v", r.Method, r.URL.Path, body, err)
					}
					received.Add(1)
					const reply = `{"id":"applied"}`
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
				defer server.Close()
				client, _, err := newRemoteClient(server.URL, "first")
				if err != nil {
					t.Fatal(err)
				}
				defer client.close()
				client.ctx = ctx
				headersSeen := false
				client.onToken = func(string) {
					// Rotation runs after Do returns the response headers and
					// before ReadAll, so cancellation cannot fail in dialing.
					headersSeen = true
					switch mode {
					case "cancel":
						cancel()
					case "parent-deadline":
						<-ctx.Done()
					case "request-deadline":
						<-handlerDone
					}
				}
				out := struct{ ID string }{ID: "unchanged"}
				var output any
				if decode {
					output = &out
				}
				limit := 3 * time.Second
				if mode == "request-deadline" {
					limit = time.Second
				}
				err = client.postWithin("/api/sessions/dial-session/prompt", map[string]string{"text": "once"}, output, limit)
				if !headersSeen || received.Load() != 1 {
					t.Fatalf("response headers=%v accepted commands=%d, want true and 1", headersSeen, received.Load())
				}
				var want error
				switch mode {
				case "truncated":
					want = io.ErrUnexpectedEOF
				case "cancel":
					want = context.Canceled
				case "parent-deadline", "request-deadline":
					want = context.DeadlineExceeded
				}
				if !errors.Is(err, want) {
					t.Fatalf("response read error = %v, want %v", err, want)
				}
				wantID := "unchanged"
				if decode && mode == "complete" {
					wantID = "applied"
				}
				if out.ID != wantID {
					t.Fatalf("decoded ID = %q, want %q without publishing an incomplete response", out.ID, wantID)
				}
				if client.currentToken() != "rotated" {
					t.Fatal("response-header token rotation was lost")
				}
			})
		}
	}
}
