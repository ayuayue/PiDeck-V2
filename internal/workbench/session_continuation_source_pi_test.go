//go:build !js && !android && !ios

package workbench

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

type continuationPiWire struct {
	client *piClient
	input  chan map[string]any
	path   string
}

func newContinuationPiWire(t *testing.T) *continuationPiWire {
	t.Helper()
	conn, peer := net.Pipe()
	c := &piClient{in: conn, pending: make(map[string]chan response)}
	w := &continuationPiWire{client: c, input: make(chan map[string]any, 8), path: filepath.Join(t.TempDir(), "pi.jsonl")}
	done := make(chan struct{})
	go func() {
		defer close(done)
		scan := bufio.NewScanner(peer)
		for scan.Scan() {
			var cmd map[string]any
			if json.Unmarshal(scan.Bytes(), &cmd) == nil {
				w.input <- cmd
			}
		}
	}()
	t.Cleanup(func() {
		conn.Close()
		peer.Close()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("pi wire reader did not exit")
		}
	})
	return w
}

func (w *continuationPiWire) reserve(t *testing.T) *continuationPiSource {
	t.Helper()
	r, err := w.client.reserveContinuationPi(7, "pi-source", w.path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.release)
	return r
}

func (w *continuationPiWire) request(t *testing.T) map[string]any {
	t.Helper()
	select {
	case cmd := <-w.input:
		return cmd
	case <-time.After(time.Second):
		t.Fatal("expected pi request")
		return nil
	}
}

func (w *continuationPiWire) reply(cmd map[string]any, data any) {
	raw, _ := json.Marshal(map[string]any{"type": "response", "id": cmd["id"], "command": cmd["type"], "success": true, "data": data})
	w.client.dispatch(raw)
}

func (w *continuationPiWire) state() map[string]any {
	return map[string]any{"sessionId": "pi-source", "sessionFile": w.path, "isStreaming": false, "isCompacting": false, "pendingMessageCount": 0}
}

func TestSessionContinuationPiReservationFencesActualInput(t *testing.T) {
	w := newContinuationPiWire(t)
	r := w.reserve(t)
	for _, kind := range []string{"prompt", "steer", "follow_up", "bash", "set_model", "abort", "get_state"} {
		if err := w.client.call(map[string]any{"type": kind}, nil, time.Second); !errors.Is(err, errContinuationSourceBusy) {
			t.Fatalf("%s bypassed reservation: %v", kind, err)
		}
	}
	if err := w.client.write(map[string]any{"type": "extension_ui_response"}); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("UI response bypassed reservation: %v", err)
	}
	if err := w.client.callReserved(context.Background(), map[string]any{"type": "prompt"}, nil, time.Second, r); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatal("owner wrote a mutating command")
	}
	select {
	case cmd := <-w.input:
		t.Fatalf("blocked input reached wire: %v", cmd)
	default:
	}
	r.release()
	result := make(chan error, 1)
	go func() { result <- w.client.call(map[string]any{"type": "get_state"}, nil, time.Second) }()
	w.reply(w.request(t), w.state())
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}

func TestSessionContinuationPiInspectionDoesNotInventBackgroundProof(t *testing.T) {
	for _, field := range []string{"idle", "isStreaming", "isCompacting", "pendingMessageCount"} {
		t.Run(field, func(t *testing.T) {
			w := newContinuationPiWire(t)
			r := w.reserve(t)
			result := make(chan continuationSourceState, 1)
			errs := make(chan error, 1)
			go func() { state, err := r.inspect(context.Background()); result <- state; errs <- err }()
			cmd := w.request(t)
			state := w.state()
			if field == "pendingMessageCount" {
				state[field] = 2
			} else if field != "idle" {
				state[field] = true
			}
			w.reply(cmd, state)
			got := <-result
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
			if got.Generation != 7 || !got.Loaded || got.BackgroundKnown || !errors.Is(got.check(7), errContinuationSourceBusy) {
				t.Fatalf("unproven background allowed send: %+v", got)
			}
			if field == "pendingMessageCount" && !got.PendingRequests || (field == "isStreaming" || field == "isCompacting") && !got.Running {
				t.Fatalf("lost native busy state: %+v", got)
			}
		})
	}
}

func TestSessionContinuationPiEventsInvalidateBeforeCallback(t *testing.T) {
	for _, line := range []string{`{"type":"agent_start"}`, `{"type":"extension_ui_request","method":"setStatus","statusKey":"other"}`, `{"type":"future_event"}`, `broken`, `{"type":"response","id":"unowned","success":true}`} {
		t.Run(line, func(t *testing.T) {
			w := newContinuationPiWire(t)
			r := w.reserve(t)
			var callbacks atomic.Int32
			checkCallback := func() {
				w.client.mu.Lock()
				invalid := r.invalid
				w.client.mu.Unlock()
				if !invalid {
					t.Error("event reached UI callback before invalidation")
				}
				callbacks.Add(1)
			}
			w.client.setHooks(hooks{onEvent: func(piEvent) { checkCallback() }, onUI: func(uiRequest) { checkCallback() }})
			w.client.dispatch([]byte(line))
			if line == `{"type":"agent_start"}` && callbacks.Load() != 1 {
				t.Fatal("event was swallowed")
			}
			if _, err := r.inspect(context.Background()); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatalf("event did not invalidate source: %v", err)
			}
			if err := w.client.write(map[string]any{"type": "prompt"}); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatal("invalidation released input fence")
			}
		})
	}
}
