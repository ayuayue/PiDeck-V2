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

	"example.com/pideck/internal/remotewire"
)

func TestSessionContinuationCodeBuddyStartupBindsWithoutPrompt(t *testing.T) {
	for _, mode := range []string{"empty", "metadata", "no-image"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, plan, source, commands := continuationCodeBuddyStartFixture(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			run, ready, err := st.startContinuationCodeBuddy(ctx, c.token(), lease, plan, source, settledContinuationSource(c.Handoff.Generation))
			cleanupContinuationCodeBuddyRuntime(t, run)
			if err != nil || ready.Handoff.Phase != continuationTargetReady || run == nil || len(lease.bindings) != 2 {
				t.Fatalf("startup = %+v, %v", ready.Handoff, err)
			}
			binding := ready.Manifest.Segments[len(ready.Manifest.Segments)-1].Binding
			if binding != run.binding || binding.NativeSessionID != "new-codebuddy-native" || binding.Profile != plan.selection.Profile || binding.Cwd != plan.selection.Cwd {
				t.Fatalf("wrong native binding: %+v", binding)
			}
			raw, err := os.ReadFile(commands)
			if err != nil || string(raw) != "initialize\nsession/new\n" {
				t.Fatalf("unexpected native input: %s, %v", raw, err)
			}
			before, err := os.ReadFile(binding.NativePath)
			if err != nil {
				t.Fatal(err)
			}
			if mode != "metadata" && len(before) != 0 {
				t.Fatal("startup wrote native history")
			}
			if _, _, err := st.startContinuationCodeBuddy(ctx, c.token(), lease, plan, source, settledContinuationSource(c.Handoff.Generation)); err == nil {
				t.Fatal("reused startup plan")
			}
			fresh, err := newStore(st.dir)
			if err != nil {
				t.Fatal(err)
			}
			m, err := fresh.readSessionContinuation(c.Manifest.SessionID)
			if err != nil || len(m.Segments) != 2 || m.Segments[1].Binding != binding {
				t.Fatalf("reopen = %+v, %v", m, err)
			}
			for _, b := range []continuationNativeBinding{m.Segments[0].Binding, binding} {
				if other, err := fresh.acquireContinuationWriter(ctx, "other-session", []continuationNativeBinding{b}); !errors.Is(err, errContinuationLeaseBusy) {
					if other != nil {
						_ = other.Close()
					}
					t.Fatalf("writer ownership lost: %v", err)
				}
			}
			after, _ := os.ReadFile(binding.NativePath)
			if string(before) != string(after) {
				t.Fatal("reopen changed native history")
			}
		})
	}
}

func TestSessionContinuationCodeBuddyStartupPreflightNeverLaunches(t *testing.T) {
	for _, action := range []string{"scope", "source", "busy", "closed-writer", "stale", "cancel", "missing-source", "nil-plan", "nil-writer", "nil-inspector"} {
		t.Run(action, func(t *testing.T) {
			st, c, lease, plan, source, commands := continuationCodeBuddyStartFixture(t, "empty")
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			inspect := settledContinuationSource(c.Handoff.Generation)
			original := plan
			switch action {
			case "scope":
				plan.command.Env = append(plan.command.Env, "CODEBUDDY_CONFIG_DIR=changed")
			case "source":
				_ = os.WriteFile(source.files[0].path, []byte("changed\n"), 0600)
			case "busy":
				inspect = func(context.Context) (continuationSourceState, error) { return continuationSourceState{}, nil }
			case "closed-writer":
				_ = lease.Close()
			case "stale":
				c.Manifest.Revision++
			case "cancel":
				cancel()
			case "missing-source":
				source = continuationSourceFiles{}
			case "nil-plan":
				plan = nil
			case "nil-writer":
				lease = nil
			case "nil-inspector":
				inspect = nil
			}
			run, _, err := st.startContinuationCodeBuddy(ctx, c.token(), lease, plan, source, inspect)
			cleanupContinuationCodeBuddyRuntime(t, run)
			if err == nil || run != nil || original.command.Process != nil {
				t.Fatalf("invalid startup launched: %v, %v", run, err)
			}
			if _, err := os.Stat(commands); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("preflight ran a process")
			}
		})
	}
}

