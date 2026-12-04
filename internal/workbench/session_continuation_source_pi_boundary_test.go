//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestSessionContinuationPiRejectsUnverifiedState(t *testing.T) {
	for _, field := range []string{"isStreaming", "isCompacting", "pendingMessageCount", "sessionId", "sessionFile", "negative-count", "wrong-session", "wrong-file", "wrong-type", "null-bool", "null-data", "wrong-command"} {
		t.Run(field, func(t *testing.T) {
			w := newContinuationPiWire(t)
			r := w.reserve(t)
			done := make(chan error, 1)
			go func() { _, err := r.inspect(context.Background()); done <- err }()
			cmd := w.request(t)
			state := w.state()
			switch field {
			case "negative-count":
				state["pendingMessageCount"] = -1
			case "wrong-session":
				state["sessionId"] = "other"
			case "wrong-file":
				state["sessionFile"] = w.path + ".other"
			case "wrong-type":
				state["isStreaming"] = "false"
			case "null-bool":
				state["isStreaming"] = nil
			case "null-data":
				state = nil
			case "wrong-command":
				cmd["type"] = "set_model"
			default:
				delete(state, field)
			}
			w.reply(cmd, state)
			if err := <-done; err == nil {
				t.Fatal("unverified state accepted")
			}
		})
	}
}

func TestSessionContinuationPiReservationRejectsBusyTransport(t *testing.T) {
	for _, kind := range []string{"closed", "pending", "reload", "model-options", "owned", "invalid-generation", "invalid-session", "relative-file"} {
		t.Run(kind, func(t *testing.T) {
			w := newContinuationPiWire(t)
			generation, id, path := uint64(7), "pi-source", w.path
			switch kind {
			case "closed":
				w.client.closed = true
			case "pending":
				w.client.pending["old"] = make(chan response, 1)
			case "reload":
				w.client.resourceReload = &piResourceReload{}
			case "model-options":
				w.client.modelOptionsReply = make(chan []byte, 1)
			case "owned":
				w.reserve(t)
			case "invalid-generation":
				generation = 0
			case "invalid-session":
				id = "../other"
			case "relative-file":
				path = "relative.jsonl"
			}
			if _, err := w.client.reserveContinuationPi(generation, id, path); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatalf("busy/invalid reservation accepted: %v", err)
			}
		})
	}
}

func TestSessionContinuationPiLateOwnerCannotReleaseNewFence(t *testing.T) {
	w := newContinuationPiWire(t)
	old := w.reserve(t)
	old.release()
	current := w.reserve(t)
	old.release()
	if err := w.client.callReserved(context.Background(), map[string]any{"type": "get_state"}, nil, time.Second, old); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatal("old owner inspected newer reservation")
	}
	if err := w.client.write(map[string]any{"type": "prompt"}); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatal("old release cleared newer owner")
	}
	w.client.mu.Lock()
	same := w.client.continuationSource == current
	w.client.mu.Unlock()
	if !same {
		t.Fatal("new reservation lost")
	}
}

func TestSessionContinuationPiInspectionInvalidatesInFlight(t *testing.T) {
	for _, action := range []string{"event", "release", "shutdown", "cancel"} {
		t.Run(action, func(t *testing.T) {
			w := newContinuationPiWire(t)
			r := w.reserve(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { _, err := r.inspect(ctx); done <- err }()
			cmd := w.request(t)
			if _, err := r.inspect(ctx); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatal("parallel inspection was not rejected")
			}
			switch action {
			case "event":
				w.client.dispatch([]byte(`{"type":"message_update"}`))
			case "release":
				r.release()
			case "shutdown":
				w.client.shutdown(errors.New("fixture exit"))
			case "cancel":
				cancel()
			}
			w.reply(cmd, w.state())
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("changed source accepted idle response")
				}
			case <-time.After(time.Second):
				t.Fatal("inspection did not settle")
			}
		})
	}
}

type continuationPiEventOnMarshal struct{ emit func() }

func (v continuationPiEventOnMarshal) MarshalJSON() ([]byte, error) {
	v.emit()
	return json.RawMessage(`true`), nil
}

func TestSessionContinuationPiRechecksAtActualWrite(t *testing.T) {
	w := newContinuationPiWire(t)
	r := w.reserve(t)
	cmd := map[string]any{"type": "get_state", "test": continuationPiEventOnMarshal{emit: func() {
		w.client.dispatch([]byte(`{"type":"agent_start"}`))
	}}}
	if err := w.client.callReserved(context.Background(), cmd, nil, time.Second, r); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("event between registration and write was ignored: %v", err)
	}
	w.client.mu.Lock()
	pending := len(w.client.pending)
	w.client.mu.Unlock()
	if pending != 0 {
		t.Fatal("refused write leaked pending request")
	}
	select {
	case cmd := <-w.input:
		t.Fatalf("invalidated record reached wire: %v", cmd)
	default:
	}
}

func TestSessionContinuationPiIdleInspectionCannotClaimSending(t *testing.T) {
	st, c, target := continuationSwitchFixture(t)
	c = mustBindContinuationSwitch(t, st, c, target)
	lease := mustContinuationWriter(t, st, c)
	w := newContinuationPiWire(t)
	r, err := w.client.reserveContinuationPi(c.Handoff.Generation, "pi-source", w.path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.release()
	done := make(chan error, 1)
	go func() {
		_, err := st.claimContinuationSend(context.Background(), c.token(), lease, r.inspect)
		done <- err
	}()
	w.reply(w.request(t), w.state())
	if err := <-done; !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("idle pi state claimed sending without child/notification proof: %v", err)
	}
	h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
	if err != nil || h.Revision != c.Handoff.Revision || h.Phase != continuationTargetReady {
		t.Fatalf("refused inspection changed durable handoff: %v", err)
	}
}
