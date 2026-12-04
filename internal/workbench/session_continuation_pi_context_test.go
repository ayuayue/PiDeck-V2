//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func continuationPiContextRecord(kind, id, parent string, fields map[string]any) map[string]any {
	row := continuationPiTestEntry(id, parent, nil)
	delete(row, "message")
	row["type"] = kind
	for key, value := range fields {
		row[key] = value
	}
	return row
}

func continuationPiContextIDs(entries []continuationPiContextEntry) []string {
	var ids []string
	for _, entry := range entries {
		ids = append(ids, entry.SourceID)
	}
	return ids
}

func TestSessionContinuationPiContextCompactionRetainsOnlyNativeRange(t *testing.T) {
	_, binding, original := continuationPiImportFixture(t,
		continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "summarized-secret")),
		continuationPiTestEntry("a1", "u1", continuationPiTestMessage("assistant", "old reply")),
		continuationPiTestEntry("u2", "a1", continuationPiTestMessage("user", "retained task")),
		continuationPiTestEntry("a2", "u2", continuationPiTestMessage("assistant", "retained reply")),
		continuationPiContextRecord("compaction", "c1", "a2", map[string]any{"summary": "quoted checkpoint", "firstKeptEntryId": "u2", "tokensBefore": 100}),
		continuationPiTestEntry("u3", "c1", continuationPiTestMessage("user", "current task")),
		continuationPiTestEntry("a3", "u3", continuationPiTestMessage("assistant", "current reply")))
	projected, _, err := readContinuationPiContext(context.Background(), binding)
	if err != nil {
		t.Fatal(err)
	}
	if got := continuationPiContextIDs(projected); !reflect.DeepEqual(got, []string{"c1", "u2", "a2", "u3", "a3"}) {
		t.Fatalf("native range: %v", got)
	}
	if projected[0].Message.Role != "compactionSummary" || projected[0].Message.Summary != "quoted checkpoint" || projected[0].Message.TokensBefore != 100 {
		t.Fatal("compaction lost its native kind or checkpoint")
	}
	raw, _ := json.Marshal(projected)
	if bytes.Contains(raw, []byte("summarized-secret")) {
		t.Fatal("summarized history re-entered model context")
	}
	after, err := os.ReadFile(binding.NativePath)
	if err != nil || !bytes.Equal(after, original) {
		t.Fatal("context reading changed native data")
	}
	history, _, err := readContinuationPiHistory(context.Background(), binding)
	if err != nil || len(history) != 4 || history[0].Prompt != "summarized-secret" || !history[2].System || history[2].sourceEntryID != "c1" {
		t.Fatalf("full display history was replaced by compacted context: %v", err)
	}
}

func TestSessionContinuationPiContextLatestCompactionAndDiscardedEdits(t *testing.T) {
	_, binding, _ := continuationPiImportFixture(t,
		continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "retained original")),
		continuationPiContextRecord("context_edit", "e1", "u1", map[string]any{"targetId": "u1", "replacement": nil}),
		continuationPiContextRecord("compaction", "c1", "e1", map[string]any{"summary": "superseded summary", "firstKeptEntryId": "c1"}),
		continuationPiContextRecord("compaction", "c2", "c1", map[string]any{"summary": "latest summary", "firstKeptEntryId": "u1"}))
	projected, _, err := readContinuationPiContext(context.Background(), binding)
	if err != nil || !reflect.DeepEqual(continuationPiContextIDs(projected), []string{"c2"}) {
		t.Fatalf("retained edit and old checkpoint: %v, %v", continuationPiContextIDs(projected), err)
	}
	// A later checkpoint excluding the edit also excludes its effect. Its kept
	// range begins at the new user entry, not at an omitted earlier request.
	_, binding, _ = continuationPiImportFixture(t,
		continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "old")),
		continuationPiContextRecord("context_edit", "e1", "u1", map[string]any{"targetId": "u1", "replacement": nil}),
		continuationPiTestEntry("u2", "e1", continuationPiTestMessage("user", "kept")),
		continuationPiContextRecord("compaction", "c1", "u2", map[string]any{"summary": "latest", "firstKeptEntryId": "u2"}))
	projected, _, err = readContinuationPiContext(context.Background(), binding)
	if err != nil || !reflect.DeepEqual(continuationPiContextIDs(projected), []string{"c1", "u2"}) {
		t.Fatalf("discarded edit leaked: %v, %v", continuationPiContextIDs(projected), err)
	}
}

