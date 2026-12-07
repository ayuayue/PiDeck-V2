//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSessionContinuationCodexReceiptRechecksScopeAfterResponse(t *testing.T) {
	for _, action := range []string{"cwd", "profile", "executable", "argument-in-place", "argument-append", "thread", "native-cwd", "native-path", "unchanged"} {
		t.Run(action, func(t *testing.T) {
			st, prepared, lease, plan, source, packet, _ := continuationCodexStartFixture(t, "projection-early", acpHooks{})
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			nativePath := filepath.Join(plan.home, "receipt-thread.jsonl")
			if err := os.MkdirAll(plan.home, 0700); err != nil {
				t.Fatal(err)
			}
			nativeBefore := []byte("{\"native\":\"unchanged\"}\n")
			if err := os.WriteFile(nativePath, nativeBefore, 0600); err != nil {
				t.Fatal(err)
			}
			plan.command.Env = append(plan.command.Env, "PIDECK_CONTINUATION_CODEX_THREAD_PATH="+nativePath)
			run, ready, err := st.startContinuationCodex(ctx, prepared.token(), lease, plan, source, settledContinuationSource(prepared.Handoff.Generation))
			cleanupContinuationCodexRuntime(t, run)
			if err != nil {
				t.Fatal(err)
			}
			sourceBefore, err := os.ReadFile(source.files[0].path)
			if err != nil {
				t.Fatal(err)
			}
			changedDirectory := t.TempDir()
			observed := false
			// callContext invokes this hook synchronously after receiving the
			// positive response, before promptCodexRun can acknowledge it.
			run.client.setHooks(acpHooks{protocol: func(method string, _ time.Duration, _ error) {
				if method != "turn/start" {
					return
				}
				observed = true
				switch action {
				case "cwd":
					plan.command.Dir = changedDirectory
				case "profile":
					plan.command.Env = append(plan.command.Env, "CODEX_HOME="+changedDirectory)
				case "executable":
					plan.command.Path = filepath.Join(changedDirectory, "missing-codex-command")
				case "argument-in-place":
					plan.command.Args[0] = "changed-codex-command"
				case "argument-append":
					plan.command.Args = append(plan.command.Args, "-test.count=1")
				case "thread", "native-cwd", "native-path":
					x := run.client.codex
					x.mu.Lock()
					switch action {
					case "thread":
						x.thread = "different-native-thread"
					case "native-cwd":
						x.cwd = changedDirectory
					case "native-path":
						x.path = filepath.Join(plan.home, "different-thread.jsonl")
					}
					x.mu.Unlock()
				}
			}})
			got, result, sendErr := run.send(ctx, ready.token(), settledContinuationSource(ready.Handoff.Generation))
			if !observed || result.TurnID != "native-turn" {
				t.Fatalf("fixture did not reach positive native acknowledgement: %+v, %v", result, sendErr)
			}
			if action == "unchanged" {
				if sendErr != nil || got.Handoff.Phase != continuationCompleted || !result.Terminal {
					t.Fatalf("unchanged acknowledgement = %+v, %v", got.Handoff, sendErr)
				}
			} else if sendErr == nil || got.Handoff.Phase != continuationDeliveryUnknown || got.Handoff.NativeTurnID != "" || result.Terminal || !run.client.isClosed() {
				t.Fatalf("changed scope accepted native acknowledgement: phase=%s turn=%q terminal=%v closed=%v err=%v", got.Handoff.Phase, got.Handoff.NativeTurnID, result.Terminal, run.client.isClosed(), sendErr)
			}
			h, err := st.readSessionHandoff(ready.Manifest.SessionID, ready.Handoff.ID)
			if err != nil || h.Phase != got.Handoff.Phase || h.NativeTurnID != got.Handoff.NativeTurnID {
				t.Fatalf("persisted acknowledgement = %+v, %v", h, err)
			}
			m, err := st.readSessionContinuation(ready.Manifest.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			if action != "unchanged" && (m.PendingHandoffID != ready.Handoff.ID || m.Segments[1].FirstTurn != "") {
				t.Fatalf("unverified acknowledgement published terminal history: %+v", m)
			}
			packetBefore, err := os.ReadFile(packet)
			if err != nil || len(packetBefore) == 0 {
				t.Fatalf("fixture never sent the original request: %v", err)
			}
			if _, _, err := run.send(ctx, got.token(), settledContinuationSource(ready.Handoff.Generation)); err == nil {
				t.Fatal("acknowledgement outcome permitted replay")
			}
			for _, binding := range []continuationNativeBinding{ready.Manifest.Segments[0].Binding, run.binding} {
				other, err := st.acquireContinuationWriter(ctx, "other-receipt-owner", []continuationNativeBinding{binding})
				if !errors.Is(err, errContinuationLeaseBusy) {
					if other != nil {
						_ = other.Close()
					}
					t.Fatalf("acknowledgement released native writer: %v", err)
				}
			}
			for path, want := range map[string][]byte{source.files[0].path: sourceBefore, nativePath: nativeBefore, packet: packetBefore} {
				after, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(after, want) {
					t.Fatalf("acknowledgement or rejected replay changed %s: %v", path, err)
				}
			}
		})
	}
}
