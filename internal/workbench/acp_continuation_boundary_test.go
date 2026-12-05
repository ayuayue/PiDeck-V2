//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"
)

func TestSessionContinuationACPPromptPreflightCannotClaim(t *testing.T) {
	for _, mode := range []string{"cancel", "foreign-owner", "generation", "selection", "image-capability", "invalid", "pending", "nil-owner", "nil-claim"} {
		t.Run(mode, func(t *testing.T) {
			wire := newContinuationACPWire(t)
			input, h := wire.input, wire.h
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			claims := 0
			claim := func() error { claims++; return nil }
			switch mode {
			case "cancel":
				cancel()
			case "foreign-owner":
				input = newContinuationACPWire(t).input
			case "generation":
				h.Generation++
			case "selection":
				h.Target.Profile = "different"
			case "image-capability":
				wire.client.imageSupported = false
			case "invalid":
				wire.client.observeContinuationACP([]byte(`{"jsonrpc":"2.0","method":"session/update"}`))
			case "pending":
				wire.client.pending[99] = make(chan acpResponse, 1)
			case "nil-owner":
				input = nil
			case "nil-claim":
				claim = nil
			}
			if _, err := wire.client.promptContinuationACP(ctx, input, h, claim); err == nil || claims != 0 {
				t.Fatalf("invalid input claimed sending: %v, claims=%d", err, claims)
			}
			if wire.client.in.(*acpBlockedInput).calls.Load() != 0 || wire.input.used {
				t.Fatal("preflight consumed or wrote input")
			}
			wire.assertFenced(t)
		})
	}
}

func TestSessionContinuationACPPromptClaimFailureKeepsReservation(t *testing.T) {
	wire := newContinuationACPWire(t)
	failed := errors.New("durable sending failed")
	if _, err := wire.client.promptContinuationACP(context.Background(), wire.input, wire.h, func() error { return failed }); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if wire.client.isClosed() || wire.input.used || wire.client.in.(*acpBlockedInput).calls.Load() != 0 {
		t.Fatal("failed claim wrote, consumed input, or retired its reservation")
	}
	wire.assertFenced(t)
}

func TestSessionContinuationACPPromptClaimWindowConsumesWithoutWrite(t *testing.T) {
	for _, mode := range []string{"cancel", "event"} {
		t.Run(mode, func(t *testing.T) {
			wire := newContinuationACPWire(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			_, err := wire.client.promptContinuationACP(ctx, wire.input, wire.h, func() error {
				if mode == "cancel" {
					cancel()
				} else {
					wire.client.observeContinuationACP([]byte(`{"jsonrpc":"2.0","method":"session/update"}`))
				}
				return nil
			})
			if err == nil || !wire.input.used || !wire.client.isClosed() || wire.client.in.(*acpBlockedInput).calls.Load() != 0 {
				t.Fatalf("claim window reopened input: %v", err)
			}
			wire.assertFenced(t)
		})
	}
}

func TestSessionContinuationACPPromptRejectsUncorrelatedProtocol(t *testing.T) {
	for _, mode := range []string{"malformed", "wrong-id", "wrong-version", "foreign-update", "invalid-update", "permission", "host-request", "empty-result", "unknown-stop", "error", "both-result-error", "disconnect"} {
		t.Run(mode, func(t *testing.T) {
			wire := newContinuationACPWire(t)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := wire.client.promptContinuationACP(ctx, wire.input, wire.h, func() error { return nil })
				done <- err
			}()
			frame := wire.request(t)
			record := map[string]any{"jsonrpc": "2.0", "id": frame["id"], "result": map[string]any{"stopReason": "end_turn"}}
			switch mode {
			case "malformed":
				wire.client.observeContinuationACP([]byte("not-json"))
			case "wrong-id":
				record["id"] = 123456
			case "wrong-version":
				record["jsonrpc"] = "3.0"
			case "foreign-update", "invalid-update":
				id := "foreign"
				if mode == "invalid-update" {
					id = "native"
				}
				record = map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": id}}
			case "permission", "host-request":
				method := "session/request_permission"
				if mode == "host-request" {
					method = "fs/read_text_file"
				}
				record = map[string]any{"jsonrpc": "2.0", "id": 70, "method": method, "params": map[string]any{"sessionId": "native"}}
			case "empty-result":
				record["result"] = map[string]any{}
			case "unknown-stop":
				record["result"] = map[string]any{"stopReason": "future"}
			case "error", "both-result-error":
				if mode == "error" {
					delete(record, "result")
				}
				record["error"] = map[string]any{"code": -32603, "message": "failed"}
			case "disconnect":
				wire.output.Close()
			}
			if mode != "malformed" && mode != "disconnect" {
				wire.emit(t, record)
			}
			select {
			case err := <-done:
				if err == nil || !wire.input.used || !wire.client.isClosed() {
					t.Fatalf("invalid native reply reopened delivery: %v", err)
				}
			case <-ctx.Done():
				t.Fatal("invalid reply did not fail promptly")
			}
			wire.assertFenced(t)
		})
	}
}

func TestSessionContinuationACPPromptBlockedOrPartialWriteConsumesPermission(t *testing.T) {
	for _, mode := range []string{"blocked", "partial"} {
		t.Run(mode, func(t *testing.T) {
			wire := newContinuationACPWire(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			input := wire.client.in.(*acpBlockedInput)
			if mode == "partial" {
				wire.client.in = &continuationPiShortWriter{WriteCloser: input}
			}
			done := make(chan error, 1)
			go func() {
				_, err := wire.client.promptContinuationACP(ctx, wire.input, wire.h, func() error { return nil })
				done <- err
			}()
			if mode == "blocked" {
				select {
				case <-input.started:
					cancel()
				case <-time.After(time.Second):
					t.Fatal("prompt did not start")
				}
			}
			select {
			case err := <-done:
				want := context.Canceled
				if mode == "partial" {
					want = io.ErrShortWrite
				}
				if !errors.Is(err, want) || !wire.input.used || !wire.client.isClosed() {
					t.Fatalf("interrupted write = %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("interrupted write stayed blocked")
			}
			wire.assertFenced(t)
		})
	}
}

func TestSessionContinuationACPReservationRejectsActiveWriter(t *testing.T) {
	client, writer, reader := acpPipeClient(t)
	done := make(chan error, 1)
	go func() { done <- client.write(map[string]any{"method": "existing"}) }()
	select {
	case <-writer.started:
	case <-time.After(time.Second):
		t.Fatal("existing writer did not start")
	}
	if _, err := client.reserveContinuationACP(continuationNativeBinding{Driver: "acp", Preset: "codebuddy", NativeSessionID: "native"}, 1); err == nil {
		t.Fatal("reserved input halfway through another record")
	}
	if _, err := bufioReadACPFrame(reader); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func bufioReadACPFrame(reader io.Reader) (map[string]any, error) {
	var frame map[string]any
	err := json.NewDecoder(reader).Decode(&frame)
	return frame, err
}
