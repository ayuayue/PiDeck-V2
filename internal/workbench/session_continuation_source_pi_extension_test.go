//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func (w *continuationPiWire) status(value any) {
	var text *string
	if value != nil {
		raw, _ := json.Marshal(value)
		s := string(raw)
		text = &s
	}
	raw, _ := json.Marshal(uiRequest{Type: "extension_ui_request", Method: "setStatus", StatusKey: continuationPiStatusKey, StatusText: text})
	w.client.dispatch(raw)
}

func (w *continuationPiWire) advertise() {
	w.status(map[string]any{"version": 1, "kind": "available"})
}

type continuationPiInspectionResult struct {
	state continuationSourceState
	err   error
}

func startContinuationPiInspection(t *testing.T, r *continuationPiSource) <-chan continuationPiInspectionResult {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan continuationPiInspectionResult, 1)
	go func() { state, err := r.inspect(ctx); done <- continuationPiInspectionResult{state, err} }()
	return done
}

func (w *continuationPiWire) inspectionCommand(t *testing.T) map[string]any {
	t.Helper()
	state := w.request(t)
	if state["type"] != "get_state" {
		t.Fatalf("expected native identity check: %v", state)
	}
	w.reply(state, w.state())
	commands := w.request(t)
	if commands["type"] != "get_commands" {
		t.Fatalf("expected command discovery: %v", commands)
	}
	w.reply(commands, map[string]any{"commands": []map[string]string{{"name": continuationPiCommand, "source": "extension"}}})
	prompt := w.request(t)
	if prompt["type"] != "prompt" || !strings.HasPrefix(prompt["message"].(string), "/"+continuationPiCommand+" continuation-") {
		t.Fatalf("unexpected extension command: %v", prompt)
	}
	return prompt
}

func (w *continuationPiWire) inspection(prompt map[string]any) map[string]any {
	return map[string]any{"version": 1, "kind": "inspection", "requestID": strings.TrimPrefix(prompt["message"].(string), "/"+continuationPiCommand+" "),
		"sessionId": "pi-source", "sessionFile": w.path, "isIdle": true, "hasPendingMessages": false, "backgroundKnown": false, "freezeSupported": false}
}

func awaitContinuationPiInspection(t *testing.T, done <-chan continuationPiInspectionResult) continuationPiInspectionResult {
	t.Helper()
	select {
	case result := <-done:
		return result
	case <-time.After(time.Second):
		t.Fatal("continuation inspection did not finish")
		return continuationPiInspectionResult{}
	}
}

func TestSessionContinuationPiExtensionObservationKeepsUnknownBackground(t *testing.T) {
	for _, field := range []string{"idle", "running", "pending"} {
		t.Run(field, func(t *testing.T) {
			w := newContinuationPiWire(t)
			var uiCalls int
			w.client.setHooks(hooks{onUI: func(uiRequest) { uiCalls++ }})
			w.advertise()
			r := w.reserve(t)
			done := startContinuationPiInspection(t, r)
			cmd := w.inspectionCommand(t)
			snapshot := w.inspection(cmd)
			if field == "running" {
				snapshot["isIdle"] = false
			} else if field == "pending" {
				snapshot["hasPendingMessages"] = true
			}
			w.status(snapshot)
			w.reply(cmd, map[string]string{"disposition": "handled"})
			got := awaitContinuationPiInspection(t, done)
			if got.err != nil || got.state.Generation != 7 || !got.state.Loaded || got.state.BackgroundKnown ||
				!errors.Is(got.state.check(7), errContinuationSourceBusy) || uiCalls != 0 {
				t.Fatalf("invalid observation/coverage: %+v, UI calls %d", got, uiCalls)
			}
			if got.state.Running != (field == "running") || got.state.PendingRequests != (field == "pending") {
				t.Fatalf("lost extension foreground facts: %+v", got.state)
			}
			w.client.mu.Lock()
			invalid := r.invalid
			w.client.mu.Unlock()
			if invalid {
				t.Fatal("matching inspection invalidated source ownership")
			}
			if err := w.client.write(map[string]any{"type": "prompt"}); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatal("observation released the input fence")
			}
		})
	}
}

