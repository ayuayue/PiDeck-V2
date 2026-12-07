//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSessionContinuationCodexStartupRejectsChangedCommand(t *testing.T) {
	for _, stage := range []string{"before-inspection", "during-inspection", "during-binding"} {
		for _, change := range []string{"executable", "argument-in-place", "argument-append", "unchanged"} {
			t.Run(stage+"/"+change, func(t *testing.T) {
				st, c, lease, plan, source, packet, launch := continuationCodexStartFixture(t, "completed", acpHooks{})
				ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				defer cancel()
				before, err := os.ReadFile(source.files[0].path)
				if err != nil {
					t.Fatal(err)
				}
				receiptBefore, attemptBefore := lease.unstarted, lease.launchHandoffID
				changedPath := filepath.Join(t.TempDir(), "missing-codex-command")
				changeCommand := func() {
					switch change {
					case "executable":
						plan.command.Path = changedPath
					case "argument-in-place":
						// Keep the absolute test executable and its fixture filter;
						// mutate the shared argv backing array without replacing it.
						plan.command.Args[0] = "changed-codex-command"
					case "argument-append":
						plan.command.Args = append(plan.command.Args, "-test.count=1")
					}
				}
				if stage == "before-inspection" {
					changeCommand()
				}
				calls, changeAt := 0, 1
				if stage == "during-binding" {
					changeAt = 2
				}
				run, ready, startErr := st.startContinuationCodex(ctx, c.token(), lease, plan, source,
					func(ctx context.Context) (continuationSourceState, error) {
						calls++
						if stage != "before-inspection" && calls == changeAt {
							changeCommand()
						}
						return settledContinuationSource(c.Handoff.Generation)(ctx)
					})
				cleanupContinuationCodexRuntime(t, run)
				if change == "unchanged" {
					if startErr != nil || run == nil || calls != 2 || ready.Handoff.Phase != continuationTargetReady {
						t.Fatalf("unchanged command failed normal startup: calls=%d phase=%s err=%v", calls, ready.Handoff.Phase, startErr)
					}
					if _, err := run.cancelUnsent(ctx, ready.token()); err != nil {
						t.Fatalf("unchanged command lost normal cancellation: %v", err)
					}
				} else {
					if startErr == nil || !strings.Contains(startErr.Error(), "prepared Codex command changed") {
						t.Fatalf("changed command bypassed plan validation: calls=%d used=%v runtime=%v phase=%s err=%v", calls, plan.used, run != nil, ready.Handoff.Phase, startErr)
					}
					assertContinuationSwitchUnchanged(t, st, c)
					wantCalls := changeAt
					if stage == "before-inspection" {
						wantCalls = 0
					}
					if calls != wantCalls {
						t.Fatalf("command change rejected at wrong boundary: calls=%d want=%d", calls, wantCalls)
					}
					if stage == "during-binding" {
						if run == nil || !plan.used || plan.command.Process == nil {
							t.Fatal("binding fixture did not retain its already-started runtime")
						}
						if err := run.senderStopped(ctx); err != nil {
							t.Fatalf("failed binding returned before native process and sender exit: %v", err)
						}
					} else {
						if run != nil || plan.used || plan.command.Process != nil || lease.unstarted != receiptBefore || lease.launchHandoffID != attemptBefore {
							t.Fatal("rejected command consumed process launch admission")
						}
						if _, err := os.Stat(launch); !errors.Is(err, os.ErrNotExist) {
							t.Fatalf("rejected command reached native initialization: %v", err)
						}
					}
					if other, err := st.acquireContinuationWriter(ctx, c.Manifest.SessionID, lease.bindings); !errors.Is(err, errContinuationLeaseBusy) {
						if other != nil {
							_ = other.Close()
						}
						t.Fatalf("rejected command released native writers: %v", err)
					}
					if stage == "during-binding" {
						if _, err := run.cancelUnsent(ctx, c.token()); err != nil {
							t.Fatalf("failed command binding lost explicit cancellation: %v", err)
						}
					}
				}
				if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("startup or cancellation sent a prompt: %v", err)
				}
				if after, err := os.ReadFile(source.files[0].path); err != nil || !bytes.Equal(after, before) {
					t.Fatalf("command validation changed native source bytes: %v", err)
				}
			})
		}
	}
}
