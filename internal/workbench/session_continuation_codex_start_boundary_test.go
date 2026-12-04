//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSessionContinuationCodexStartupAndSendRecheckSource(t *testing.T) {
	for _, action := range []string{"during-start", "before-send", "during-send-inspection", "profile-before-send"} {
		t.Run(action, func(t *testing.T) {
			st, c, lease, plan, source, packet, _ := continuationCodexStartFixture(t, "completed", acpHooks{})
			appendSource := func() error {
				return os.WriteFile(source.files[0].path, []byte("{}\n{}\n"), 0600)
			}
			var mutationErr error
			if action == "during-start" {
				plan.hooks.protocol = func(method string, _ time.Duration, _ error) {
					if method == "initialize" {
						mutationErr = appendSource()
					}
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			run, ready, err := st.startContinuationCodex(ctx, c.token(), lease, plan, source, settledContinuationSource(c.Handoff.Generation))
			cleanupContinuationCodexRuntime(t, run)
			if mutationErr != nil {
				t.Fatal(mutationErr)
			}
			want := continuationPrepared
			if action != "during-start" {
				if err != nil {
					t.Fatal(err)
				}
				want = continuationTargetReady
				inspect := settledContinuationSource(c.Handoff.Generation)
				switch action {
				case "before-send":
					if err := appendSource(); err != nil {
						t.Fatal(err)
					}
				case "during-send-inspection":
					inspect = func(ctx context.Context) (continuationSourceState, error) {
						if err := appendSource(); err != nil {
							return continuationSourceState{}, err
						}
						return settledContinuationSource(c.Handoff.Generation)(ctx)
					}
				case "profile-before-send":
					plan.command.Env = append(plan.command.Env, "CODEX_HOME="+filepath.Join(t.TempDir(), "other"))
				}
				_, _, err = run.send(ctx, ready.token(), inspect)
			}
			if err == nil || action != "profile-before-send" && !errors.Is(err, errContinuationSourceChanged) {
				t.Fatalf("source mutation was not rejected: %v", err)
			}
			if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("changed source was sent: %v", err)
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != want {
				t.Fatalf("changed source advanced sending: %+v, %v", h, err)
			}
		})
	}
}

func TestSessionContinuationCodexStartupRejectsNativePathOutsideHome(t *testing.T) {
	st, c, lease, plan, source, packet, _ := continuationCodexStartFixture(t, "completed", acpHooks{})
	plan.command.Env = append(plan.command.Env, "PIDECK_CONTINUATION_CODEX_THREAD_PATH="+filepath.Join(t.TempDir(), "foreign.jsonl"))
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	run, _, err := st.startContinuationCodex(ctx, c.token(), lease, plan, source, settledContinuationSource(c.Handoff.Generation))
	cleanupContinuationCodexRuntime(t, run)
	if err == nil || run == nil {
		t.Fatalf("foreign path was accepted: %v", err)
	}
	if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("foreign path received request: %v", err)
	}
	m, err := st.readSessionContinuation(c.Manifest.SessionID)
	if err != nil || len(m.Segments) != 1 || m.ActiveSegmentID != c.Handoff.SourceSegmentID {
		t.Fatalf("foreign path published binding: %+v, %v", m, err)
	}
}

func TestSessionContinuationCodexPlanAllowsUncreatedNativePathInsideHome(t *testing.T) {
	plan, err := planContinuationCodex(t.TempDir(), os.Args[0], nil,
		[]string{"CODEX_HOME=" + filepath.Join(t.TempDir(), "home")}, codexLaunchSettings{}, acpHooks{})
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.checkNativePath(filepath.Join(plan.home, "sessions", "native.jsonl")); err != nil {
		t.Fatal(err)
	}
	if err := plan.checkNativePath(plan.home); err == nil {
		t.Fatal("home directory accepted as transcript")
	}
}