func TestSessionContinuationCodeBuddyStartupFailureKeepsPreparedAndWriter(t *testing.T) {
	for _, mode := range []string{"wrong-version", "no-load", "no-image", "empty-id", "traversal-id", "subagent-id", "missing-file", "other-home", "existing-file", "directory-file", "history", "partial", "malformed", "oversized", "wrong-meta-id", "wrong-meta-cwd", "disconnect", "initialize-hang", "new-hang", "native-owned", "source-changed", "source-busy", "target-changed"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, plan, source, commands := continuationCodeBuddyStartFixture(t, mode, func(h *continuationHandoff) {
				if mode == "no-image" {
					h.Request.Images = []remotewire.Image{{Data: []byte{1}, MimeType: "image/png"}}
				}
			})
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			targetDir, err := plan.projectDirectory()
			if err != nil {
				t.Fatal(err)
			}
			targetPath := filepath.Join(targetDir, "new-codebuddy-native.jsonl")
			if mode == "existing-file" {
				if err := os.MkdirAll(targetDir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(targetPath, []byte{}, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "native-owned" {
				b := continuationNativeBinding{Driver: "acp", Preset: "codebuddy", Profile: plan.selection.Profile, Cwd: plan.selection.Cwd, NativeSessionID: "new-codebuddy-native"}
				owner, err := st.acquireContinuationWriter(ctx, "other-owner", []continuationNativeBinding{b})
				if err != nil {
					t.Fatal(err)
				}
				defer owner.Close()
			}
			if strings.HasSuffix(mode, "-hang") {
				go func() {
					ticker := time.NewTicker(time.Millisecond)
					defer ticker.Stop()
					for {
						select {
						case <-ctx.Done():
							return
						case <-ticker.C:
							raw, _ := os.ReadFile(commands)
							if (mode == "initialize-hang" && len(raw) > 0) || strings.Contains(string(raw), "session/new") {
								cancel()
								return
							}
						}
					}
				}()
			}
			inspect, calls := settledContinuationSource(c.Handoff.Generation), 0
			wrapped := func(ctx context.Context) (continuationSourceState, error) {
				calls++
				if calls == 2 {
					switch mode {
					case "source-changed":
						if err := os.WriteFile(source.files[0].path, []byte("changed\n"), 0600); err != nil {
							return continuationSourceState{}, err
						}
					case "source-busy":
						return continuationSourceState{}, nil
					case "target-changed":
						if err := os.WriteFile(targetPath, []byte("changed\n"), 0600); err != nil {
							return continuationSourceState{}, err
						}
					}
				}
				return inspect(ctx)
			}
			run, _, err := st.startContinuationCodeBuddy(ctx, c.token(), lease, plan, source, wrapped)
			cleanupContinuationCodeBuddyRuntime(t, run)
			if err == nil || run == nil {
				t.Fatalf("startup failure = %v, %v", run, err)
			}
			select {
			case <-run.client.exited:
			default:
				t.Fatal("failed child not confirmed stopped")
			}
			saved, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || saved.Phase != continuationPrepared {
				t.Fatalf("failed startup advanced phase: %+v, %v", saved, err)
			}
			if other, err := st.acquireContinuationWriter(context.Background(), "other-source", []continuationNativeBinding{c.Manifest.Segments[0].Binding}); !errors.Is(err, errContinuationLeaseBusy) {
				if other != nil {
					_ = other.Close()
				}
				t.Fatalf("lost source lease: %v", err)
			}
			raw, _ := os.ReadFile(commands)
			if strings.Contains(string(raw), "prompt") || strings.Count(string(raw), "session/new") > 1 {
				t.Fatalf("unexpected prompt or retry: %s", raw)
			}
		})
	}
}
