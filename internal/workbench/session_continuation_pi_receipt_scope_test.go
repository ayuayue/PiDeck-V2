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

func TestSessionContinuationPiReceiptRechecksScopeAfterPrompt(t *testing.T) {
	for _, action := range []string{"cwd", "profile", "executable", "argument-in-place", "argument-append", "unchanged"} {
		t.Run(action, func(t *testing.T) {
			st, c, run, packet, commands := continuationPiSendFixture(t, "end-first")
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			sourcePath := run.source.files[0].path
			sourceBefore, err := os.ReadFile(sourcePath)
			if err != nil {
				t.Fatal(err)
			}
			changedDirectory := t.TempDir()
			type observation struct {
				native []byte
				err    error
			}
			observed := make(chan observation, 1)
			// This fixture emits agent_end before the prompt response. The
			// reader finishes this hook before that response can permit receipt.
			run.client.setHooks(hooks{onEvent: func(event piEvent) {
				if event.Type != "agent_end" {
					return
				}
				native, readErr := os.ReadFile(run.binding.NativePath)
				switch action {
				case "cwd":
					run.plan.command.Dir = changedDirectory
				case "profile":
					run.plan.command.Env = append(run.plan.command.Env, "PI_CODING_AGENT_DIR="+changedDirectory)
				case "executable":
					run.plan.command.Path = filepath.Join(changedDirectory, "missing-pi-command")
				case "argument-in-place":
					run.plan.command.Args[0] = "changed-pi-command"
				case "argument-append":
					run.plan.command.Args = append(run.plan.command.Args, "-test.count=1")
				}
				observed <- observation{native, readErr}
			}})
			got, sendErr := run.send(ctx, c.token(), settledContinuationSource(c.Handoff.Generation))
			var before observation
			select {
			case before = <-observed:
			default:
				t.Fatal("prompt did not reach the native receipt boundary")
			}
			if before.err != nil || len(before.native) == 0 {
				t.Fatalf("fixture had no persisted native request: %v", before.err)
			}
			if action == "unchanged" {
				if sendErr != nil || got.Handoff.Phase != continuationAccepted || got.Handoff.NativeTurnID != "native-user-entry" {
					t.Fatalf("unchanged receipt = %+v, %v", got.Handoff, sendErr)
				}
			} else {
				if sendErr == nil || got.Handoff.Phase != continuationDeliveryUnknown || got.Handoff.NativeTurnID != "" {
					t.Fatalf("changed scope acknowledged native receipt: phase=%s entry=%q err=%v", got.Handoff.Phase, got.Handoff.NativeTurnID, sendErr)
				}
				if !strings.Contains(sendErr.Error(), "prepared pi ") || !run.client.isClosed() {
					t.Fatalf("scope failure did not retire transport: %v", sendErr)
				}
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != got.Handoff.Phase || h.NativeTurnID != got.Handoff.NativeTurnID {
				t.Fatalf("persisted receipt = %+v, %v", h, err)
			}
			m, err := st.readSessionContinuation(c.Manifest.SessionID)
			if err != nil || m.PendingHandoffID != c.Handoff.ID || m.Segments[1].FirstTurn != "" {
				t.Fatalf("receipt completed pending projection: %+v, %v", m, err)
			}
			if _, err := os.Stat(packet); err != nil {
				t.Fatalf("fixture never sent the request: %v", err)
			}
			if _, err := run.send(ctx, got.token(), settledContinuationSource(c.Handoff.Generation)); err == nil {
				t.Fatal("receipt outcome permitted replay")
			}
			log, err := os.ReadFile(commands)
			if err != nil || strings.Count(string(log), "prompt\n") != 1 {
				t.Fatalf("prompt replay = %q, %v", log, err)
			}
			for _, binding := range []continuationNativeBinding{c.Manifest.Segments[0].Binding, run.binding} {
				other, err := st.acquireContinuationWriter(ctx, "other-receipt-owner", []continuationNativeBinding{binding})
				if !errors.Is(err, errContinuationLeaseBusy) {
					if other != nil {
						other.Close()
					}
					t.Fatalf("receipt released native writer: %v", err)
				}
			}
			for path, want := range map[string][]byte{sourcePath: sourceBefore, run.binding.NativePath: before.native} {
				got, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(got, want) {
					t.Fatalf("receipt changed native file %s: %v", path, err)
				}
			}
		})
	}
}
