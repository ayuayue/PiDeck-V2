//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func continuationNativeHandoffFixture(t *testing.T) (*store, sessionContinuation, continuationHandoff, continuationNativeBinding) {
	t.Helper()
	st, binding, _ := continuationPiImportFixture(t,
		continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "original-private-task")),
		continuationPiTestEntry("a1", "u1", continuationPiTestMessage("assistant", "original-private-answer")),
		continuationPiTestEntry("u2", "a1", continuationPiTestMessage("user", "kept task")),
		continuationPiTestEntry("a2", "u2", continuationPiTestMessage("assistant", "kept answer")))
	lease := continuationPiImportLease(t, st, "logical", binding)
	m, _, err := st.adoptContinuationPi(context.Background(), "logical", "s1", binding, lease)
	if err != nil {
		t.Fatal(err)
	}
	draft := continuationHandoff{Version: 1, SessionID: m.SessionID, ID: "h1", SourceSegmentID: "s1", TargetSegmentID: "s2", Generation: 1,
		Phase: continuationPrepared, Target: continuationBackendSelection{Driver: "codex-native", Profile: "target-home", Cwd: m.Workspace},
		Request: continuationRequest{TurnID: "next", Text: "current unmodified request"}}
	return st, m, draft, binding
}

func appendContinuationNativeRows(t *testing.T, path string, rows ...map[string]any) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	for _, row := range rows {
		raw, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write(append(raw, '\n')); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSessionContinuationNativeContextHandoffUsesEditedCompactedContext(t *testing.T) {
	st, m, draft, binding := continuationNativeHandoffFixture(t)
	before, err := st.readContinuationHistory(context.Background(), m)
	if err != nil {
		t.Fatal(err)
	}
	appendContinuationNativeRows(t, binding.NativePath,
		continuationPiContextRecord("compaction", "c1", "a2", map[string]any{"summary": "quoted checkpoint", "firstKeptEntryId": "u2"}),
		continuationPiContextRecord("context_edit", "e1", "c1", map[string]any{"targetId": "u2", "replacement": map[string]any{"content": "sanitized task"}}),
		continuationPiContextRecord("context_edit", "e2", "e1", map[string]any{"targetId": "a2", "replacement": nil}),
		continuationPiContextRecord("branch_summary", "fork-note", "e2", map[string]any{"summary": "quoted fork context", "fromId": "other-branch-leaf"}),
		continuationPiContextRecord("custom_message", "note", "fork-note", map[string]any{"customType": "extension-result", "content": "hidden native context", "display": false}))
	nativeBefore, _ := os.ReadFile(binding.NativePath)
	h, source, err := (&store{dir: st.dir}).buildNativeSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
	if err != nil {
		t.Fatal(err)
	}
	items := decodeContinuationContext(t, h.History)
	if len(items) != 4 || items[0].NativeRole != "compactionSummary" || items[0].Context != "quoted checkpoint" || items[0].User != "" || items[0].Outcome != "context_only" ||
		items[1].User != "sanitized task" || items[1].Source.NativeTurnID != "u2" || items[2].NativeRole != "branchSummary" || items[2].ContextFrom != "other-branch-leaf" ||
		items[3].CustomType != "extension-result" || items[3].Context != "hidden native context" {
		t.Fatalf("native context attribution: %+v", items)
	}
	for _, excluded := range []string{"original-private-task", "original-private-answer", "kept task", "kept answer"} {
		if strings.Contains(h.History, excluded) {
			t.Fatalf("omitted/edited native text leaked: %s", excluded)
		}
	}
	if err := source.check(context.Background(), m); err != nil || !reflect.DeepEqual(draft.Request, h.Request) || continuationEncodedBytes(h.History) > continuationHistoryBudget {
		t.Fatalf("frozen source/request/budget: %v", err)
	}
	if _, err := st.saveSessionHandoff(h); err != nil {
		t.Fatal(err)
	}
	after, err := st.readContinuationHistory(context.Background(), m)
	if err != nil || !reflect.DeepEqual(before, after) || after[0].Prompt != "original-private-task" {
		t.Fatal("native context replaced full display history")
	}
	nativeAfter, _ := os.ReadFile(binding.NativePath)
	if !bytes.Equal(nativeBefore, nativeAfter) {
		t.Fatal("handoff rewrote native context")
	}
	appendContinuationNativeRows(t, binding.NativePath, continuationPiContextRecord("label", "late", "note", map[string]any{}))
	if err := source.check(context.Background(), m); !errors.Is(err, errContinuationSourceChanged) {
		t.Fatalf("observation did not detect later native change: %v", err)
	}
}

func TestSessionContinuationNativeContextHandoffLogicalBoundaryDoesNotReviveSummary(t *testing.T) {
	st, m, draft, binding := continuationNativeHandoffFixture(t)
	m.ContextBoundary = &continuationTurnRef{SegmentID: "s1", TurnID: "u2", NativeTurnID: "u2"}
	var err error
	m, err = st.saveSessionContinuation(m)
	if err != nil {
		t.Fatal(err)
	}
	appendContinuationNativeRows(t, binding.NativePath,
		continuationPiContextRecord("compaction", "c1", "a2", map[string]any{"summary": "original-private-task", "firstKeptEntryId": "u2"}))
	h, _, err := st.buildNativeSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
	if err != nil {
		t.Fatal(err)
	}
	items := decodeContinuationContext(t, h.History)
	if len(items) != 2 || items[0].User != "kept task" || strings.Contains(h.History, "original-private") || !strings.Contains(h.History, "inclusiveBoundary") {
		t.Fatalf("logical boundary leaked pre-boundary summary: %s", h.History)
	}
}

func TestSessionContinuationNativeContextHandoffRejectsUnsynchronizedOrDamagedSources(t *testing.T) {
	for _, scenario := range []string{"new messages", "branch changed", "native rewritten", "missing file", "partial tail", "unsupported context", "missing projection", "stale revision", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			st, m, draft, binding := continuationNativeHandoffFixture(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch scenario {
			case "new messages":
				appendContinuationNativeRows(t, binding.NativePath,
					continuationPiTestEntry("u3", "a2", continuationPiTestMessage("user", "unsaved")),
					continuationPiTestEntry("a3", "u3", continuationPiTestMessage("assistant", "unsaved result")))
			case "branch changed":
				appendContinuationNativeRows(t, binding.NativePath, continuationPiTestEntry("a3", "u1", continuationPiTestMessage("assistant", "different branch")))
			case "native rewritten":
				raw, _ := os.ReadFile(binding.NativePath)
				if err := os.WriteFile(binding.NativePath, bytes.ReplaceAll(raw, []byte("kept answer"), []byte("changed answer")), 0o600); err != nil {
					t.Fatal(err)
				}
			case "missing file":
				if err := os.Remove(binding.NativePath); err != nil {
					t.Fatal(err)
				}
			case "partial tail":
				file, err := os.OpenFile(binding.NativePath, os.O_APPEND|os.O_WRONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				_, err = file.WriteString("{")
				file.Close()
				if err != nil {
					t.Fatal(err)
				}
			case "unsupported context":
				appendContinuationNativeRows(t, binding.NativePath, continuationPiContextRecord("future_context", "x", "a2", map[string]any{}))
			case "missing projection":
				if err := os.Remove(filepath.Join(st.dir, "session-continuations", m.SessionID, "segments", "s1.jsonl")); err != nil {
					t.Fatal(err)
				}
			case "stale revision":
				m.Revision++
			case "cancel":
				cancel()
			}
			if _, _, err := st.buildNativeSessionHandoff(ctx, m.SessionID, m.Revision, draft, continuationContextBudget{}); err == nil {
				t.Fatal("invalid native context produced a handoff")
			}
			if _, err := st.readSessionHandoff(m.SessionID, draft.ID); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("failed build persisted handoff: %v", err)
			}
		})
	}
}
