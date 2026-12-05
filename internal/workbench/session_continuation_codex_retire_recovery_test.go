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

func TestSessionContinuationCodexRetirementProofEnablesReadOnlyRecovery(t *testing.T) {
	st, prepared, lease, plan, source, sentPath, _ := continuationCodexStartFixture(t, "completed", acpHooks{})
	nativePath := filepath.Join(plan.home, "retired-thread.jsonl")
	plan.command.Env = append(plan.command.Env, "PIDECK_CONTINUATION_CODEX_THREAD_PATH="+nativePath)
	if err := os.MkdirAll(plan.home, 0700); err != nil {
		t.Fatal(err)
	}
	const nativeBefore = "fixture native history remains untouched\n"
	if err := os.WriteFile(nativePath, []byte(nativeBefore), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	run, ready, err := st.startContinuationCodex(ctx, prepared.token(), lease, plan, source, settledContinuationSource(prepared.Handoff.Generation))
	cleanupContinuationCodexRuntime(t, run)
	if err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		c   continuationSwitch
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		c, _, err := run.send(ctx, ready.token(), settledContinuationSource(ready.Handoff.Generation))
		done <- outcome{c, err}
	}()
	waitContinuationCodexAccepted(t, st, ready)
	if err := run.senderStopped(ctx); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("live sender certified exit: %v", err)
	}
	if err := run.retire(ctx); err != nil {
		t.Fatal(err)
	}
	var interrupted outcome
	select {
	case interrupted = <-done:
	case <-ctx.Done():
		t.Fatal("retired sender did not drain")
	}
	if interrupted.err == nil || interrupted.c.Handoff.Phase != continuationAccepted {
		t.Fatalf("lost terminal response changed accepted input: %s, %v", interrupted.c.Handoff.Phase, interrupted.err)
	}
	if err := run.senderStopped(ctx); err != nil {
		t.Fatal(err)
	}
	sent, err := os.ReadFile(sentPath)
	if err != nil {
		t.Fatal(err)
	}
	// A new store and two-sided writer use the real retired handle's passive
	// proof, rather than a fixture callback that merely returns nil.
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	st = &store{dir: st.dir}
	writer := mustContinuationWriter(t, st, interrupted.c)
	t.Cleanup(func() { writer.Close() })
	path := filepath.Join(t.TempDir(), "history.json")
	readerPlan, err := planContinuationCodex(plan.selection.Cwd, os.Args[0], []string{"-test.run=^TestSessionContinuationCodexRecoveryProtocolFixture$"},
		[]string{"CODEX_HOME=" + plan.home, "PIDECK_CODEX_RECOVERY_PACKET=" + path}, codexLaunchSettings{}, acpHooks{})
	if err != nil {
		t.Fatal(err)
	}
	h := interrupted.c.Handoff
	packet := continuationRecoveryPacket{Thread: map[string]string{"id": run.binding.NativeSessionID, "cwd": run.binding.Cwd, "path": nativePath},
		Pages: [][]map[string]any{{{"id": h.NativeTurnID, "status": "completed", "itemsView": "full", "items": []any{
			map[string]any{"id": "user", "type": "userMessage", "content": codexPromptInput(h.History+h.Request.Text, h.Request.Images)},
			map[string]any{"id": "answer", "type": "agentMessage", "text": "answer recovered after observed sender exit"},
		}}}}}
	writeContinuationRecoveryPacket(t, path, packet)
	reader, got, err := st.reconcileContinuationCodex(ctx, interrupted.c.token(), writer, readerPlan, run.senderStopped)
	cleanupContinuationCodexRuntime(t, reader)
	if err != nil || got.Handoff.Phase != continuationCompleted || got.Manifest.PendingHandoffID != "" {
		t.Fatalf("proven recovery = %s, %v", got.Handoff.Phase, err)
	}
	history, err := (&store{dir: st.dir}).readContinuationHistory(ctx, got.Manifest)
	if err != nil || len(history) == 0 || history[len(history)-1].Final != "answer recovered after observed sender exit" || history[len(history)-1].Prompt != h.Request.Text {
		t.Fatal("ordinary reopen lost the recovered turn", err)
	}
	log, err := os.ReadFile(path + ".log")
	if err != nil || strings.Contains(string(log), "turn/start") || strings.Contains(string(log), "thread/start") || strings.Contains(string(log), "thread/resume") {
		t.Fatalf("recovery sent native input: %s, %v", log, err)
	}
	unchanged, err := os.ReadFile(nativePath)
	if err != nil || string(unchanged) != nativeBefore {
		t.Fatal("recovery rewrote native history", err)
	}
	after, err := os.ReadFile(sentPath)
	if err != nil || string(after) != string(sent) {
		t.Fatal("recovery replaced or replayed the original prompt", err)
	}
	for _, binding := range []continuationNativeBinding{got.Manifest.Segments[0].Binding, run.binding} {
		if other, err := st.acquireContinuationWriter(ctx, "other", []continuationNativeBinding{binding}); err == nil {
			other.Close()
			t.Fatal("recovery released a native writer")
		}
	}
}
