//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionContinuationNativeContextHandoffBudgetAndEmptySelection(t *testing.T) {
	for _, scenario := range []string{"large summary", "all messages deleted", "tiny budget"} {
		t.Run(scenario, func(t *testing.T) {
			st, m, draft, binding := continuationNativeHandoffFixture(t)
			budget := continuationContextBudget{}
			switch scenario {
			case "large summary", "tiny budget":
				appendContinuationNativeRows(t, binding.NativePath,
					continuationPiContextRecord("compaction", "c1", "a2", map[string]any{"summary": strings.Repeat("多语言\"\n", 10000), "firstKeptEntryId": "c1"}))
				budget.HistoryBytes = 1800
				if scenario == "tiny budget" {
					budget.HistoryBytes = 8
				}
			case "all messages deleted":
				parent := "a2"
				for _, id := range []string{"u1", "a1", "u2", "a2"} {
					edit := "delete-" + id
					appendContinuationNativeRows(t, binding.NativePath,
						continuationPiContextRecord("context_edit", edit, parent, map[string]any{"targetId": id, "replacement": nil}))
					parent = edit
				}
			}
			h, _, err := st.buildNativeSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, budget)
			if scenario == "tiny budget" {
				if err == nil {
					t.Fatal("undersized envelope accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			items := decodeContinuationContext(t, h.History)
			if scenario == "all messages deleted" {
				if len(items)+len(h.Sources)+len(h.Omitted) != 0 || strings.Contains(h.History, "original-private") {
					t.Fatal("empty native context fell back to old journal")
				}
			} else if continuationEncodedBytes(h.History) > budget.HistoryBytes || len(items) != 1 || !items[0].Excerpted || len(items[0].Context) > 384 {
				t.Fatal("native summary does not obey complete escaped context capacity")
			}
		})
	}
}

func TestSessionContinuationNativeContextHandoffToolProvenanceWithoutPrivateContent(t *testing.T) {
	request := continuationPiTestMessage("user", "tool task")
	request["content"] = []map[string]any{{"type": "text", "text": "tool task"}, {"type": "image", "data": "AAEC", "mimeType": "image/png"}}
	call := continuationPiTestMessage("assistant", "")
	call["content"] = []map[string]any{{"type": "thinking", "thinking": "private-reasoning-token"},
		{"type": "toolCall", "id": "call1", "name": "bash", "arguments": map[string]any{"command": "private-command-token"}}}
	tool := continuationPiTestMessage("toolResult", "reported output")
	tool["toolCallId"], tool["toolName"], tool["isError"] = "call1", "bash", true
	final := continuationPiTestMessage("assistant", "reported failure")
	final["stopReason"] = "error"
	st, binding, _ := continuationPiImportFixture(t,
		continuationPiTestEntry("u1", "", request), continuationPiTestEntry("a1", "u1", call),
		continuationPiTestEntry("r1", "a1", tool), continuationPiTestEntry("a2", "r1", final))
	lease := continuationPiImportLease(t, st, "logical", binding)
	m, _, err := st.adoptContinuationPi(context.Background(), "logical", "s1", binding, lease)
	if err != nil {
		t.Fatal(err)
	}
	draft := continuationHandoff{Version: 1, SessionID: m.SessionID, ID: "h1", SourceSegmentID: "s1", TargetSegmentID: "s2", Generation: 1,
		Phase: continuationPrepared, Target: continuationBackendSelection{Driver: "codex-native", Profile: "target-home", Cwd: m.Workspace},
		Request: continuationRequest{TurnID: "next", Text: "next request"}}
	h, _, err := st.buildNativeSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
	if err != nil {
		t.Fatal(err)
	}
	items := decodeContinuationContext(t, h.History)
	if len(items) != 4 || items[0].NativeRole != "user" || items[0].Outcome != "context_only" || len(items[0].Attachments) != 1 ||
		items[2].NativeRole != "toolResult" || items[2].Source.NativeTurnID != "r1" || len(items[2].Tools) != 1 || items[2].Tools[0].Outcome != "reported_error" ||
		items[2].Tools[0].Output != "reported output" || items[3].Outcome != "reported_error" {
		t.Fatal("tool/user/native status attribution changed")
	}
	for _, private := range []string{"private-reasoning-token", "private-command-token", "AAEC"} {
		if strings.Contains(h.History, private) {
			t.Fatalf("private historical content transferred: %s", private)
		}
	}
}

func TestSessionContinuationNativeContextHandoffSeparatesSameNativeEntryIDsAcrossSegments(t *testing.T) {
	st, m, draft, binding := continuationNativeHandoffFixture(t)
	raw, err := os.ReadFile(binding.NativePath)
	if err != nil {
		t.Fatal(err)
	}
	second := binding
	second.NativeSessionID = "native-pi-second"
	second.NativePath = filepath.Join(binding.Cwd, "second.jsonl")
	raw = bytes.Replace(raw, []byte(`"id":"native-pi"`), []byte(`"id":"native-pi-second"`), 1)
	if err := os.WriteFile(second.NativePath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	turns, _, err := readContinuationPiHistory(context.Background(), second)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range turns {
		if _, err := st.appendContinuationTurn(m.SessionID, "s2", entry); err != nil {
			t.Fatal(err)
		}
	}
	m.Segments = append(m.Segments, continuationSegment{ID: "s2", Binding: second, FirstTurn: "u1", LastTurn: "u2"})
	m.ActiveSegmentID = "s2"
	m, err = st.saveSessionContinuation(m)
	if err != nil {
		t.Fatal(err)
	}
	draft.SourceSegmentID, draft.TargetSegmentID = "s2", "s3"
	h, _, err := st.buildNativeSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
	if err != nil {
		t.Fatal(err)
	}
	items := decodeContinuationContext(t, h.History)
	if len(items) != 8 || items[0].Source.SegmentID != "s1" || items[4].Source.SegmentID != "s2" || items[0].Source.NativeTurnID != items[4].Source.NativeTurnID {
		t.Fatal("same native entry IDs collided across segments")
	}
	m.ContextBoundary = &continuationTurnRef{SegmentID: "s2", TurnID: "u2", NativeTurnID: "u2"}
	m, err = st.saveSessionContinuation(m)
	if err != nil {
		t.Fatal(err)
	}
	h, _, err = st.buildNativeSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
	if err != nil {
		t.Fatal(err)
	}
	items = decodeContinuationContext(t, h.History)
	if len(items) != 2 || items[0].Source.SegmentID != "s2" || items[0].Source.NativeTurnID != "u2" {
		t.Fatal("logical boundary included preceding segment or request")
	}
}
