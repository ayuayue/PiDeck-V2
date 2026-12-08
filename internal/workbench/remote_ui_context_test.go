//go:build !js && !android && !ios

package workbench

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func TestRemoteUIContextCancellation(t *testing.T) {
	for _, mode := range []string{"already-canceled", "queued-cancel", "queued-deadline", "canceled-at-admission", "running-cancel"} {
		t.Run(mode, func(t *testing.T) {
			posts := make(chan func(), 1)
			cx := core.NewRoot(core.RootOptions{CheckCommits: true, Post: func(fn func()) { posts <- fn }})
			t.Cleanup(cx.Dispose)
			a := &app{cx: cx}
			limit := 5 * time.Second
			if mode == "queued-deadline" {
				limit = 100 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(context.Background(), limit)
			defer cancel()
			if mode == "already-canceled" {
				cancel()
			}
			var calls int
			var completed atomic.Bool
			type result struct{ ok, completed bool }
			returned := make(chan result, 1)
			go func() {
				ok := a.withUIContext(ctx, func() {
					calls++
					if mode == "running-cancel" {
						cancel()
						// Cancellation must not hand captures back while this callback owns them.
						select {
						case <-returned:
							t.Error("running UI callback returned before completion")
						case <-time.After(100 * time.Millisecond):
						}
					}
					completed.Store(true)
				})
				returned <- result{ok: ok, completed: completed.Load()}
			}()
			await := func() result {
				t.Helper()
				select {
				case got := <-returned:
					return got
				case <-time.After(time.Second):
					t.Fatal("canceled UI handoff did not return")
					return result{}
				}
			}
			if mode == "already-canceled" {
				got := await()
				if got.ok || got.completed || len(posts) != 0 {
					t.Fatalf("already canceled handoff=%+v posts=%d", got, len(posts))
				}
				return
			}
			var post func()
			select {
			case post = <-posts:
			case <-time.After(time.Second):
				t.Fatal("UI callback was not posted")
			}
			if mode == "canceled-at-admission" || mode == "running-cancel" {
				if mode == "canceled-at-admission" {
					cancel()
				}
				post()
				got := await()
				wantCompleted := mode == "running-cancel"
				if got.ok || got.completed != wantCompleted || completed.Load() != wantCompleted {
					t.Fatalf("admission handoff=%+v completed=%v", got, completed.Load())
				}
			} else {
				if mode == "queued-cancel" {
					cancel()
				}
				got := await()
				post()
				if got.ok || got.completed || completed.Load() {
					t.Fatalf("queued cancellation handoff=%+v completed=%v", got, completed.Load())
				}
			}
			wantCalls := 0
			if mode == "running-cancel" {
				wantCalls = 1
			}
			if calls != wantCalls {
				t.Fatalf("business callback calls=%d, want %d", calls, wantCalls)
			}
		})
	}
}