func TestSessionContinuationPiContextEditsPreserveIdentityAndMetadata(t *testing.T) {
	tool := continuationPiTestMessage("toolResult", "private original result")
	tool["toolCallId"], tool["toolName"], tool["isError"] = "native-call", "read", true
	_, binding, _ := continuationPiImportFixture(t,
		continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "private original task")),
		continuationPiTestEntry("a1", "u1", continuationPiTestMessage("assistant", "private original answer")),
		continuationPiTestEntry("r1", "a1", tool),
		continuationPiContextRecord("context_edit", "e1", "r1", map[string]any{"targetId": "u1", "replacement": map[string]any{"content": "first edit"}}),
		continuationPiContextRecord("context_edit", "e2", "e1", map[string]any{"targetId": "u1", "replacement": map[string]any{"content": "final edit"}}),
		continuationPiContextRecord("context_edit", "e3", "e2", map[string]any{"targetId": "a1", "replacement": nil}),
		continuationPiContextRecord("context_edit", "e4", "e3", map[string]any{"targetId": "r1", "replacement": map[string]any{"content": "sanitized result"}}))
	projected, _, err := readContinuationPiContext(context.Background(), binding)
	if err != nil || !reflect.DeepEqual(continuationPiContextIDs(projected), []string{"u1", "r1"}) {
		t.Fatalf("edited identities: %v, %v", continuationPiContextIDs(projected), err)
	}
	result := projected[1].Message
	if projected[0].Message.text() != "final edit" || result.text() != "sanitized result" || result.ToolCallID != "native-call" || result.ToolName != "read" || !result.IsError || result.EntryID != "r1" {
		t.Fatal("context edit altered metadata or lost replacement content")
	}
	var blocks []piContent
	if json.Unmarshal(result.Content, &blocks) != nil || len(blocks) != 1 || blocks[0].Type != "text" {
		t.Fatal("tool-result string replacement was not normalized")
	}
}

func TestSessionContinuationPiContextSummariesAndHiddenCustomRetainAttribution(t *testing.T) {
	_, binding, _ := continuationPiImportFixture(t,
		continuationPiContextRecord("branch_summary", "b1", "", map[string]any{"summary": "quoted branch", "fromId": "other-branch"}),
		continuationPiContextRecord("branch_summary", "b2", "b1", map[string]any{"summary": "", "fromId": "empty-branch"}),
		continuationPiContextRecord("custom", "state", "b2", map[string]any{"data": "not-model-context"}),
		continuationPiContextRecord("custom_message", "m1", "state", map[string]any{"content": "hidden but model-visible", "customType": "extension-note", "display": false}),
		continuationPiContextRecord("context_edit", "e1", "m1", map[string]any{"targetId": "m1", "replacement": map[string]any{"content": "edited extension context"}}))
	projected, _, err := readContinuationPiContext(context.Background(), binding)
	if err != nil || !reflect.DeepEqual(continuationPiContextIDs(projected), []string{"b1", "m1"}) {
		t.Fatalf("summary/custom attribution: %v, %v", continuationPiContextIDs(projected), err)
	}
	if projected[0].Message.Role != "branchSummary" || projected[0].Message.BranchSummaryFrm != "other-branch" || projected[1].Message.Role != "custom" || projected[1].Message.Display || projected[1].Message.text() != "edited extension context" {
		t.Fatal("summary or hidden custom context was treated as ordinary user dialogue")
	}
}

func TestSessionContinuationPiContextExcludesInactiveBranch(t *testing.T) {
	_, binding, _ := continuationPiImportFixture(t,
		continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "current")),
		continuationPiContextRecord("compaction", "old", "u1", map[string]any{"summary": "inactive", "firstKeptEntryId": "missing"}),
		continuationPiTestEntry("a1", "u1", continuationPiTestMessage("assistant", "current reply")))
	projected, _, err := readContinuationPiContext(context.Background(), binding)
	if err != nil || !reflect.DeepEqual(continuationPiContextIDs(projected), []string{"u1", "a1"}) {
		t.Fatalf("inactive context entered projection: %v, %v", continuationPiContextIDs(projected), err)
	}
}
