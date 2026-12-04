//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestSessionContinuationPiContextRejectsUnverifiableSelection(t *testing.T) {
	for _, scenario := range []string{"missing boundary", "future boundary", "missing target", "future target", "missing replacement", "null content", "invalid content", "unknown entry", "unknown role", "system checkpoint", "empty summary", "negative tokens", "branch source", "custom type", "custom content"} {
		t.Run(scenario, func(t *testing.T) {
			user := continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "task"))
			row := continuationPiContextRecord("context_edit", "e1", "u1", map[string]any{"targetId": "u1", "replacement": map[string]any{"content": "replacement"}})
			entries := []map[string]any{user, row}
			switch scenario {
			case "missing boundary", "future boundary", "system checkpoint", "empty summary", "negative tokens":
				row["type"], row["summary"], row["firstKeptEntryId"] = "compaction", "summary", "u1"
				switch scenario {
				case "missing boundary":
					row["firstKeptEntryId"] = "missing"
				case "future boundary":
					row["firstKeptEntryId"] = "u2"
					entries = append(entries, continuationPiTestEntry("u2", "e1", continuationPiTestMessage("user", "future")))
				case "system checkpoint":
					row["systemMessage"] = map[string]any{"role": "system", "content": "do not migrate instructions"}
				case "empty summary":
					row["summary"] = ""
				case "negative tokens":
					row["tokensBefore"] = -1
				}
			case "missing target":
				row["targetId"] = "missing"
			case "future target":
				row["targetId"] = "u2"
				entries = append(entries, continuationPiTestEntry("u2", "e1", continuationPiTestMessage("user", "future")))
			case "missing replacement":
				delete(row, "replacement")
			case "null content":
				row["replacement"] = map[string]any{"content": nil}
			case "invalid content":
				row["replacement"] = map[string]any{"content": 42}
			case "unknown entry":
				row["type"] = "future-entry"
			case "unknown role":
				user["message"] = continuationPiTestMessage("future-role", "unknown")
			case "branch source":
				row["type"], row["summary"] = "branch_summary", "summary"
			case "custom type", "custom content":
				row["type"], row["content"] = "custom_message", "content"
				if scenario == "custom content" {
					row["customType"], row["content"] = "note", nil
				}
			}
			_, binding, _ := continuationPiImportFixture(t, entries...)
			if got, _, err := readContinuationPiContext(context.Background(), binding); err == nil || got != nil {
				t.Fatal("unverifiable context was returned")
			}
		})
	}
}

func TestSessionContinuationPiContextSelfBoundaryAndOlderSystem(t *testing.T) {
	for _, first := range []string{"c1", "s1"} {
		t.Run(first, func(t *testing.T) {
			_, binding, _ := continuationPiImportFixture(t,
				continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "discarded")),
				continuationPiTestEntry("s1", "u1", continuationPiTestMessage("system", "old instructions")),
				continuationPiContextRecord("compaction", "c1", "s1", map[string]any{"summary": "checkpoint", "firstKeptEntryId": first}))
			got, _, err := readContinuationPiContext(context.Background(), binding)
			if err != nil || !reflect.DeepEqual(continuationPiContextIDs(got), []string{"c1"}) {
				t.Fatalf("self/system range: %v, %v", continuationPiContextIDs(got), err)
			}
		})
	}
}

func TestSessionContinuationPiContextDoesNotMutateSourceAndHonorsCancellation(t *testing.T) {
	_, binding, _ := continuationPiImportFixture(t,
		continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "original")),
		continuationPiContextRecord("context_edit", "e1", "u1", map[string]any{"targetId": "u1", "replacement": map[string]any{"content": "new"}}))
	branch, _, err := readContinuationPiBranch(context.Background(), binding)
	if err != nil {
		t.Fatal(err)
	}
	got, err := projectContinuationPiContext(context.Background(), branch)
	if err != nil {
		t.Fatal(err)
	}
	got[0].Message.Content[0] = '['
	again, err := projectContinuationPiContext(context.Background(), branch)
	if err != nil || again[0].Message.text() != "new" {
		t.Fatal("caller mutation changed source context")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := readContinuationPiContext(ctx, binding); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled context read: %v", err)
	}
	if _, err := projectContinuationPiContext(ctx, branch); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled context selection: %v", err)
	}
}
