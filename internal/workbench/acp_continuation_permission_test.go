//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"testing"
	"time"
)

func continuationPermissionFrame(id int) map[string]any {
	return map[string]any{"jsonrpc": "2.0", "id": id, "method": "session/request_permission", "params": map[string]any{
		"sessionId": "native", "toolCall": map[string]any{"toolCallId": "tool-1", "title": "Read project"},
		"options": []any{map[string]any{"optionId": "yes", "name": "Allow", "kind": "allow_once"}, map[string]any{"optionId": "no", "name": "Reject", "kind": "reject_once"}}}}
}

func startContinuationPermissionPrompt(t *testing.T, wire continuationACPWire, ctx context.Context, ask continuationACPPermissionHandler) (map[string]any, <-chan error) {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := wire.client.promptContinuationACPWithPermission(ctx, wire.input, wire.h, func() error { return nil }, ask)
		done <- err
	}()
	return wire.request(t), done
}

func waitContinuationPermissionPrompt(t *testing.T, done <-chan error, success bool) error {
	t.Helper()
	select {
	case err := <-done:
		if (err == nil) != success {
			t.Fatalf("permission prompt error = %v, want success %v", err, success)
		}
		return err
	case <-time.After(2 * time.Second):
		t.Fatal("permission prompt did not finish")
		return nil
	}
}

func TestSessionContinuationACPPermissionUsesOnlyExplicitOfferedDecision(t *testing.T) {
	for _, choice := range []string{"yes", "no", ""} {
		t.Run("choice="+choice, func(t *testing.T) {
			wire := newContinuationACPWire(t)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			requests := make(chan acpPermission, 2)
			frame, done := startContinuationPermissionPrompt(t, wire, ctx, func(ctx context.Context, req acpPermission) (string, error) {
				if req.SessionID != "native" || req.ToolID != "tool-1" || req.Title != "Read project" || len(req.Options) != 2 || req.Done == nil {
					return "", errors.New("lost permission identity or choices")
				}
				requests <- req
				return choice, nil
			})
			for _, id := range []int{71, 72} {
				wire.emit(t, continuationPermissionFrame(id))
				reply := wire.request(t)
				outcome := reply["result"].(map[string]any)["outcome"].(map[string]any)
				if reply["id"] != float64(id) || reply["method"] != nil || outcome["optionId"] != nil && outcome["optionId"] != choice {
					t.Fatalf("wrong permission reply: %+v", reply)
				}
				if choice == "" && outcome["outcome"] != "cancelled" || choice != "" && (outcome["outcome"] != "selected" || outcome["optionId"] != choice) {
					t.Fatalf("changed explicit decision: %+v", reply)
				}
				select {
				case req := <-requests:
					select {
					case <-req.Done:
					case <-time.After(time.Second):
						t.Fatal("decision lifetime was not closed")
					}
				case <-time.After(time.Second):
					t.Fatal("permission handler was not called")
				}
				wire.assertFenced(t)
			}
			wire.emit(t, map[string]any{"jsonrpc": "2.0", "id": frame["id"], "result": map[string]any{"stopReason": "end_turn"}})
			waitContinuationPermissionPrompt(t, done, true)
			wire.assertFenced(t)
		})
	}
}

func TestSessionContinuationACPPermissionRejectsInvalidFrames(t *testing.T) {
	for _, mode := range []string{"foreign", "no-tool", "no-options", "empty-option", "duplicate-option", "unknown-kind", "too-many-options", "ambiguous", "before-send", "after-reply"} {
		t.Run(mode, func(t *testing.T) {
			wire := newContinuationACPWire(t)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			called := make(chan struct{}, 1)
			ask := func(context.Context, acpPermission) (string, error) { called <- struct{}{}; return "yes", nil }
			if mode == "before-send" {
				raw := []byte(`{"jsonrpc":"2.0","id":71,"method":"session/request_permission"}`)
				wire.client.observeContinuationACP(raw)
				if _, err := wire.client.promptContinuationACPWithPermission(ctx, wire.input, wire.h, func() error { t.Error("claimed invalid input"); return nil }, ask); err == nil {
					t.Fatal("pre-send permission was accepted")
				}
				return
			}
			frame, done := startContinuationPermissionPrompt(t, wire, ctx, ask)
			record := continuationPermissionFrame(71)
			p := record["params"].(map[string]any)
			options := p["options"].([]any)
			switch mode {
			case "foreign":
				p["sessionId"] = "foreign"
			case "no-tool":
				p["toolCall"] = map[string]any{}
			case "no-options":
				delete(p, "options")
			case "empty-option":
				options[0].(map[string]any)["optionId"] = ""
			case "duplicate-option":
				options[1].(map[string]any)["optionId"] = "yes"
			case "unknown-kind":
				options[0].(map[string]any)["kind"] = "future"
			case "too-many-options":
				p["options"] = make([]any, 33)
			case "ambiguous":
				record["result"] = map[string]any{}
			case "after-reply":
				wire.emit(t, map[string]any{"jsonrpc": "2.0", "id": frame["id"], "result": map[string]any{"stopReason": "end_turn"}})
				waitContinuationPermissionPrompt(t, done, true)
			}
			wire.emit(t, record)
			if mode != "after-reply" {
				waitContinuationPermissionPrompt(t, done, false)
			} else {
				select {
				case <-wire.input.failed:
				case <-time.After(time.Second):
					t.Fatal("permission after terminal response kept its authority")
				}
			}
			select {
			case <-called:
				t.Fatal("invalid permission reached handler")
			default:
			}
			wire.assertFenced(t)
		})
	}
}
