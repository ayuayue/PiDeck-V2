//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestSessionContinuationStartupRechecksScopeAfterInspect(t *testing.T) {
	for _, driver := range []string{"pi", "codebuddy", "codex"} {
		for _, change := range []string{"cwd", "profile", "unchanged", "cancelled"} {
			t.Run(driver+"/"+change, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				var st *store
				var c continuationSwitch
				var lease *continuationWriterLease
				var source continuationSourceFiles
				var command *exec.Cmd
				var used func() bool
				var start func(func(context.Context) (continuationSourceState, error)) (func() error, error)
				var profileKey string
				var records []string
				switch driver {
				case "pi":
					var plan *continuationPiPlan
					var launch, commands string
					st, c, lease, plan, source, launch, commands = continuationPiStartFixture(t, "empty")
					command, profileKey, records = plan.command, "PI_CODING_AGENT_DIR", []string{launch, commands}
					used = func() bool { return plan.used }
					start = func(inspect func(context.Context) (continuationSourceState, error)) (func() error, error) {
						run, ready, err := st.startContinuationPi(ctx, c.token(), lease, plan, source, inspect)
						cleanupContinuationPiRuntime(t, run)
						if run == nil {
							return nil, err
						}
						return func() error { _, err := run.cancelUnsent(ctx, ready.token()); return err }, err
					}
				case "codebuddy":
					var plan *continuationCodeBuddyPlan
					var commands string
					st, c, lease, plan, source, commands = continuationCodeBuddyStartFixture(t, "empty")
					command, profileKey, records = plan.command, "CODEBUDDY_CONFIG_DIR", []string{commands}
					used = func() bool { return plan.used }
					start = func(inspect func(context.Context) (continuationSourceState, error)) (func() error, error) {
						run, ready, err := st.startContinuationCodeBuddy(ctx, c.token(), lease, plan, source, inspect)
						cleanupContinuationCodeBuddyRuntime(t, run)
						if run == nil {
							return nil, err
						}
						return func() error { _, err := run.cancelUnsent(ctx, ready.token()); return err }, err
					}
				case "codex":
					var plan *continuationCodexPlan
					var packet, launch string
					st, c, lease, plan, source, packet, launch = continuationCodexStartFixture(t, "completed", acpHooks{})
					command, profileKey, records = plan.command, "CODEX_HOME", []string{packet, launch}
					used = func() bool { return plan.used }
					start = func(inspect func(context.Context) (continuationSourceState, error)) (func() error, error) {
						run, ready, err := st.startContinuationCodex(ctx, c.token(), lease, plan, source, inspect)
						cleanupContinuationCodexRuntime(t, run)
						if run == nil {
							return nil, err
						}
						return func() error { _, err := run.cancelUnsent(ctx, ready.token()); return err }, err
					}
				}
				sourceBefore, err := os.ReadFile(source.files[0].path)
				if err != nil {
					t.Fatal(err)
				}
				receiptBefore, attemptBefore := lease.unstarted, lease.launchHandoffID
				changedScope := t.TempDir()
				calls := 0
				retire, startErr := start(func(ctx context.Context) (continuationSourceState, error) {
					calls++
					if calls == 1 {
						switch change {
						case "cwd":
							command.Dir = changedScope
						case "profile":
							command.Env = append(command.Env, profileKey+"="+changedScope)
						case "cancelled":
							cancel()
						}
					}
					return settledContinuationSource(c.Handoff.Generation)(ctx)
				})
				if calls == 0 {
					t.Fatalf("fixture did not reach live source inspection: %v", startErr)
				}
				if change == "unchanged" {
					if startErr != nil || retire == nil || !used() || command.Process == nil {
						t.Fatalf("unchanged scope failed normal startup: %v", startErr)
					}
					if err := retire(); err != nil {
						t.Fatalf("normal runtime lost cancellation: %v", err)
					}
				} else {
					if startErr == nil || retire != nil || used() || command.Process != nil {
						t.Fatalf("inspection changed scope but reached process startup: used=%v runtime=%v process=%v err=%v", used(), retire != nil, command.Process != nil, startErr)
					}
					if change == "cancelled" && !errors.Is(startErr, context.Canceled) {
						t.Fatalf("lost source inspection cancellation: %v", startErr)
					}
					assertContinuationSwitchUnchanged(t, st, c)
					if lease.unstarted != receiptBefore || lease.launchHandoffID != attemptBefore {
						t.Fatal("rejected scope consumed launch admission")
					}
					for _, path := range records {
						if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
							t.Fatalf("rejected scope created native command records: %v", err)
						}
					}
					if other, err := st.acquireContinuationWriter(context.Background(), c.Manifest.SessionID, []continuationNativeBinding{c.Manifest.Segments[0].Binding}); !errors.Is(err, errContinuationLeaseBusy) {
						if other != nil {
							_ = other.Close()
						}
						t.Fatalf("rejected scope released the writer: %v", err)
					}
				}
				if after, err := os.ReadFile(source.files[0].path); err != nil || !bytes.Equal(after, sourceBefore) {
					t.Fatalf("startup changed native source bytes: %v", err)
				}
			})
		}
	}
}