func TestSessionContinuationPiExtensionNeverSendsUnknownCommand(t *testing.T) {
	for _, rows := range [][]map[string]string{nil, {{"name": continuationPiCommand, "source": "skill"}},
		{{"name": continuationPiCommand + ":1", "source": "extension"}},
		{{"name": continuationPiCommand, "source": "extension"}, {"name": continuationPiCommand, "source": "extension"}},
		{{"name": continuationPiCommand, "source": "extension"}, {"name": continuationPiCommand, "source": "skill"}}} {
		w := newContinuationPiWire(t)
		w.advertise()
		r := w.reserve(t)
		done := startContinuationPiInspection(t, r)
		w.reply(w.request(t), w.state())
		cmd := w.request(t)
		if cmd["type"] != "get_commands" {
			t.Fatalf("discovery bypassed: %v", cmd)
		}
		w.reply(cmd, map[string]any{"commands": rows})
		if got := awaitContinuationPiInspection(t, done); !errors.Is(got.err, errContinuationSourceBusy) {
			t.Fatalf("unregistered command accepted: %+v", got)
		}
		select {
		case cmd := <-w.input:
			t.Fatalf("unknown slash command reached pi: %v", cmd)
		default:
		}
	}
}

func TestSessionContinuationPiExtensionRejectsInvalidStatus(t *testing.T) {
	for _, field := range []string{"version", "kind", "requestID", "sessionId", "sessionFile", "isIdle", "hasPendingMessages", "backgroundKnown", "freezeSupported", "missing", "duplicate", "event", "shutdown", "malformed", "oversized"} {
		t.Run(field, func(t *testing.T) {
			w := newContinuationPiWire(t)
			w.advertise()
			r := w.reserve(t)
			done := startContinuationPiInspection(t, r)
			cmd := w.inspectionCommand(t)
			snapshot := w.inspection(cmd)
			switch field {
			case "version":
				snapshot[field] = 2
			case "backgroundKnown", "freezeSupported":
				snapshot[field] = true
			case "isIdle", "hasPendingMessages":
				snapshot[field] = nil
			case "kind", "requestID", "sessionId", "sessionFile":
				snapshot[field] = "wrong"
			case "missing":
				// A successful command response without its status is not proof.
			case "shutdown":
				w.status(nil)
			case "malformed":
				w.status("not an inspection object")
			case "oversized":
				snapshot["padding"] = strings.Repeat("x", continuationPiMaxStatus)
			default:
				w.status(snapshot)
			}
			if field == "event" {
				w.client.dispatch([]byte(`{"type":"agent_start"}`))
			} else if field != "missing" && field != "shutdown" {
				w.status(snapshot)
			}
			w.reply(cmd, map[string]string{"disposition": "handled"})
			if got := awaitContinuationPiInspection(t, done); !errors.Is(got.err, errContinuationSourceBusy) {
				t.Fatalf("invalid inspection accepted: %+v", got)
			}
		})
	}
}

func TestSessionContinuationPiExtensionRequiresHandledCommand(t *testing.T) {
	w := newContinuationPiWire(t)
	w.advertise()
	r := w.reserve(t)
	done := startContinuationPiInspection(t, r)
	cmd := w.inspectionCommand(t)
	w.status(w.inspection(cmd))
	w.reply(cmd, map[string]string{"disposition": "started"})
	if got := awaitContinuationPiInspection(t, done); !errors.Is(got.err, errContinuationSourceBusy) {
		t.Fatalf("model-starting command accepted: %+v", got)
	}
}

func TestSessionContinuationPiExtensionRestrictsOwnerCommands(t *testing.T) {
	w := newContinuationPiWire(t)
	r := w.reserve(t)
	w.client.mu.Lock()
	r.probe = &continuationPiProbe{command: "prompt", message: "/" + continuationPiCommand + " continuation-1"}
	w.client.mu.Unlock()
	for _, cmd := range []map[string]any{{"type": "get_commands"}, {"type": "get_state"}, {"type": "prompt", "message": "user text"},
		{"type": "prompt", "message": r.probe.message, "images": []any{}}, {"type": "prompt", "message": r.probe.message, "streamingBehavior": "steer"}} {
		if err := w.client.callReserved(context.Background(), cmd, nil, time.Second, r); !errors.Is(err, errContinuationSourceBusy) {
			t.Fatalf("unexpected probe input allowed: %v: %v", cmd, err)
		}
	}
}

func TestSessionContinuationPiExtensionLateReplyRevokesNextInspection(t *testing.T) {
	w := newContinuationPiWire(t)
	w.advertise()
	r := w.reserve(t)
	done := startContinuationPiInspection(t, r)
	cmd := w.inspectionCommand(t)
	old := w.inspection(cmd)
	w.status(old)
	w.reply(cmd, map[string]string{"disposition": "handled"})
	if got := awaitContinuationPiInspection(t, done); got.err != nil {
		t.Fatal(got.err)
	}
	done = startContinuationPiInspection(t, r)
	next := w.inspectionCommand(t)
	w.status(old)
	w.reply(next, map[string]string{"disposition": "handled"})
	if got := awaitContinuationPiInspection(t, done); !errors.Is(got.err, errContinuationSourceBusy) {
		t.Fatalf("stale inspection accepted: %+v", got)
	}
}
