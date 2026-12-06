//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func continuationPiSyncFixture(t *testing.T) (*store, sessionContinuation, continuationNativeBinding, *continuationWriterLease) {
	t.Helper()
	st, binding, _ := continuationPiImportFixture(t)
	lease := continuationPiImportLease(t, st, "logical", binding)
	m, _, err := st.adoptContinuationPi(context.Background(), "logical", "s1", binding, lease)
	if err != nil {
		t.Fatal(err)
	}
	return st, m, binding, lease
}

func continuationPiSyncDraft(m sessionContinuation) continuationHandoff {
	return continuationHandoff{Version: 1, SessionID: m.SessionID, ID: "h1", SourceSegmentID: "s1", TargetSegmentID: "s2", Generation: 1,
		Phase: continuationPrepared, Target: continuationBackendSelection{Driver: "codex-native", Profile: "target-home", Cwd: m.Workspace},
		Request: continuationRequest{TurnID: "next", Text: "continue"}}
}

func continuationPiJournalBytes(t *testing.T, st *store, m sessionContinuation) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(st.dir, "session-continuations", continuationProjectionPath(m.SessionID, "s1")))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return raw
}

func TestSessionContinuationPiSyncAppendedHistoryAndNativeContext(t *testing.T) {
	st, m, binding, lease := continuationPiSyncFixture(t)
	prefix := continuationPiJournalBytes(t, st, m)
	oldSource, err := captureContinuationSource(context.Background(), m, nil)
	if err != nil {
		t.Fatal(err)
	}
	reply := continuationPiTestMessage("assistant", "new native answer")
	reply["model"] = "new-model"
	appendContinuationNativeRows(t, binding.NativePath,
		continuationPiContextRecord("compaction", "c1", "a1", map[string]any{"summary": "checkpoint", "firstKeptEntryId": "u1"}),
		continuationPiContextRecord("context_edit", "e1", "c1", map[string]any{"targetId": "u1", "replacement": nil}),
		continuationPiContextRecord("custom_message", "v1", "e1", map[string]any{"customType": "note", "content": "visible note", "display": true}),
		continuationPiContextRecord("custom_message", "h1", "v1", map[string]any{"customType": "hidden", "content": "hidden context", "display": false}),
		continuationPiTestEntry("u2", "h1", continuationPiTestMessage("user", "new native request")),
		continuationPiTestEntry("a2", "u2", reply))
	nativeBefore, _ := os.ReadFile(binding.NativePath)
	if _, _, err := st.buildNativeSessionHandoff(context.Background(), m.SessionID, m.Revision, continuationPiSyncDraft(m), continuationContextBudget{}); err == nil {
		t.Fatal("new native messages did not require synchronization")
	}
	next, source, err := st.syncContinuationPi(context.Background(), m.SessionID, m.Revision, lease)
	if err != nil {
		t.Fatal(err)
	}
	if next.Revision != m.Revision+1 || next.Segments[0].FirstTurn != "u1" || next.Segments[0].LastTurn != "u2" || next.Segments[0].Model != "new-model" {
		t.Fatalf("synchronized references/model: %+v", next)
	}
	if source.revision != next.Revision || source.check(context.Background(), next) != nil || oldSource.check(context.Background(), m) == nil {
		t.Fatal("synchronization did not replace the source observation")
	}
	if !bytes.HasPrefix(continuationPiJournalBytes(t, st, next), prefix) {
		t.Fatal("synchronization rewrote committed rows")
	}
	reopened := &store{dir: st.dir}
	history, err := reopened.readContinuationHistory(context.Background(), next)
	if err != nil || len(history) != 4 || history[0].Prompt != "原始任务" || !history[1].System || !history[2].System || history[3].Prompt != "new native request" || history[3].Final != "new native answer" {
		t.Fatalf("reopened history: rows=%d err=%v", len(history), err)
	}
	for i, id := range []string{"u1", "c1", "v1", "u2"} {
		if history[i].continuationSource == nil || history[i].continuationSource.TurnID != id || history[i].continuationSource.SegmentID != "s1" {
			t.Fatal("reopened native provenance changed")
		}
	}
	h, _, err := reopened.buildNativeSessionHandoff(context.Background(), next.SessionID, next.Revision, continuationPiSyncDraft(next), continuationContextBudget{})
	if err != nil || !strings.Contains(h.History, "new native request") || !strings.Contains(h.History, "hidden context") || strings.Contains(h.History, "原始任务") {
		t.Fatalf("synchronized native context: %v", err)
	}
	journal := continuationPiJournalBytes(t, st, next)
	noop, _, err := reopened.syncContinuationPi(context.Background(), next.SessionID, next.Revision, lease)
	if err != nil || noop.Revision != next.Revision || !bytes.Equal(journal, continuationPiJournalBytes(t, st, noop)) {
		t.Fatalf("repeat sync was not idempotent: %v", err)
	}
	nativeAfter, _ := os.ReadFile(binding.NativePath)
	if !bytes.Equal(nativeBefore, nativeAfter) {
		t.Fatal("synchronization changed the native transcript")
	}
}

