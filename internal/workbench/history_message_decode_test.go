//go:build !js && !android && !ios

package workbench

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func legacyHistoryLineMessage(line []byte) (piMessage, bool) {
	var msg piMessage
	var entry struct {
		Type      string          `json:"type"`
		ID        string          `json:"id"`
		Timestamp string          `json:"timestamp"`
		Message   json.RawMessage `json:"message"`
	}
	if json.Unmarshal(line, &entry) != nil || entry.Type != "message" || len(entry.Message) == 0 || json.Unmarshal(entry.Message, &msg) != nil {
		return msg, false
	}
	msg.EntryID = entry.ID
	if msg.Timestamp == 0 {
		if at, err := time.Parse(time.RFC3339Nano, entry.Timestamp); err == nil {
			msg.Timestamp = at.UnixMilli()
		}
	}
	return msg, true
}

func TestHistoryLineMessageDecodeCompatibility(t *testing.T) {
	for _, raw := range []string{
		``, `null`, `[]`, `{"type":"message"}`, `{"type":"message","message":null}`,
		`{"type":"message","message":{}}`, `{"type":"message","message":42}`,
		`{"type":"message","message":{"role":"user","content":"old"}}`,
		`{"type":"message","id":"u","timestamp":"2026-01-01T00:00:00.123Z","message":{"role":"user","content":[{"type":"text","text":"new"}]}}`,
		`{"type":"message","timestamp":"invalid","message":{"timestamp":123,"unknown":true}}`,
		`{"type":"message","message":{"role":"user","content":"first"},"message":{"content":"second"}}`,
		`{"type":"message","message":{"role":"user","content":"first"},"message":null}`,
		`{"type":"message","message":null,"message":{"role":"assistant","content":[]}}`,
		`{"type":"message","message":42,"message":{"role":"user","content":"valid last"}}`,
		`{"type":"message","message":{"timestamp":"invalid"},"message":{"role":"user"}}`,
		`{"type":"message","message":{"role":"user"},"message":42}`,
		`{"type":"message","message":{"timestamp":"invalid"}}`,
		`{"type":"model_change","modelId":"new","message":42}`,
		`{"type":"context_edit","targetId":"u","replacement":{"content":"edit"}}`,
		`{"type":"message","MESSAGE":{"role":"user","content":"case"}}`,
		`{"type":"message","message":{"role":"user"}} trailing`,
		`{"type":"message","message":{"role":"user"}`,
	} {
		t.Run(raw, func(t *testing.T) {
			got, ok := historyLineMessage([]byte(raw))
			want, valid := legacyHistoryLineMessage([]byte(raw))
			if ok != valid || ok && !reflect.DeepEqual(got, want) {
				t.Fatalf("message decode differs: got=%#v valid=%v want=%#v valid=%v", got, ok, want, valid)
			}
		})
	}
}

func TestHistoryLineMessageOwnsReadBuffer(t *testing.T) {
	line := []byte(`{"type":"message","id":"u","message":{"role":"user","content":[{"type":"text","text":"kept"}]}}`)
	msg, ok := historyLineMessage(line)
	if !ok {
		t.Fatal("message was rejected")
	}
	for i := range line {
		line[i] = 'x'
	}
	if msg.EntryID != "u" || msg.Role != "user" || msg.text() != "kept" {
		t.Fatal("parsed message retained the reusable input buffer")
	}
}
