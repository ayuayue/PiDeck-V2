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

func TestSessionContinuationCodexRecoveryRequiresSenderExitEvidence(t *testing.T) {
	for _, mode := range []string{"missing", "live", "after-unknown"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, plan, path, _ := continuationCodexRecoveryFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			var proof func(context.Context) error
			calls := 0
			if mode != "missing" {
				proof = func(context.Context) error {
					calls++
					if mode == "after-unknown" && calls == 1 {
						return nil
					}
					return errContinuationSourceBusy
				}
			}
			run, _, err := st.reconcileContinuationCodex(ctx, c.token(), lease, plan, proof)
			if err == nil || run != nil || plan.used || plan.command.Process != nil {
				t.Fatalf("unproven sender launched recovery: run=%v, used=%v, err=%v", run != nil, plan.used, err)
			}
			h, readErr := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if readErr != nil {
				t.Fatal(readErr)
			}
			want := continuationSending
			if mode == "after-unknown" {
				want = continuationDeliveryUnknown
			} else if h.Revision != c.Handoff.Revision {
				t.Fatal("missing initial exit proof changed durable state")
			}
			if h.Phase != want {
				t.Fatalf("phase=%s, want %s", h.Phase, want)
			}
			if _, err := os.Stat(path + ".log"); !os.IsNotExist(err) {
				t.Fatalf("unproven sender ran native commands: %v", err)
			}
		})
	}
}

func TestSessionContinuationCodexRecoveryRechecksExitAcrossNativeReads(t *testing.T) {
	for _, mode := range []string{"proof-thread-first", "proof-page-first", "proof-page-final", "proof-thread-final", "proof-before-ack"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, plan, path, packet := continuationCodexRecoveryFixture(t)
			packet.Mode = mode
			writeContinuationRecoveryPacket(t, path, packet)
			finalReadChecks := 0
			proof := func(ctx context.Context) error {
				if mode == "proof-before-ack" {
					log, err := os.ReadFile(path + ".log")
					if err != nil && !os.IsNotExist(err) {
						return err
					}
					if strings.Count(string(log), "thread/read\n") == 2 {
						finalReadChecks++
						if finalReadChecks == 2 {
							return errContinuationSourceBusy
						}
					}
				}
				if _, err := os.Stat(path + ".sender-active"); err == nil {
					return errContinuationSourceBusy
				} else if !os.IsNotExist(err) {
					return err
				}
				return ctx.Err()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			run, got, err := st.reconcileContinuationCodex(ctx, c.token(), lease, plan, proof)
			cleanupContinuationCodexRuntime(t, run)
			if !errors.Is(err, errContinuationSourceBusy) || got.Handoff.Phase != continuationDeliveryUnknown {
				t.Fatalf("lost exit proof confirmed a request: phase=%s, err=%v", got.Handoff.Phase, err)
			}
			if got.Manifest.PendingHandoffID != c.Handoff.ID {
				t.Fatal("lost exit proof cleared pending")
			}
			projection := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
			if _, err := os.Stat(projection); !os.IsNotExist(err) {
				t.Fatalf("unproven read wrote a projection: %v", err)
			}
			log, err := os.ReadFile(path + ".log")
			if err != nil {
				t.Fatal(err)
			}
			wantReads, wantPages := 1, 0
			switch mode {
			case "proof-page-first":
				wantPages = 1
			case "proof-page-final":
				wantPages = 2
			case "proof-thread-final", "proof-before-ack":
				wantReads, wantPages = 2, 2
			}
			if strings.Count(string(log), "thread/read\n") != wantReads || strings.Count(string(log), "thread/turns/list\n") != wantPages || strings.Contains(string(log), "turn/start") || strings.Contains(string(log), "thread/resume") {
				t.Fatalf("read continued after exit proof failed: %s", log)
			}
			// The failed reader is stopped; neither the native transcript nor
			// either writer binding may be released as a recovery shortcut.
			lease.mu.Lock()
			err = lease.validate(st, got)
			lease.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(packet.Thread["path"])
			if err != nil || string(raw) != "native file stays unchanged\n" {
				t.Fatal("recovery changed native history")
			}
		})
	}
}
