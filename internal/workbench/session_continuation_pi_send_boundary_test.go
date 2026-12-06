//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSessionContinuationPiSendRejectsUnprovenReceiptAndRetainsOwnership(t *testing.T) {
	for _, mode := range []string{"queued", "handled", "missing-disposition", "wrong-command", "rejected", "wrong-response", "duplicate-response", "malformed", "disconnect", "no-native", "no-user", "rewritten", "two-users", "wrong-header", "partial-native", "missing-image", "wrong-image", "wrong-mime", "hang", "ack-only"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, packet, commands := continuationPiSendFixture(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			type outcome struct {
				c   continuationSwitch
				err error
			}
			done := make(chan outcome, 1)
			go func() {
				updated, err := run.send(ctx, c.token(), settledContinuationSource(c.Handoff.Generation))
				done <- outcome{updated, err}
			}()
			if mode == "hang" || mode == "ack-only" {
				waitContinuationPiSendPacket(t, packet, run.client, mode == "ack-only")
				cancel()
			}
			got := <-done
			if got.err == nil || got.c.Handoff.Phase != continuationDeliveryUnknown || got.c.Handoff.NativeTurnID != "" {
				t.Fatalf("unproven receipt = %+v, %v", got.c, got.err)
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != continuationDeliveryUnknown || h.NativeTurnID != "" || !run.client.isClosed() {
				t.Fatalf("unknown was not durable or connection stayed usable: %+v, %v", h, err)
			}
			if _, err := run.send(context.Background(), got.c.token(), settledContinuationSource(c.Handoff.Generation)); err == nil {
				t.Fatal("unknown handoff was replayed")
			}
			other, err := st.acquireContinuationWriter(context.Background(), c.Manifest.SessionID, []continuationNativeBinding{c.Manifest.Segments[0].Binding})
			if err == nil {
				other.Close()
				t.Fatal("send failure released source writer")
			}
			other, err = st.acquireContinuationWriter(context.Background(), "other-target-owner", []continuationNativeBinding{run.binding})
			if err == nil {
				other.Close()
				t.Fatal("send failure released target writer")
			}
			log, err := os.ReadFile(commands)
			if err != nil || strings.Count(string(log), "prompt\n") != 1 {
				t.Fatalf("prompt replay = %q, %v", log, err)
			}
		})
	}
}

func TestSessionContinuationPiSendAcknowledgementStorageFailureRetiresTransport(t *testing.T) {
	st, c, run, _, commands := continuationPiSendFixture(t, "ack-save-failed")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	got, err := run.send(ctx, c.token(), settledContinuationSource(c.Handoff.Generation))
	if !errors.Is(err, errContinuationLeaseBusy) || got.Handoff.Phase != continuationSending || !run.client.isClosed() {
		t.Fatalf("native receipt without durable acceptance = %+v, %v", got, err)
	}
	h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
	if err != nil || h.Phase != continuationSending || h.NativeTurnID != "" {
		t.Fatalf("storage failure forged durable acknowledgement: %+v, %v", h, err)
	}
	if _, err := run.send(ctx, got.token(), settledContinuationSource(c.Handoff.Generation)); err == nil {
		t.Fatal("storage failure permitted replay")
	}
	if err := run.retire(ctx); err != nil {
		t.Fatal(err)
	}
	if err := run.lease.Close(); err != nil {
		t.Fatal(err)
	}
	recovered, err := st.recoverInterruptedContinuationSwitch(ctx, got.token(), run.senderStopped)
	if err != nil || recovered.Handoff.Phase != continuationDeliveryUnknown {
		t.Fatalf("stopped sender did not recover conservatively: %+v, %v", recovered, err)
	}
	log, err := os.ReadFile(commands)
	if err != nil || strings.Count(string(log), "prompt\n") != 1 {
		t.Fatalf("storage failure replay: %q, %v", log, err)
	}
}

func waitContinuationPiSendPacket(t *testing.T, packet string, client *piClient, replied bool) {
	t.Helper()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		_, err := os.Stat(packet)
		client.mu.Lock()
		p := client.continuationPrompt
		ready := p != nil && (!replied || p.replied)
		client.mu.Unlock()
		if err == nil && ready {
			return
		}
		select {
		case <-ticker.C:
		case <-timer.C:
			t.Fatal("pi did not reach the intended delivery boundary")
		}
	}
}

func TestSessionContinuationPiSendPreflightNeverPrompts(t *testing.T) {
	for _, action := range []string{"stale-token", "nil-inspector", "cancelled", "closed-lease", "released-input", "wrong-binding", "source-changed", "missing-source", "unknown-background", "source-busy", "profile-changed", "target-exists", "busy-before-send", "source-changes-in-inspection", "event-before-write", "release-before-write"} {
		t.Run(action, func(t *testing.T) {
			mode := "started"
			if action == "busy-before-send" {
				mode = action
			}
			st, c, run, packet, commands := continuationPiSendFixture(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			inspect := settledContinuationSource(c.Handoff.Generation)
			switch action {
			case "stale-token":
				c.Manifest.Revision++
			case "nil-inspector":
				inspect = nil
			case "cancelled":
				cancel()
			case "closed-lease":
				run.lease.Close()
			case "released-input":
				run.input.release()
			case "wrong-binding":
				run.binding.NativeSessionID = "different-native"
			case "missing-source":
				run.source = continuationSourceFiles{}
			case "source-changed":
				if err := os.WriteFile(run.source.files[0].path, []byte("{}\n{}\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "unknown-background", "source-busy":
				inspect = func(ctx context.Context) (continuationSourceState, error) {
					state, err := settledContinuationSource(c.Handoff.Generation)(ctx)
					if action == "source-busy" {
						state.Running = true
					} else {
						state.BackgroundKnown = false
					}
					return state, err
				}
			case "profile-changed":
				run.plan.command.Env = append(run.plan.command.Env, "PI_CODING_AGENT_DIR="+t.TempDir())
			case "target-exists":
				if err := os.MkdirAll(filepath.Dir(run.binding.NativePath), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(run.binding.NativePath, []byte("{}\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "source-changes-in-inspection", "event-before-write", "release-before-write":
				inspect = func(ctx context.Context) (continuationSourceState, error) {
					if action == "source-changes-in-inspection" {
						if err := os.WriteFile(run.source.files[0].path, []byte("{}\n{}\n"), 0600); err != nil {
							return continuationSourceState{}, err
						}
					} else if action == "event-before-write" {
						run.client.dispatch([]byte(`{"type":"agent_start"}`))
					} else {
						run.input.release()
					}
					return settledContinuationSource(c.Handoff.Generation)(ctx)
				}
			}
			_, err := run.send(ctx, c.token(), inspect)
			if err == nil {
				t.Fatal("invalid preflight allowed send")
			}
			if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("prompt reached target: %v", err)
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			phase := continuationTargetReady
			// These invalidate the private transport after the durable claim.
			if action == "event-before-write" || action == "release-before-write" {
				phase = continuationDeliveryUnknown
			}
			if err != nil || h.Phase != phase {
				t.Fatalf("preflight phase = %+v, %v", h, err)
			}
			log, err := os.ReadFile(commands)
			if err != nil || strings.Contains(string(log), "prompt") {
				t.Fatalf("preflight wrote prompt: %q, %v", log, err)
			}
		})
	}
}