func TestSessionContinuationPiSyncContextOnlyDoesNotRewriteDisplay(t *testing.T) {
	st, m, binding, lease := continuationPiSyncFixture(t)
	before := continuationPiJournalBytes(t, st, m)
	appendContinuationNativeRows(t, binding.NativePath,
		continuationPiContextRecord("context_edit", "e1", "a1", map[string]any{"targetId": "u1", "replacement": map[string]any{"content": "edited task"}}),
		continuationPiContextRecord("custom_message", "h1", "e1", map[string]any{"customType": "hidden", "content": "hidden", "display": false}))
	next, source, err := st.syncContinuationPi(context.Background(), m.SessionID, m.Revision, lease)
	if err != nil || next.Revision != m.Revision || source.check(context.Background(), next) != nil || !bytes.Equal(before, continuationPiJournalBytes(t, st, next)) {
		t.Fatalf("context-only sync modified display/revision: %v", err)
	}
	h, _, err := st.buildNativeSessionHandoff(context.Background(), next.SessionID, next.Revision, continuationPiSyncDraft(next), continuationContextBudget{})
	if err != nil || !strings.Contains(h.History, "edited task") || strings.Contains(h.History, "原始任务") {
		t.Fatalf("fresh native context missing after no-op display sync: %v", err)
	}
}

func TestSessionContinuationPiSyncEmptySegmentAndMoreThanOnePage(t *testing.T) {
	st, binding, _ := continuationPiImportFixture(t, continuationPiContextRecord("label", "state", "", map[string]any{}))
	lease := continuationPiImportLease(t, st, "logical", binding)
	m, _, err := st.adoptContinuationPi(context.Background(), "logical", "s1", binding, lease)
	if err != nil {
		t.Fatal(err)
	}
	parent := "state"
	for i := range continuationPageTurns + 2 {
		u, a := fmt.Sprintf("u%d", i), fmt.Sprintf("a%d", i)
		appendContinuationNativeRows(t, binding.NativePath,
			continuationPiTestEntry(u, parent, continuationPiTestMessage("user", u)),
			continuationPiTestEntry(a, u, continuationPiTestMessage("assistant", a)))
		parent = a
	}
	next, _, err := st.syncContinuationPi(context.Background(), m.SessionID, m.Revision, lease)
	if err != nil || next.Segments[0].FirstTurn != "u0" || next.Segments[0].LastTurn != "u129" {
		t.Fatalf("empty/multipage sync: %v", err)
	}
	history, err := (&store{dir: st.dir}).readContinuationHistory(context.Background(), next)
	if err != nil || len(history) != continuationPageTurns+2 {
		t.Fatalf("multipage history: rows=%d err=%v", len(history), err)
	}
}

func TestSessionContinuationPiSyncUpdatesOnlyActiveSegment(t *testing.T) {
	st, m, binding, lease := continuationPiSyncFixture(t)
	previous := m.Segments[0]
	prefix := continuationPiJournalBytes(t, st, m)
	second := binding
	second.NativeSessionID, second.NativePath = "native-two", filepath.Join(binding.Cwd, "second.jsonl")
	raw, err := os.ReadFile(binding.NativePath)
	if err != nil {
		t.Fatal(err)
	}
	raw = bytes.Replace(raw, []byte(binding.NativeSessionID), []byte(second.NativeSessionID), 1)
	raw = bytes.Replace(raw, []byte("原生回复"), []byte("第二段回复"), 1)
	if err := os.WriteFile(second.NativePath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	m.Segments = append(m.Segments, continuationSegment{ID: "s2", Binding: second})
	m.ActiveSegmentID = "s2"
	m.ContextBoundary = &continuationTurnRef{SegmentID: "s1", TurnID: "u1"}
	m, err = st.saveSessionContinuation(m)
	if err != nil {
		t.Fatal(err)
	}
	lease.Close() // Fixture has no live native process.
	activeLease := continuationPiImportLease(t, st, m.SessionID, second)
	next, source, err := st.syncContinuationPi(context.Background(), m.SessionID, m.Revision, activeLease)
	if err != nil || !reflect.DeepEqual(previous, next.Segments[0]) || !reflect.DeepEqual(m.ContextBoundary, next.ContextBoundary) ||
		!bytes.Equal(prefix, continuationPiJournalBytes(t, st, next)) || len(source.files) != 2 || source.check(context.Background(), next) != nil {
		t.Fatalf("synchronizing active segment changed another segment/boundary: %v", err)
	}
	history, err := st.readContinuationHistory(context.Background(), next)
	if err != nil || len(history) != 2 || history[0].ID == history[1].ID || history[0].Final != "原生回复" || history[1].Final != "第二段回复" ||
		history[0].continuationSource.SegmentID != "s1" || history[1].continuationSource.SegmentID != "s2" {
		t.Fatalf("same native entry ID collided across segments: rows=%d err=%v", len(history), err)
	}
}

func TestSessionContinuationPiSyncVisibleNotePreservesModel(t *testing.T) {
	st, m, binding, lease := continuationPiSyncFixture(t)
	appendContinuationNativeRows(t, binding.NativePath,
		continuationPiContextRecord("custom_message", "v1", "a1", map[string]any{"customType": "note", "content": "visible", "display": true}))
	next, _, err := st.syncContinuationPi(context.Background(), m.SessionID, m.Revision, lease)
	if err != nil || next.Segments[0].LastTurn != "v1" || next.Segments[0].Model != m.Segments[0].Model {
		t.Fatalf("note replaced the active model: %v", err)
	}
}
