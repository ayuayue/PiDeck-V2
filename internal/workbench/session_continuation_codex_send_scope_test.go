//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSessionContinuationCodexSendRechecksScopeAfterInspect(t *testing.T) {
	for _, action := range []string{"cwd", "profile", "home-file", "cancelled", "inspection-error", "unchanged"} {
		t.Run(action, func(t *testing.T) {
			st, prepared, lease, plan, source, packet, _ := continuationCodexStartFixture(t, "projection-early", acpHooks{})
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			run, ready, err := st.startContinuationCodex(ctx, prepared.token(), lease, plan, source, settledContinuationSource(prepared.Handoff.Generation))
			cleanupContinuationCodexRuntime(t, run)
			if err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(source.files[0].path)
			if err != nil {
				t.Fatal(err)
			}
			changedScope := t.TempDir()
			inspectionErr := errors.New("source inspection failed")
			inspections := 0
			inspect := func(ctx context.Context) (continuationSourceState, error) {
				inspections++
				switch action {
				case "cwd":
					plan.command.Dir = changedScope
				case "profile":
					plan.command.Env = append(plan.command.Env, "CODEX_HOME="+changedScope)
				case "home-file":
					if err := os.WriteFile(plan.home, []byte("not a profile directory\n"), 0600); err != nil {
						return continuationSourceState{}, err
					}
				case "cancelled":
					cancel()
				case "inspection-error":
					return continuationSourceState{}, inspectionErr
				}
				return settledContinuationSource(ready.Handoff.Generation)(ctx)
			}
			got, result, err := run.send(ctx, ready.token(), inspect)
			if inspections != 1 {
				t.Fatalf("source inspections = %d, want 1", inspections)
			}
			if action == "unchanged" {
				if err != nil || got.Handoff.Phase != continuationCompleted || !result.Terminal {
					t.Fatalf("unchanged scope send = %s, %+v, %v", got.Handoff.Phase, result, err)
				}
				if _, err := os.Stat(packet); err != nil {
					t.Fatal("normal send did not reach target", err)
				}
			} else {
				if err == nil {
					t.Fatalf("inspection bypassed send admission: phase=%s result=%+v", got.Handoff.Phase, result)
				}
				switch action {
				case "cancelled":
					if !errors.Is(err, context.Canceled) {
						t.Fatal("lost cancellation error", err)
					}
				case "inspection-error":
					if !errors.Is(err, inspectionErr) {
						t.Fatal("lost inspection error", err)
					}
				default:
					want := "prepared Codex "
					if action == "home-file" {
						want = "Codex home is not a directory"
					}
					if !strings.Contains(err.Error(), want) {
						t.Fatalf("scope rejection = %v, want %q", err, want)
					}
				}
				assertContinuationSwitchUnchanged(t, st, ready)
				if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("rejected send wrote turn/start", err)
				}
				run.client.codex.mu.Lock()
				reserved := run.client.codex.active != nil
				run.client.codex.mu.Unlock()
				if reserved || run.client.isClosed() || run.client.continuationCodexRetired.Load() {
					t.Fatalf("rejection leaked reservation or retired transport: reserved=%v", reserved)
				}
				for _, binding := range []continuationNativeBinding{ready.Manifest.Segments[0].Binding, run.binding} {
					if other, err := st.acquireContinuationWriter(context.Background(), "other-owner", []continuationNativeBinding{binding}); err == nil {
						other.Close()
						t.Fatal("rejected send released a writer")
					}
				}
			}
			if after, err := os.ReadFile(source.files[0].path); err != nil || !bytes.Equal(before, after) {
				t.Fatal("send changed source native history", err)
			}
		})
	}
}
