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

func TestSessionContinuationCodeBuddySendPreflightNeverPrompts(t *testing.T) {
	for _, action := range []string{"stale-token", "nil-inspector", "cancelled", "closed-writer", "invalid-input", "wrong-generation", "wrong-binding", "missing-source", "source-changed", "target-changed", "scope-changed", "unknown-background", "busy", "source-changes-in-inspection", "target-changes-in-inspection"} {
		t.Run(action, func(t *testing.T) {
			st, c, run, _, commands := continuationCodeBuddySendFixture(t, "receipt")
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
			case "closed-writer":
				_ = run.lease.Close()
			case "invalid-input":
				run.client.mu.Lock()
				run.input.reject()
				run.client.mu.Unlock()
			case "wrong-generation":
				run.client.mu.Lock()
				run.input.generation++
				run.client.mu.Unlock()
			case "wrong-binding":
				run.binding.NativeSessionID = "another-native"
			case "missing-source":
				run.source = continuationSourceFiles{}
			case "source-changed":
				if err := os.WriteFile(run.source.files[0].path, []byte("changed\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "target-changed":
				if err := os.WriteFile(run.binding.NativePath, []byte("changed\n"), 0600); err != nil {
					t.Fatal(err)
				}
			case "scope-changed":
				run.plan.command.Env = append(run.plan.command.Env, "CODEBUDDY_CONFIG_DIR=changed")
			case "unknown-background", "busy", "source-changes-in-inspection", "target-changes-in-inspection":
				inspect = func(ctx context.Context) (continuationSourceState, error) {
					state, err := settledContinuationSource(c.Handoff.Generation)(ctx)
					switch action {
					case "unknown-background":
						state.BackgroundKnown = false
					case "busy":
						state.Running = true
					case "source-changes-in-inspection", "target-changes-in-inspection":
						path := run.binding.NativePath
						if action == "source-changes-in-inspection" {
							path = run.source.files[0].path
						}
						if err := os.WriteFile(path, []byte("changed\n"), 0600); err != nil {
							return state, err
						}
					}
					return state, err
				}
			}
			if _, err := run.send(ctx, c.token(), inspect); err == nil {
				t.Fatal("unverified preflight crossed the sending claim")
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != continuationTargetReady || h.NativeTurnID != "" {
				t.Fatalf("preflight changed delivery: %+v, %v", h, err)
			}
			log, err := os.ReadFile(commands)
			if err != nil || strings.Contains(string(log), "session/prompt") {
				t.Fatalf("preflight wrote prompt: %q, %v", log, err)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(commands), "prompt.json")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("preflight recorded a packet: %v", err)
			}
		})
	}
}
