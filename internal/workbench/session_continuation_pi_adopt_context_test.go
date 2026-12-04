//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestSessionContinuationPiAdoptExistingContextCommittedNotesMustStillMatchNative(t *testing.T) {
	for _, scenario := range []string{"summary changed", "custom changed", "custom hidden"} {
		t.Run(scenario, func(t *testing.T) {
			st, binding, _ := continuationPiImportFixture(t,
				continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "task")),
				continuationPiTestEntry("a1", "u1", continuationPiTestMessage("assistant", "answer")),
				continuationPiContextRecord("compaction", "c1", "a1", map[string]any{"summary": "original summary", "firstKeptEntryId": "u1"}),
				continuationPiContextRecord("custom_message", "v1", "c1", map[string]any{"customType": "extension-note", "content": "original custom", "display": true}))
			lease := continuationPiImportLease(t, st, "logical", binding)
			m, _, err := st.adoptContinuationPi(context.Background(), "logical", "s1", binding, lease)
			if err != nil {
				t.Fatal(err)
			}
			before, err := st.readContinuationHistory(context.Background(), m)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(binding.NativePath)
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "summary changed":
				raw = bytes.Replace(raw, []byte("original summary"), []byte("changed summary"), 1)
			case "custom changed":
				raw = bytes.Replace(raw, []byte("original custom"), []byte("changed custom"), 1)
			case "custom hidden":
				raw = bytes.Replace(raw, []byte(`"display":true`), []byte(`"display":false`), 1)
			}
			if err := os.WriteFile(binding.NativePath, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			draft := continuationHandoff{Version: 1, SessionID: m.SessionID, ID: "h1", SourceSegmentID: "s1", TargetSegmentID: "s2", Generation: 1,
				Phase: continuationPrepared, Target: continuationBackendSelection{Driver: "codex-native", Profile: "target-home", Cwd: m.Workspace},
				Request: continuationRequest{TurnID: "next", Text: "continue"}}
			if _, _, err := st.buildNativeSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{}); err == nil {
				t.Fatal("committed display note was silently replaced or hidden")
			}
			after, err := st.readContinuationHistory(context.Background(), m)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatal("failed reconciliation overwrote committed notes")
			}
		})
	}
}

func TestSessionContinuationPiAdoptExistingContextPreservesDisplayAndHandoff(t *testing.T) {
	summary := "CHECKPOINT-" + strings.Repeat("完整摘要\n", 30000)
	st, binding, original := continuationPiImportFixture(t,
		continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "removed old task")),
		continuationPiTestEntry("a1", "u1", continuationPiTestMessage("assistant", "removed old answer")),
		continuationPiTestEntry("u2", "a1", continuationPiTestMessage("user", "original kept task")),
		continuationPiTestEntry("a2", "u2", continuationPiTestMessage("assistant", "deleted answer")),
		continuationPiContextRecord("compaction", "c1", "a2", map[string]any{"summary": summary, "firstKeptEntryId": "u2", "tokensBefore": 100}),
		continuationPiContextRecord("context_edit", "e1", "c1", map[string]any{"targetId": "u2", "replacement": map[string]any{"content": "sanitized task"}}),
		continuationPiContextRecord("context_edit", "e2", "e1", map[string]any{"targetId": "a2", "replacement": nil}),
		continuationPiContextRecord("branch_summary", "b1", "e2", map[string]any{"summary": "quoted branch", "fromId": "other-branch"}),
		continuationPiContextRecord("custom_message", "v1", "b1", map[string]any{"customType": "extension-note", "content": "visible original", "display": true}),
		continuationPiContextRecord("context_edit", "e3", "v1", map[string]any{"targetId": "v1", "replacement": map[string]any{"content": "visible replacement"}}),
		continuationPiContextRecord("custom_message", "h1", "e3", map[string]any{"customType": "extension-note", "content": "hidden model only", "display": false}))
	lease := continuationPiImportLease(t, st, "logical", binding)
	m, source, err := st.adoptContinuationPi(context.Background(), "logical", "s1", binding, lease)
	if err != nil {
		t.Fatal(err)
	}
	if err := source.check(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	reopened := &store{dir: st.dir}
	history, err := reopened.readContinuationHistory(context.Background(), m)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 5 || history[0].Prompt != "removed old task" || history[1].Prompt != "original kept task" || history[1].Final != "deleted answer" ||
		!history[2].System || history[2].Steps[0].Text != summary || !history[3].System || history[3].Steps[0].Text != "quoted branch" ||
		!history[4].System || history[4].Steps[0].Text != "visible original" || m.Segments[0].Model != "test-model" {
		t.Fatalf("full display projection changed: rows=%d, model=%q", len(history), m.Segments[0].Model)
	}
	for i, id := range []string{"u1", "u2", "c1", "b1", "v1"} {
		if history[i].continuationSource.NativeTurnID != id {
			t.Fatalf("native display identity at %d: %s", i, history[i].continuationSource.NativeTurnID)
		}
	}
	draft := continuationHandoff{Version: 1, SessionID: m.SessionID, ID: "h1", SourceSegmentID: "s1", TargetSegmentID: "s2", Generation: 1,
		Phase: continuationPrepared, Target: continuationBackendSelection{Driver: "codex-native", Profile: "target-home", Cwd: m.Workspace},
		Request: continuationRequest{TurnID: "next", Text: "continue"}}
	h, _, err := reopened.buildNativeSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"sanitized task", "CHECKPOINT-", "quoted branch", "visible replacement", "hidden model only"} {
		if !strings.Contains(h.History, required) {
			t.Fatalf("effective context missing %s", required)
		}
	}
	for _, excluded := range []string{"removed old task", "removed old answer", "original kept task", "deleted answer", "visible original"} {
		if strings.Contains(h.History, excluded) {
			t.Fatalf("discarded context revived: %s", excluded)
		}
	}
	after, err := reopened.readContinuationHistory(context.Background(), m)
	if err != nil || !reflect.DeepEqual(history, after) {
		t.Fatal("handoff changed full display history")
	}
	native, err := os.ReadFile(binding.NativePath)
	if err != nil || !bytes.Equal(native, original) {
		t.Fatal("adoption changed native context file")
	}
	m.ContextBoundary = &continuationTurnRef{SegmentID: "s1", TurnID: "u2", NativeTurnID: "u2"}
	m, err = st.saveSessionContinuation(m)
	if err != nil {
		t.Fatal(err)
	}
	h, _, err = reopened.buildNativeSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
	if err != nil || strings.Contains(h.History, "CHECKPOINT-") || strings.Contains(h.History, "quoted branch") || !strings.Contains(h.History, "sanitized task") {
		t.Fatalf("imported display notes bypassed logical context boundary: %v", err)
	}
	assertContinuationPiStagingEmpty(t, st)
}
