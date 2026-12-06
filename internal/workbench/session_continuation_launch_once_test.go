//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestSessionContinuationStartupCannotRetryHandoffWithNewPlan(t *testing.T) {
	for _, driver := range []string{"pi", "codebuddy", "codex"} {
		for _, stage := range []string{"transport", "process", "runtime"} {
			t.Run(driver+"/"+stage, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				var st *store
				var c continuationSwitch
				var lease *continuationWriterLease
				var source continuationSourceFiles
				var makePlan func(string) (*exec.Cmd, func() bool, func() (func(continuationSwitchToken) error, error))
				var records []string
				switch driver {
				case "pi":
					mode := "empty"
					if stage == "runtime" {
						mode = "wrong-id"
					}
					var base *continuationPiPlan
					var launch, commands string
					st, c, lease, base, source, launch, commands = continuationPiStartFixture(t, mode)
					records = []string{launch, commands}
					makePlan = func(path string) (*exec.Cmd, func() bool, func() (func(continuationSwitchToken) error, error)) {
						cmd := exec.Command(path, base.command.Args[1:]...)
						cmd.Dir, cmd.Env = base.command.Dir, append([]string(nil), base.command.Env...)
						plan, err := scopedContinuationPiPlan(cmd, base.sessions, base.nativeID)
						if err != nil {
							t.Fatal(err)
						}
						return cmd, func() bool { return plan.used }, func() (func(continuationSwitchToken) error, error) {
							run, _, err := st.startContinuationPi(ctx, c.token(), lease, plan, source, settledContinuationSource(c.Handoff.Generation))
							cleanupContinuationPiRuntime(t, run)
							if run == nil {
								return nil, err
							}
							return func(token continuationSwitchToken) error { _, err := run.cancelUnsent(ctx, token); return err }, err
						}
					}
				case "codebuddy":
					mode := "empty"
					if stage == "runtime" {
						mode = "wrong-version"
					}
					var base *continuationCodeBuddyPlan
					var commands string
					st, c, lease, base, source, commands = continuationCodeBuddyStartFixture(t, mode)
					records = []string{commands}
					makePlan = func(path string) (*exec.Cmd, func() bool, func() (func(continuationSwitchToken) error, error)) {
						plan, err := planContinuationCodeBuddy(base.command.Dir, path, base.command.Args[1:], base.command.Env)
						if err != nil {
							t.Fatal(err)
						}
						return plan.command, func() bool { return plan.used }, func() (func(continuationSwitchToken) error, error) {
							run, _, err := st.startContinuationCodeBuddy(ctx, c.token(), lease, plan, source, settledContinuationSource(c.Handoff.Generation))
							cleanupContinuationCodeBuddyRuntime(t, run)
							if run == nil {
								return nil, err
							}
							return func(token continuationSwitchToken) error { _, err := run.cancelUnsent(ctx, token); return err }, err
						}
					}
				case "codex":
					mode := "completed"
					if stage == "runtime" {
						mode = "wrong-cwd"
					}
					var base *continuationCodexPlan
					var packet, launch string
					st, c, lease, base, source, packet, launch = continuationCodexStartFixture(t, mode, acpHooks{})
					records = []string{packet, launch}
					makePlan = func(path string) (*exec.Cmd, func() bool, func() (func(continuationSwitchToken) error, error)) {
						plan, err := planContinuationCodex(base.command.Dir, path, base.command.Args[1:], base.command.Env, base.settings, base.hooks)
						if err != nil {
							t.Fatal(err)
						}
						return plan.command, func() bool { return plan.used }, func() (func(continuationSwitchToken) error, error) {
							run, _, err := st.startContinuationCodex(ctx, c.token(), lease, plan, source, settledContinuationSource(c.Handoff.Generation))
							cleanupContinuationCodexRuntime(t, run)
							if run == nil {
								return nil, err
							}
							return func(token continuationSwitchToken) error { _, err := run.cancelUnsent(ctx, token); return err }, err
						}
					}
				}
				path := os.Args[0]
				if stage == "process" {
					path = filepath.Join(t.TempDir(), "invalid-agent.exe")
					if err := os.WriteFile(path, []byte("not an executable\n"), 0700); err != nil {
						t.Fatal(err)
					}
				}
				cmd, used, start := makePlan(path)
				if stage == "transport" {
					cmd.Stdin = bytes.NewReader(nil)
				}
				originalCancel, err := start()
				if err == nil || !used() || (originalCancel != nil) != (stage == "runtime") {
					t.Fatalf("first attempt: used=%v runtime=%v err=%v", used(), originalCancel != nil, err)
				}
				if stage == "process" {
					var pathErr *os.PathError
					if !errors.As(err, &pathErr) || pathErr.Path != cmd.Path {
						t.Fatalf("did not reach actual process creation: %v", err)
					}
				}
				assertContinuationSwitchUnchanged(t, st, c)
				sourceBefore, err := os.ReadFile(source.files[0].path)
				if err != nil {
					t.Fatal(err)
				}
				before := make([][]byte, len(records))
				for i, path := range records {
					before[i], err = os.ReadFile(path)
					if err != nil && !errors.Is(err, os.ErrNotExist) {
						t.Fatal(err)
					}
				}
				second, secondUsed, retry := makePlan(os.Args[0])
				retire, retryErr := retry()
				if stage == "transport" {
					if retryErr != nil || retire == nil || !secondUsed() {
						t.Fatalf("transport-only failure blocked a fresh plan: %v", retryErr)
					}
					m, err := st.readSessionContinuation(c.Manifest.SessionID)
					if err != nil {
						t.Fatal(err)
					}
					h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
					if err != nil {
						t.Fatal(err)
					}
					if err := retire((continuationSwitch{Manifest: m, Handoff: h}).token()); err != nil {
						t.Fatalf("normal binding lost its cancellation path: %v", err)
					}
					return
				}
				if !errors.Is(retryErr, errContinuationSourceBusy) || retire != nil || secondUsed() || second.Process != nil {
					t.Fatalf("new plan bypassed handoff admission: used=%v runtime=%v err=%v", secondUsed(), retire != nil, retryErr)
				}
				assertContinuationSwitchUnchanged(t, st, c)
				for i, path := range records {
					after, err := os.ReadFile(path)
					if err != nil && !errors.Is(err, os.ErrNotExist) || !bytes.Equal(after, before[i]) {
						t.Fatalf("rejected plan touched native command records: %v", err)
					}
				}
				if after, err := os.ReadFile(source.files[0].path); err != nil || !bytes.Equal(after, sourceBefore) {
					t.Fatalf("rejected plan changed the native source: %v", err)
				}
				if other, err := st.acquireContinuationWriter(ctx, c.Manifest.SessionID, []continuationNativeBinding{c.Manifest.Segments[0].Binding}); !errors.Is(err, errContinuationLeaseBusy) {
					if other != nil {
						_ = other.Close()
					}
					t.Fatalf("rejected plan released the writer: %v", err)
				}
				if originalCancel != nil {
					if err := originalCancel(c.token()); err != nil {
						t.Fatalf("original runtime cancellation was damaged: %v", err)
					}
				}
			})
		}
	}
}
