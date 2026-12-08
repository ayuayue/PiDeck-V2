//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/core"
)

func TestRemoteStateRequestCancellation(t *testing.T) {
	for _, mode := range []string{"completed", "already-canceled", "queued-cancel", "queued-deadline"} {
		t.Run(mode, func(t *testing.T) {
			posts := make(chan func(), 1)
			cx := core.NewRoot(core.RootOptions{CheckCommits: true, Post: func(fn func()) { posts <- fn }})
			t.Cleanup(cx.Dispose)
			a := &app{cx: cx, workspaces: core.NewSignalFunc(cx, []*workspace{}, nil)}
			h := (&remoteHost{app: a, token: "state-test-token"}).handler()
			limit := 5 * time.Second
			if mode == "queued-deadline" {
				limit = 100 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(context.Background(), limit)
			defer cancel()
			if mode == "already-canceled" {
				cancel()
			}
			req := httptest.NewRequest(http.MethodGet, "/api/state", nil).WithContext(ctx)
			req.Header.Set("Authorization", "Bearer state-test-token")
			rec := httptest.NewRecorder()
			done := make(chan struct{})
			go func() {
				defer close(done)
				h.ServeHTTP(rec, req)
			}()
			await := func() {
				t.Helper()
				select {
				case <-done:
				case <-time.After(5 * time.Second):
					t.Fatal("state handler did not return")
				}
			}
			if mode == "already-canceled" {
				select {
				case <-done:
				case post := <-posts:
					t.Error("already canceled state request posted UI work")
					post()
					await()
				case <-time.After(time.Second):
					t.Fatal("already canceled state request did not return")
				}
			} else {
				var post func()
				select {
				case post = <-posts:
				case <-time.After(5 * time.Second):
					t.Fatal("state UI work was not posted")
				}
				if mode == "completed" {
					post()
					await()
				} else {
					if mode == "queued-cancel" {
						cancel()
					}
					select {
					case <-done:
						// Drain only after return: canceled work must not read the graph.
						post()
					case <-time.After(time.Second):
						t.Error("canceled state request waited for UI admission")
						post()
						await()
					}
				}
			}
			if mode == "completed" {
				var got remotewire.Snapshot
				if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK || got.Name != "Pinica" {
					t.Fatalf("state response = %d %q, decode error=%v", rec.Code, rec.Body.String(), err)
				}
			} else if rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "" {
				t.Errorf("canceled state request wrote response: status=%d body=%q", rec.Code, rec.Body.String())
			}
		})
	}
}
