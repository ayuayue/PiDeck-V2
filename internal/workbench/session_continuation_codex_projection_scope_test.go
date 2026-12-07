//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestSessionContinuationCodexProjectionRechecksScopeAfterAcceptance(t *testing.T) {
	for _, action := range []string{"cwd", "profile", "executable", "argument-in-place", "argument-append", "thread", "native-cwd", "native-path", "completed", "failed", "interrupted"} {
		t.Run(action, func(t *testing.T) {
			mode, changed := "completed", true
			if action == "completed" || action == "failed" || action == "interrupted" {
				mode, changed = action, false
			}
			st, prepared, lease, plan, source, packet, _ := continuationCodexStartFixture(t, mode, acpHooks{})
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			nativePath := filepath.Join(plan.home, "projection-thread.jsonl")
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
			type outcome struct {
				c      continuationSwitch
				result codexPromptResult
				err    error
			}
			done := make(chan outcome, 1)
			inspections := 0
			go func() {
				c, result, err := run.send(ctx, ready.token(), func(ctx context.Context) (continuationSourceState, error) {
					inspections++
					return settledContinuationSource(ready.Handoff.Generation)(ctx)
				})
				done <- outcome{c, result, err}
			}()
			waitContinuationCodexAccepted(t, st, ready)
			m, err := st.readSessionContinuation(ready.Manifest.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			h, err := st.readSessionHandoff(m.SessionID, ready.Handoff.ID)
			if err != nil {
				t.Fatal(err)
			}
			accepted, _, release, err := st.lockContinuationSwitch(ctx, (continuationSwitch{Manifest: m, Handoff: h}).token())
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if release != nil {
					release()
				}
			}()
			// The response follows the completion notification on the reader.
			// Hold metadata until identity changes, so persistence must observe
			// the new scope without changing native event routing mid-turn.
			if err := run.client.callContext(ctx, "test/finish", nil, nil, time.Second); err != nil {
				t.Fatal(err)
			}
			changedDirectory := t.TempDir()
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
			release()
			release = nil
			var got outcome
			select {
			case got = <-done:
			case <-ctx.Done():
				t.Fatal("terminal projection did not finish", ctx.Err())
			}
			if !got.result.Terminal || got.result.TurnID != "native-turn" || inspections != 1 {
				t.Fatalf("accepted turn did not reach terminal persistence: %+v, inspections=%d, err=%v", got.result, inspections, got.err)
			}
			if changed {
				if got.err == nil || got.c.Handoff.Phase != continuationAccepted || got.c.Handoff.NativeTurnID != "native-turn" {
					t.Fatalf("changed scope published terminal history: phase=%s turn=%q err=%v", got.c.Handoff.Phase, got.c.Handoff.NativeTurnID, got.err)
				}
			} else if (mode == "failed") != (got.err != nil) || got.c.Handoff.Phase != continuationCompleted || got.c.Manifest.PendingHandoffID != "" {
				t.Fatalf("unchanged terminal projection: phase=%s mode=%s err=%v", got.c.Handoff.Phase, mode, got.err)
			}
			m, err = st.readSessionContinuation(ready.Manifest.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			h, err = st.readSessionHandoff(m.SessionID, ready.Handoff.ID)
			if err != nil {
				t.Fatal(err)
			}
			if changed {
				if !reflect.DeepEqual(m, accepted.Manifest) || !reflect.DeepEqual(h, accepted.Handoff) {
					t.Fatalf("rejected projection changed accepted metadata: %+v, %+v", m, h)
				}
				projectionPath := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(m.SessionID, h.TargetSegmentID))
				if _, err := os.Stat(projectionPath); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("rejected projection appended a journal: %v", err)
				}
			} else {
				page, err := st.readContinuationTurns(m.SessionID, h.TargetSegmentID, continuationProjectionCursor{}, 2)
				if err != nil || len(page.Turns) != 1 {
					t.Fatalf("terminal snapshot missing or duplicated: %+v, %v", page, err)
				}
				status := page.Turns[0].Status
				if (mode == "completed" && status != chat.Completed) || (mode == "failed" && status != chat.Failed) || (mode == "interrupted" && status != chat.Cancelled) {
					t.Fatalf("native terminal status changed: %s => %v", mode, status)
				}
			}
			packetBefore, err := os.ReadFile(packet)
			if err != nil || len(packetBefore) == 0 {
				t.Fatalf("original native input missing: %v", err)
			}
			if _, _, err := run.send(ctx, got.c.token(), settledContinuationSource(ready.Handoff.Generation)); err == nil {
				t.Fatal("terminal outcome permitted replay")
			}
			for _, binding := range []continuationNativeBinding{ready.Manifest.Segments[0].Binding, run.binding} {
				other, err := st.acquireContinuationWriter(ctx, "other-projection-owner", []continuationNativeBinding{binding})
				if !errors.Is(err, errContinuationLeaseBusy) {
					if other != nil {
						_ = other.Close()
					}
					t.Fatalf("terminal projection released native writer: %v", err)
				}
			}
			for path, want := range map[string][]byte{source.files[0].path: sourceBefore, nativePath: nativeBefore, packet: packetBefore} {
				after, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(after, want) {
					t.Fatalf("terminal persistence or rejected replay changed %s: %v", path, err)
				}
			}
		})
	}
}
