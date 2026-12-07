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

func TestSessionContinuationPiStartupPreflightNeverLaunches(t *testing.T) {
	for _, action := range []string{"profile", "source-append", "source-busy", "closed-lease", "stale-token", "cancelled", "missing-source", "cwd", "session-scope"} {
		t.Run(action, func(t *testing.T) {
			st, c, lease, plan, source, launch, _ := continuationPiStartFixture(t, "empty")
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			inspect := settledContinuationSource(c.Handoff.Generation)
			switch action {
			case "profile":
				plan.command.Env = append(plan.command.Env, "PI_CODING_AGENT_DIR="+t.TempDir())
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
			case "cwd":
				plan.command.Dir = t.TempDir()
			case "session-scope":
				if err := os.WriteFile(plan.sessions, []byte("file"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			run, _, err := st.startContinuationPi(ctx, c.token(), lease, plan, source, inspect)
			cleanupContinuationPiRuntime(t, run)
			if err == nil || run != nil || plan.command.Process != nil {
				t.Fatalf("invalid startup launched = %v, %v", run != nil, err)
			}
			if _, err := os.Stat(launch); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected native activity: %v", err)
			}
		})
	}
}

func TestSessionContinuationPiStartupFailureStopsTargetRetainsSource(t *testing.T) {
	for _, mode := range []string{"wrong-id", "missing-message-count", "streaming", "compacting", "history", "pending", "negative-count", "changed-path", "wrong-command", "event", "relative-path", "outside-path", "existing-path", "native-owned", "hang", "source-changed", "source-became-busy", "launch-failed"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, plan, source, _, commands := continuationPiStartFixture(t, mode)
			switch mode {
			case "relative-path":
				plan.command.Env = append(plan.command.Env, "PIDECK_PI_START_NATIVE_PATH=relative.jsonl")
			case "outside-path":
				plan.command.Env = append(plan.command.Env, "PIDECK_PI_START_NATIVE_PATH="+filepath.Join(t.TempDir(), "outside.jsonl"))
			case "existing-path":
				path := filepath.Join(t.TempDir(), "existing.jsonl")
				if err := os.WriteFile(path, []byte("{}\n"), 0600); err != nil {
					t.Fatal(err)
				}
				plan.command.Env = append(plan.command.Env, "PIDECK_PI_START_NATIVE_PATH="+path)
				plan.sessions = filepath.Dir(path)
			case "native-owned":
				owner, err := st.acquireContinuationWriter(context.Background(), "other-session", []continuationNativeBinding{{Driver: "pi", Profile: plan.selection.Profile, Cwd: plan.selection.Cwd, NativeSessionID: plan.nativeID}})
				if err != nil {
					t.Fatal(err)
				}
				defer owner.Close()
			case "launch-failed":
				plan.command.Path = filepath.Join(t.TempDir(), "missing-executable")
				prepared, err := scopedContinuationPiPlan(plan.command, plan.sessions, plan.nativeID)
				if err != nil {
					t.Fatal(err)
				}
				plan = prepared
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			if mode == "hang" {
				var shortCancel context.CancelFunc
				ctx, shortCancel = context.WithTimeout(ctx, 400*time.Millisecond)
				defer shortCancel()
			}
			inspect := settledContinuationSource(c.Handoff.Generation)
			if mode == "source-changed" || mode == "source-became-busy" {
				calls := 0
				inspect = func(ctx context.Context) (continuationSourceState, error) {
					calls++
					if calls > 1 {
						if mode == "source-became-busy" {
							return continuationSourceState{}, nil
						}
						if err := os.WriteFile(source.files[0].path, []byte("{}\n{}\n"), 0600); err != nil {
							return continuationSourceState{}, err
						}
					}
					return settledContinuationSource(c.Handoff.Generation)(ctx)
				}
			}
			run, _, err := st.startContinuationPi(ctx, c.token(), lease, plan, source, inspect)
			cleanupContinuationPiRuntime(t, run)
			if err == nil {
				t.Fatal("invalid startup accepted")
			}
			if mode != "launch-failed" {
				if run == nil {
					t.Fatalf("no cleanup handle: %v", err)
				}
				select {
				case <-run.client.exited:
				default:
					t.Fatal("target process exit unconfirmed")
				}
				if raw, readErr := os.ReadFile(commands); readErr == nil {
					for _, command := range strings.Fields(string(raw)) {
						if command != "get_state" && command != "abort" {
							t.Fatalf("unexpected command %q", command)
						}
					}
				}
			}
			if acquired, err := st.acquireContinuationWriter(context.Background(), c.Manifest.SessionID, []continuationNativeBinding{c.Manifest.Segments[0].Binding}); err == nil {
				acquired.Close()
				t.Fatal("failed startup released source writer")
			}
			saved, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || saved.Phase != continuationPrepared {
				t.Fatalf("failure changed phase = %+v, %v", saved, err)
			}
		})
	}
}
