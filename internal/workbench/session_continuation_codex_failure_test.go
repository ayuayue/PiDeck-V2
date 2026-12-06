//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

func TestSessionContinuationCodexOpenRejectsDifferentWorkspace(t *testing.T) {
	t.Setenv("PIDECK_CONTINUATION_CODEX_FIXTURE", "wrong-cwd")
	cwd := t.TempDir()
	client, err := startExternalAgent(cwd, os.Args[0], []string{"-test.run=^TestSessionContinuationCodexProtocolFixture$"}, nil, &codexSession{}, acpHooks{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.stop)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if _, err := client.initializeContext(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.newSession(cwd); err == nil {
		t.Fatal("accepted a native thread in a different workspace")
	}
	if client.codexThreadID() != "" {
		t.Fatal("published the mismatched native thread")
	}
}

func TestSessionContinuationCodexAcknowledgementStorageFailureRetiresTransport(t *testing.T) {
	st, c, lease, client, binding, _ := continuationCodexFixture(t, "completed")
	var held *os.File
	var holdErr error
	client.setHooks(acpHooks{protocol: func(method string, _ time.Duration, _ error) {
		if method == "turn/start" {
			// The native response arrived; another metadata owner prevents
			// acknowledgement persistence without pretending delivery failed.
			held, holdErr = st.lockContinuationMetadata(context.Background(), c.Manifest.SessionID)
		}
	}})
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	got, result, err := st.sendContinuationCodex(ctx, c.token(), lease, client, binding, settledContinuationSource(c.Handoff.Generation))
	if held != nil {
		held.Close()
	}
	if holdErr != nil {
		t.Fatal(holdErr)
	}
	if !errors.Is(err, errContinuationLeaseBusy) || result.TurnID != "native-turn" || !client.isClosed() {
		t.Fatalf("ack storage failure: %+v, %v; closed=%v", result, err, client.isClosed())
	}
	h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
	if err != nil || h.Phase != continuationSending {
		t.Fatalf("persisted state: %+v, %v", h, err)
	}
	client.stop()
	select {
	case <-client.exited:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	// The synchronous send returned, and this checks that its process was reaped.
	recovered, err := st.recoverInterruptedContinuationSwitch(ctx, got.token(), func(ctx context.Context) error {
		select {
		case <-client.exited:
			return ctx.Err()
		default:
			return errContinuationSourceBusy
		}
	})
	if err != nil || recovered.Handoff.Phase != continuationDeliveryUnknown {
		t.Fatalf("unconfirmed durable acknowledgement recovery: %+v, %v", recovered.Handoff, err)
	}
}

func TestSessionContinuationCodexTargetReservationPrecedesSourceInspection(t *testing.T) {
	st, c, lease, client, binding, packet := continuationCodexFixture(t, "completed")
	inspect := func(context.Context) (continuationSourceState, error) {
		client.codex.mu.Lock()
		reserved := client.codex.active != nil
		client.codex.mu.Unlock()
		if !reserved {
			t.Error("target not reserved while checking source")
		}
		if _, err := client.codex.setOption(binding.NativeSessionID, "model", "other"); err == nil {
			t.Error("target settings changed while preparing send")
		}
		return continuationSourceState{}, errors.New("source inspection unavailable")
	}
	if _, _, err := st.sendContinuationCodex(context.Background(), c.token(), lease, client, binding, inspect); err == nil {
		t.Fatal("failed source inspection sent a prompt")
	}
	if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("turn/start was written: %v", err)
	}
	client.codex.mu.Lock()
	reserved := client.codex.active != nil
	client.codex.mu.Unlock()
	if reserved {
		t.Fatal("failed preflight leaked target turn reservation")
	}
}
