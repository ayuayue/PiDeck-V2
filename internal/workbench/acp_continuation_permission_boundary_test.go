//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"testing"
	"time"
)

func TestSessionContinuationACPPermissionExpiresWithoutLateWrite(t *testing.T) {
	for _, mode := range []string{"cancel", "disconnect", "foreign-event", "concurrent", "terminal-while-pending", "handler-error", "unknown-choice", "mutated-options", "retirement-revoked"} {
		t.Run(mode, func(t *testing.T) {
			wire := newContinuationACPWire(t)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			arrived, release, returned := make(chan acpPermission, 1), make(chan struct{}), make(chan struct{})
			t.Cleanup(func() {
				select {
				case <-release:
				default:
					close(release)
				}
			})
			frame, done := startContinuationPermissionPrompt(t, wire, ctx, func(_ context.Context, req acpPermission) (string, error) {
				arrived <- req
				<-release // Deliberately model an uncooperative, late UI callback.
				defer close(returned)
				if mode == "handler-error" {
					return "", errors.New("permission UI failed")
				}
				if mode == "mutated-options" {
					req.Options[0].ID = "invented"
					return "invented", nil
				}
				if mode == "unknown-choice" {
					return "invented", nil
				}
				return "yes", nil
			})
			wire.emit(t, continuationPermissionFrame(71))
			var req acpPermission
			select {
			case req = <-arrived:
			case <-time.After(time.Second):
				t.Fatal("handler not reached")
			}
			switch mode {
			case "retirement-revoked":
				wire.input.revoked.Store(true)
				close(release)
			case "cancel":
				cancel()
			case "disconnect":
				wire.output.Close()
			case "foreign-event":
				wire.emit(t, map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "foreign"}})
			case "concurrent":
				wire.emit(t, continuationPermissionFrame(72))
			case "terminal-while-pending":
				wire.emit(t, map[string]any{"jsonrpc": "2.0", "id": frame["id"], "result": map[string]any{"stopReason": "end_turn"}})
			default:
				close(release)
			}
			waitContinuationPermissionPrompt(t, done, false)
			select {
			case <-req.Done:
			case <-time.After(time.Second):
				t.Fatal("expired permission still live")
			}
			select {
			case <-release:
			default:
				close(release)
			}
			select {
			case <-returned:
			case <-time.After(time.Second):
				t.Fatal("late callback did not return")
			}
			if wire.client.in.(*acpBlockedInput).calls.Load() != 1 {
				t.Fatal("late permission wrote another record")
			}
			if !wire.client.isClosed() {
				t.Fatal("failed permission did not retire input")
			}
			wire.assertFenced(t)
		})
	}
}

func TestSessionContinuationACPPermissionRejectsReplayAndExcessRequests(t *testing.T) {
	for _, mode := range []string{"replay", "limit"} {
		t.Run(mode, func(t *testing.T) {
			wire := newContinuationACPWire(t)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, done := startContinuationPermissionPrompt(t, wire, ctx, func(context.Context, acpPermission) (string, error) { return "no", nil })
			wire.emit(t, continuationPermissionFrame(71))
			wire.request(t)
			id := 71
			if mode == "limit" {
				wire.client.mu.Lock()
				for n := 0; n < 128; n++ {
					wire.input.permissionIDs[n] = true
				}
				wire.client.mu.Unlock()
				id = 1000
			}
			wire.emit(t, continuationPermissionFrame(id))
			waitContinuationPermissionPrompt(t, done, false)
			if wire.client.in.(*acpBlockedInput).calls.Load() != 2 {
				t.Fatal("replayed or excessive permission was answered")
			}
		})
	}
}

type continuationPermissionWriter struct {
	io.WriteCloser
	calls   atomic.Int32
	second  chan struct{}
	partial bool
}

func (w *continuationPermissionWriter) Write(p []byte) (int, error) {
	if w.calls.Add(1) == 2 {
		close(w.second)
		if w.partial {
			return 3, nil
		}
	}
	return w.WriteCloser.Write(p)
}

func TestSessionContinuationACPPermissionBlockedOrPartialResponseRetiresInput(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(fmt.Sprint(partial), func(t *testing.T) {
			wire := newContinuationACPWire(t)
			probe := &continuationPermissionWriter{WriteCloser: wire.client.in, second: make(chan struct{}), partial: partial}
			wire.client.in = probe
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_, done := startContinuationPermissionPrompt(t, wire, ctx, func(context.Context, acpPermission) (string, error) { return "yes", nil })
			wire.emit(t, continuationPermissionFrame(71))
			select {
			case <-probe.second:
			case <-time.After(time.Second):
				t.Fatal("permission response write did not start")
			}
			if !partial {
				cancel()
			}
			err := waitContinuationPermissionPrompt(t, done, false)
			want := error(context.Canceled)
			if partial {
				want = io.ErrShortWrite
			}
			if !errors.Is(err, want) || probe.calls.Load() != 2 || !wire.client.isClosed() {
				t.Fatalf("permission write was retried or left open: %v", err)
			}
			wire.assertFenced(t)
		})
	}
}

func TestSessionContinuationACPPermissionCancelledDecisionCannotWrite(t *testing.T) {
	wire := newContinuationACPWire(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, done := startContinuationPermissionPrompt(t, wire, ctx, func(context.Context, acpPermission) (string, error) { cancel(); return "yes", nil })
	wire.emit(t, continuationPermissionFrame(71))
	waitContinuationPermissionPrompt(t, done, false)
	if wire.client.in.(*acpBlockedInput).calls.Load() != 1 {
		t.Fatal("cancelled permission was written")
	}
}
