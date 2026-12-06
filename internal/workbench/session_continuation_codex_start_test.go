//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func continuationCodexStartFixture(t *testing.T, mode string, hooks acpHooks) (*store, continuationSwitch, *continuationWriterLease, *continuationCodexPlan, continuationSourceFiles, string, string) {
	t.Helper()
	cwd, root := t.TempDir(), t.TempDir()
	packet, launch := filepath.Join(root, "prompt.json"), filepath.Join(root, "launch.json")
	plan, err := planContinuationCodex(cwd, os.Args[0], []string{"-test.run=^TestSessionContinuationCodexProtocolFixture$"},
		[]string{"CODEX_HOME=" + filepath.Join(root, "home"), "PIDECK_CONTINUATION_CODEX_FIXTURE=" + mode,
			"PIDECK_CONTINUATION_CODEX_PACKET=" + packet, "PIDECK_CONTINUATION_CODEX_LAUNCH_PACKET=" + launch,
			"PIDECK_CONTINUATION_CODEX_THREAD_PATH="}, codexLaunchSettings{}, hooks)
	if err != nil {
		t.Fatal(err)
	}
	st, m, draft := continuationContextFixture(t)
	m.Segments[0].Binding.NativePath = filepath.Join(root, "source.jsonl")
	if err := os.WriteFile(m.Segments[0].Binding.NativePath, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	m, err = st.saveSessionContinuation(m)
	if err != nil {
		t.Fatal(err)
	}
	source, err := captureContinuationSource(context.Background(), m, nil)
	if err != nil {
		t.Fatal(err)
	}
	draft.Target = plan.selection
	h, err := st.buildSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := st.prepareContinuationSwitch(context.Background(), m.Revision, h)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := st.acquireContinuationWriter(context.Background(), m.SessionID, []continuationNativeBinding{m.Segments[0].Binding})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lease.Close() })
	return st, c, lease, plan, source, packet, launch
}

func cleanupContinuationCodexRuntime(t *testing.T, run *continuationCodexRuntime) {
	t.Helper()
	if run == nil {
		return
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := run.stop(ctx); err != nil {
			t.Error(err)
		}
	})
}

func TestSessionContinuationCodexStartupPinsHomeBindsRealThreadAndSends(t *testing.T) {
	st, c, lease, plan, source, packet, launch := continuationCodexStartFixture(t, "completed", acpHooks{})
	t.Setenv("CODEX_HOME", filepath.Join(t.TempDir(), "changed-after-plan"))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	run, ready, err := st.startContinuationCodex(ctx, c.token(), lease, plan, source, settledContinuationSource(c.Handoff.Generation))
	cleanupContinuationCodexRuntime(t, run)
	if err != nil || ready.Handoff.Phase != continuationTargetReady || run.binding.NativeSessionID != "native-target" ||
		run.binding.Profile != plan.selection.Profile || len(lease.bindings) != 2 {
		t.Fatalf("startup = %+v, %v", ready, err)
	}
	var child map[string]string
	raw, err := os.ReadFile(launch)
	if err != nil || json.Unmarshal(raw, &child) != nil || !samePath(child["home"], plan.home) || !samePath(child["cwd"], plan.selection.Cwd) {
		t.Fatalf("actual child scope = %s, %v", raw, err)
	}
	if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("startup sent a prompt: %v", err)
	}
	type outcome struct {
		c      continuationSwitch
		result codexPromptResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		got, result, err := run.send(ctx, ready.token(), settledContinuationSource(c.Handoff.Generation))
		done <- outcome{got, result, err}
	}()
	waitContinuationCodexAccepted(t, st, ready)
	if err := run.client.callContext(ctx, "test/finish", nil, nil, time.Second); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if got.err != nil || got.c.Handoff.Phase != continuationCompleted || !got.result.Terminal {
			t.Fatalf("send = %+v, %v", got.c.Handoff, got.err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, _, err := st.startContinuationCodex(ctx, c.token(), lease, plan, source, settledContinuationSource(c.Handoff.Generation)); err == nil {
		t.Fatal("launched the same plan twice")
	}
}

func TestSessionContinuationCodexStartupPreflightNeverLaunches(t *testing.T) {
	for _, action := range []string{"profile", "source-append", "source-busy", "closed-lease", "stale-token", "cancelled", "missing-source"} {
		t.Run(action, func(t *testing.T) {
			st, c, lease, plan, source, packet, launch := continuationCodexStartFixture(t, "completed", acpHooks{})
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			inspect := settledContinuationSource(c.Handoff.Generation)
			switch action {
			case "profile":
				plan.command.Env = append(plan.command.Env, "CODEX_HOME="+filepath.Join(t.TempDir(), "other"))
			case "source-append":
				if err := os.WriteFile(source.files[0].path, []byte("{}\n{}\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "source-busy":
				inspect = func(context.Context) (continuationSourceState, error) { return continuationSourceState{}, nil }
			case "closed-lease":
				_ = lease.Close()
			case "stale-token":
				c.Manifest.Revision++
			case "cancelled":
				cancel()
			case "missing-source":
				source = continuationSourceFiles{}
			}
			run, _, err := st.startContinuationCodex(ctx, c.token(), lease, plan, source, inspect)
			cleanupContinuationCodexRuntime(t, run)
			if err == nil || run != nil || plan.command.Process != nil {
				t.Fatalf("invalid startup launched = %v, %v", run != nil, err)
			}
			for _, path := range []string{packet, launch} {
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("unexpected native activity: %v", err)
				}
			}
		})
	}
}

func TestSessionContinuationCodexStartupFailureStopsTargetKeepsSourceLease(t *testing.T) {
	for _, mode := range []string{"wrong-cwd", "open-disconnect", "initialize-hang", "native-owned"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, plan, source, packet, launch := continuationCodexStartFixture(t, mode, acpHooks{})
			if mode == "native-owned" {
				other := continuationNativeBinding{Driver: codexNativeID, Profile: plan.selection.Profile,
					Cwd: plan.selection.Cwd, NativeSessionID: "native-target"}
				owner, err := st.acquireContinuationWriter(context.Background(), "other-session", []continuationNativeBinding{other})
				if err != nil {
					t.Fatal(err)
				}
				defer owner.Close()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			if mode == "initialize-hang" {
				// Cancel only after the child has received initialize.
				go func() {
					ticker := time.NewTicker(time.Millisecond)
					defer ticker.Stop()
					for {
						select {
						case <-ctx.Done():
							return
						case <-ticker.C:
							if _, err := os.Stat(launch); err == nil {
								cancel()
								return
							}
						}
					}
				}()
			}
			run, _, err := st.startContinuationCodex(ctx, c.token(), lease, plan, source, settledContinuationSource(c.Handoff.Generation))
			cleanupContinuationCodexRuntime(t, run)
			if err == nil || run == nil {
				t.Fatalf("startup failure = %v, %v", run != nil, err)
			}
			select {
			case <-run.client.exited:
			default:
				t.Fatal("failed target process not confirmed stopped")
			}
			if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("failed startup sent a prompt: %v", err)
			}
			if acquired, err := st.acquireContinuationWriter(context.Background(), c.Manifest.SessionID, []continuationNativeBinding{c.Manifest.Segments[0].Binding}); err == nil {
				acquired.Close()
				t.Fatal("failed target released source writer")
			}
			saved, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || saved.Phase != continuationPrepared {
				t.Fatalf("startup failure changed send phase: %+v, %v", saved, err)
			}
		})
	}
}
