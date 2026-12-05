//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSessionContinuationCodeBuddyProjectionSupplementRejectsLossyContent(t *testing.T) {
	for name, supplement := range map[string]any{
		"scalar": "extra output", "array": []string{"extra"}, "boolean": true,
		"unknown-field": map[string]any{"future": "not projected"},
		"metadata":      map[string]any{"toolMetaData": map[string]any{"file": "changed"}},
		"boolean-error": map[string]any{"error": true}, "object-error": map[string]any{"error": map[string]any{"message": "bad"}},
		"null-error": map[string]any{"error": nil}, "numeric-title": map[string]any{"title": 123},
		"null-content": map[string]any{"content": nil}, "object-content": map[string]any{"content": map[string]any{"future": "output"}},
		"image":             map[string]any{"content": []map[string]any{{"type": "image", "data": "AAA="}}},
		"blob":              map[string]any{"content": []map[string]any{{"type": "image_blob_ref", "blob_id": "missing"}}},
		"serialized-image":  map[string]any{"content": `[{"type":"image_blob_ref","blob_id":"missing"}]`},
		"mixed-content":     map[string]any{"content": []map[string]any{{"type": "text", "text": "keep"}, {"type": "image", "data": "AAA="}}},
		"missing-text":      map[string]any{"content": []map[string]any{{"type": "text"}}},
		"null-text":         map[string]any{"content": []map[string]any{{"type": "text", "text": nil}}},
		"extra-block-field": map[string]any{"content": []map[string]any{{"type": "text", "text": "keep", "image": "lost"}}},
	} {
		t.Run(name, func(t *testing.T) {
			st, c, run, _ := continuationCodeBuddyProjectionFixture(t, "projection-normal")
			rewriteContinuationCodeBuddyProjection(t, run.binding.NativePath, func(rows []map[string]any) []map[string]any {
				rows[4]["providerData"] = map[string]any{"toolResult": supplement}
				return rows
			})
			native, err := os.ReadFile(run.binding.NativePath)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := run.complete(context.Background(), c.token()); err == nil {
				t.Fatal("unsupported supplemental content was silently discarded")
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != continuationAccepted {
				t.Fatal("unsupported content cleared native receipt", err)
			}
			m, err := st.readSessionContinuation(c.Manifest.SessionID)
			if err != nil || m.PendingHandoffID != c.Handoff.ID || m.Segments[1].FirstTurn != "" {
				t.Fatal("unsupported content published terminal references", err)
			}
			path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("unsupported content was saved")
			}
			after, err := os.ReadFile(run.binding.NativePath)
			if err != nil || string(after) != string(native) {
				t.Fatal("unsupported native evidence changed", err)
			}
		})
	}
}

func TestSessionContinuationCodeBuddyProjectionSupplementDecodesSerializedText(t *testing.T) {
	for _, raw := range []string{`{"content":"[{\"type\":\"text\",\"text\":\"first\\n\"},{\"type\":\"text\",\"text\":\"second\"}]"}`, `{"content":[]}`, `null`, `{}`} {
		r := continuationCodeBuddyRecord{Output: json.RawMessage(`"original"`)}
		r.ProviderData.ToolResult = json.RawMessage(raw)
		var assets []continuationCodeBuddyImageAsset
		text, images, isError, err := continuationCodeBuddyToolOutput(context.Background(), continuationNativeBinding{}, r, &assets)
		want := "original"
		if raw != `{"content":[]}` && raw != `null` && raw != `{}` {
			want += "\n\n[CodeBuddy tool result content]\nfirst\nsecond"
		}
		if err != nil || isError || text != want || len(images) != 0 || len(assets) != 0 {
			t.Fatalf("supplement %s = %q, %v, %v", raw, text, isError, err)
		}
	}
}
