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

func TestSessionContinuationPiStartupRejectsChangedCommand(t *testing.T) {
	for _, stage := range []string{"before-inspection", "during-inspection", "during-binding"} {
		for _, change := range []string{"executable", "argument-in-place", "argument-append", "unchanged"} {
			t.Run(stage+"/"+change, func(t *testing.T) {
				st, c, lease, plan, source, launch, commands := continuationPiStartFixture(t, "empty")
				ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				defer cancel()
				before, err := os.ReadFile(source.files[0].path)
				if err != nil {
					t.Fatal(err)
				}
				receiptBefore, attemptBefore := lease.unstarted, lease.launchHandoffID
				changedPath := filepath.Join(t.TempDir(), "missing-pi-command")
				changeCommand := func() {
					switch change {
					case "executable":
						plan.command.Path = changedPath
					case "argument-in-place":
						// Preserve the absolute test executable and fixture filter,
						// while mutating the command's original argument slice.
						plan.command.Args[0] = "changed-pi-command"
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
				run, ready, startErr := st.startContinuationPi(ctx, c.token(), lease, plan, source,
					func(ctx context.Context) (continuationSourceState, error) {
						calls++
						if stage != "before-inspection" && calls == changeAt {
							changeCommand()
						}
						return settledContinuationSource(c.Handoff.Generation)(ctx)
					})
				cleanupContinuationPiRuntime(t, run)
				if change == "unchanged" {
					if startErr != nil || run == nil || calls != 3 || ready.Handoff.Phase != continuationTargetReady {
						t.Fatalf("unchanged command failed normal startup: calls=%d phase=%s err=%v", calls, ready.Handoff.Phase, startErr)
					}
					if _, err := run.cancelUnsent(ctx, ready.token()); err != nil {
						t.Fatalf("unchanged command lost normal cancellation: %v", err)
					}
				} else {
					if startErr == nil || !strings.Contains(startErr.Error(), "prepared pi command changed") {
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
						select {
						case <-run.client.exited:
						default:
							t.Fatal("failed binding returned without reaping the target")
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
				if raw, err := os.ReadFile(commands); err == nil {
					for _, command := range strings.Fields(string(raw)) {
						if command != "get_state" && command != "abort" {
							t.Fatalf("startup or cancellation issued unexpected command %q", command)
						}
					}
				} else if !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				if after, err := os.ReadFile(source.files[0].path); err != nil || !bytes.Equal(after, before) {
					t.Fatalf("command validation changed native source bytes: %v", err)
				}
			})
		}
	}
}
