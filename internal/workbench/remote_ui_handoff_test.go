//go:build !js && !android && !ios

package workbench

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func TestRemoteUIHandoff(t *testing.T) {
	for _, mode := range []string{"completed", "queued-timeout", "running-past-timeout"} {
		t.Run(mode, func(t *testing.T) {
			posts := make(chan func(), 1)
			cx := core.NewRoot(core.RootOptions{CheckCommits: true, Post: func(fn func()) { posts <- fn }})
			t.Cleanup(cx.Dispose)
			a := &app{cx: cx}
			var calls int
			var completed atomic.Bool
			type result struct{ ok, completed bool }
			returned := make(chan result, 1)
			go func() {
				ok := a.withUI(func() {
					calls++
					if mode == "running-past-timeout" {
						// Exercise the real three-second boundary after admission.
						timer := time.NewTimer(4 * time.Second)
						defer timer.Stop()
						<-timer.C
					}
					completed.Store(true)
				})
				returned <- result{ok: ok, completed: completed.Load()}
			}()
			var post func()
			select {
			case post = <-posts:
			case <-time.After(5 * time.Second):
				t.Fatal("UI callback was not posted")
			}
			await := func() result {
				t.Helper()
				select {
				case got := <-returned:
					return got
				case <-time.After(5 * time.Second):
					t.Fatal("UI handoff did not return")
					return result{}
				}
			}
			if mode == "queued-timeout" {
				got := await()
				if got.ok || got.completed {
					t.Fatalf("queued timeout returned %+v, want false before execution", got)
				}
				post()
				if calls != 0 || completed.Load() {
					t.Fatalf("expired callback executed: calls=%d completed=%v", calls, completed.Load())
				}
				return
			}
			// Only this goroutine creates, drives and disposes the graph.
			post()
			got := await()
			if !got.ok || !got.completed || calls != 1 {
				t.Fatalf("admitted callback returned %+v calls=%d, want completed exactly once", got, calls)
			}
		})
	}
}
