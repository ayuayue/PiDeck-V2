//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
)

func TestSessionContinuationPiAdoptExistingContextRejectsInvalidRecordsBeforePublication(t *testing.T) {
	for _, scenario := range []string{"bad boundary", "bad old boundary", "missing target", "future target", "invalid replacement", "discarded malformed edit", "hidden unsupported content", "discarded hidden invalid content", "old system instructions", "unfinished request", "unfinished tool", "discarded unknown entry"} {
		t.Run(scenario, func(t *testing.T) {
			user := continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "task"))
			reply := continuationPiTestEntry("a1", "u1", continuationPiTestMessage("assistant", "answer"))
			row := continuationPiContextRecord("compaction", "c1", "a1", map[string]any{"summary": "summary", "firstKeptEntryId": "u1"})
			rows := []map[string]any{user, reply, row}
			switch scenario {
			case "bad boundary", "bad old boundary":
				row["firstKeptEntryId"] = "missing"
			case "missing target", "future target", "invalid replacement", "discarded malformed edit":
				row["type"], row["targetId"], row["replacement"] = "context_edit", "u1", map[string]any{"content": "edited"}
				switch scenario {
				case "missing target":
					row["targetId"] = "missing"
				case "future target":
					row["targetId"] = "u2"
					rows = append(rows, continuationPiTestEntry("u2", "c1", continuationPiTestMessage("user", "later task")), continuationPiTestEntry("a2", "u2", continuationPiTestMessage("assistant", "later answer")))
				case "invalid replacement":
					row["replacement"] = map[string]any{"content": []map[string]any{{"type": "future_content"}}}
				case "discarded malformed edit":
					delete(row, "replacement")
				}
			case "hidden unsupported content", "discarded hidden invalid content":
				row["type"], row["customType"], row["display"] = "custom_message", "extension-note", false
				row["content"] = []map[string]any{{"type": "future_content"}}
			case "old system instructions":
				row["systemMessage"] = map[string]any{"role": "system", "content": "source instructions"}
			case "unfinished request":
				row["parentId"], row["firstKeptEntryId"] = "u1", "c1"
				rows = []map[string]any{user, row}
			case "unfinished tool":
				reply["message"] = map[string]any{"role": "assistant", "stopReason": "toolUse", "content": []map[string]any{{"type": "toolCall", "id": "call", "name": "bash", "arguments": map[string]any{}}}}
				row["firstKeptEntryId"] = "c1"
			case "discarded unknown entry":
				row["type"] = "future_context"
			}
			if strings.HasPrefix(scenario, "discarded ") || scenario == "bad old boundary" || scenario == "old system instructions" {
				rows = append(rows, continuationPiContextRecord("compaction", "c2", "c1", map[string]any{"summary": "latest valid checkpoint", "firstKeptEntryId": "c2"}))
			}
			st, binding, original := continuationPiImportFixture(t, rows...)
			lease := continuationPiImportLease(t, st, "logical", binding)
			if _, _, err := st.adoptContinuationPi(context.Background(), "logical", "s1", binding, lease); err == nil {
				t.Fatal("invalid original/effective context was published")
			}
			manifests, failed := st.readSessionContinuationEntries()
			if len(manifests)+len(failed) != 0 {
				t.Fatal("rejected context import left a catalog identity")
			}
			after, err := os.ReadFile(binding.NativePath)
			if err != nil || !bytes.Equal(after, original) {
				t.Fatal("rejected context import changed native data")
			}
			assertContinuationPiStagingEmpty(t, st)
		})
	}
}

func TestSessionContinuationPiAdoptExistingContextOnlyNotesAndHiddenMessages(t *testing.T) {
	for _, kind := range []string{"compaction", "branch_summary", "custom_message", "hidden"} {
		t.Run(kind, func(t *testing.T) {
			row := continuationPiContextRecord(kind, "note", "", map[string]any{"summary": "quoted summary", "firstKeptEntryId": "note", "fromId": "other-branch", "customType": "extension-note", "content": "native-only context", "display": true})
			if kind == "hidden" {
				row["type"], row["display"] = "custom_message", false
			}
			st, binding, _ := continuationPiImportFixture(t, row)
			lease := continuationPiImportLease(t, st, "logical", binding)
			m, _, err := st.adoptContinuationPi(context.Background(), "logical", "s1", binding, lease)
			if err != nil {
				t.Fatal(err)
			}
			history, err := (&store{dir: st.dir}).readContinuationHistory(context.Background(), m)
			if err != nil {
				t.Fatal(err)
			}
			if kind == "hidden" {
				if len(history) != 0 || m.Segments[0].FirstTurn != "" {
					t.Fatal("hidden native context became a user-facing turn")
				}
			} else if len(history) != 1 || !history[0].System || history[0].Prompt != "" || history[0].sourceEntryID != "note" {
				t.Fatal("native context note became an ordinary user turn")
			}
			assertContinuationPiStagingEmpty(t, st)
		})
	}
}
