//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"testing"
	"time"
)

type continuationACPDelayedFrame struct {
	started chan struct{}
	release chan struct{}
}

func (frame continuationACPDelayedFrame) MarshalJSON() ([]byte, error) {
	close(frame.started)
	<-frame.release
	return []byte(`{"method":"session/prompt"}`), nil
}

func TestSessionContinuationACPReservationFencesAlreadyPreparingWriter(t *testing.T) {
	client, input, _ := acpPipeClient(t)
	frame := continuationACPDelayedFrame{started: make(chan struct{}), release: make(chan struct{})}
	done := make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	go func() { done <- client.writeContext(ctx, frame) }()
	select {
	case <-frame.started:
	case <-ctx.Done():
		t.Fatal("ordinary writer did not begin preparation")
	}
	_, err := client.reserveContinuationACP(continuationNativeBinding{Driver: "acp", Preset: "codebuddy", NativeSessionID: "native"}, 1)
	close(frame.release)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, errContinuationSourceBusy) || input.calls.Load() != 0 {
			t.Fatalf("prepared writer crossed the final input fence: %v, writes=%d", err, input.calls.Load())
		}
	case <-ctx.Done():
		t.Fatal("prepared writer waited on reserved stdin")
	}
}

func TestSessionContinuationACPReservationInvalidatesBeforeCallbacks(t *testing.T) {
	wire := newContinuationACPWire(t)
	updates := make(chan struct{}, 1)
	wire.client.setHooks(acpHooks{update: func(acpUpdate) { updates <- struct{}{} }})
	record := []byte(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"native","update":{"sessionUpdate":"agent_message_chunk"}}}`)
	if _, err := wire.output.Write(append(record, '\n')); err != nil {
		t.Fatal(err)
	}
	select {
	case <-wire.input.failed:
	case <-time.After(time.Second):
		t.Fatal("native work did not invalidate reservation before dispatch")
	}
	wire.client.mu.Lock()
	err := wire.client.checkContinuationACP(wire.input)
	wire.client.mu.Unlock()
	if err == nil {
		t.Fatal("unexpected native work did not invalidate input")
	}
	select {
	case <-updates:
		t.Fatal("invalid target event reached UI")
	default:
	}
	wire.assertFenced(t)
}

func TestSessionContinuationACPReservationRejectsDuplicateResponse(t *testing.T) {
	wire := newContinuationACPWire(t)
	wire.client.mu.Lock()
	wire.input.id, wire.input.written = 41, true
	wire.client.mu.Unlock()
	record := []byte(`{"jsonrpc":"2.0","id":41,"result":{"stopReason":"end_turn"}}`)
	if wire.client.observeContinuationACP(record) || wire.client.observeContinuationACP(record) {
		t.Fatal("private response reached ordinary dispatch")
	}
	wire.client.mu.Lock()
	invalid, replies := wire.input.invalid, len(wire.input.response)
	wire.client.mu.Unlock()
	if !invalid || replies != 1 {
		t.Fatalf("duplicate reply = invalid:%v replies:%d", invalid, replies)
	}
}
