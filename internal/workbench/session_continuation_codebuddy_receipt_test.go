//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSessionContinuationCodeBuddyReceiptNeverStripsUserMarkup(t *testing.T) {
	for _, text := range []string{"keep <user_query>literal</user_query> exactly", "  keep leading and trailing whitespace  ", "<system-reminder>user-authored text</system-reminder>", "line one\nline two"} {
		t.Run(text, func(t *testing.T) {
			h := continuationHandoff{Request: continuationRequest{Text: text}}
			binding := continuationNativeBinding{NativePath: filepath.Join(t.TempDir(), "projects", "workspace", "native.jsonl")}
			for _, candidate := range []struct {
				text  string
				valid bool
			}{
				{text, true}, {"<user_query>" + text + "</user_query>", true},
				{"<system-reminder>unverified addition</system-reminder>" + text, false},
				{"<user_query>" + text + " unverified addition</user_query>", false},
			} {
				raw, _ := json.Marshal([]map[string]any{{"type": "input_text", "text": candidate.text}})
				err := checkContinuationCodeBuddyRequest(context.Background(), binding, raw, h)
				if (err == nil) != candidate.valid {
					t.Fatalf("native text %q: %v; valid=%t", candidate.text, err, candidate.valid)
				}
			}
		})
	}
}

func TestSessionContinuationCodeBuddyReceiptRejectsUnknownOrForeignTail(t *testing.T) {
	for _, mode := range []string{"unknown-record", "foreign-tail", "invalid-role", "duplicate-tail-id", "invalid-utf8", "blank-line", "missing-cwd", "relative-cwd", "empty-file", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			root, cwd := t.TempDir(), t.TempDir()
			path := filepath.Join(root, "native.jsonl")
			binding := continuationNativeBinding{Driver: "acp", Preset: "codebuddy", Profile: "test-profile", NativeSessionID: "native", NativePath: path, Cwd: cwd}
			h := continuationHandoff{Request: continuationRequest{Text: "exact input"}}
			user := map[string]any{"type": "message", "role": "user", "id": "native-user", "sessionId": "native", "cwd": cwd,
				"content": []map[string]any{{"type": "input_text", "text": "exact input"}}}
			if mode == "missing-cwd" {
				delete(user, "cwd")
			}
			if mode == "relative-cwd" {
				user["cwd"] = "relative"
			}
			raw, _ := json.Marshal(user)
			raw = append(raw, '\n')
			tail := map[string]any{"type": "message", "role": "assistant", "id": "assistant-id", "sessionId": "native", "cwd": cwd}
			switch mode {
			case "unknown-record":
				tail["type"] = "future-record"
			case "foreign-tail":
				tail["sessionId"] = "foreign"
			case "invalid-role":
				tail["role"] = "system"
			case "duplicate-tail-id":
				tail["id"] = "native-user"
			case "invalid-utf8":
				raw = append(raw, []byte{'"', 0xff, '"', '\n'}...)
			case "blank-line":
				raw = append(raw, '\n')
			case "empty-file":
				raw = nil
			}
			if mode == "unknown-record" || mode == "foreign-tail" || mode == "invalid-role" || mode == "duplicate-tail-id" {
				line, _ := json.Marshal(tail)
				raw = append(raw, append(line, '\n')...)
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if mode == "cancelled" {
				cancel()
			}
			if id, err := continuationCodeBuddyNativeReceipt(ctx, binding, h); err == nil || id != "" {
				t.Fatalf("invalid native history established receipt %q: %v", id, err)
			}
		})
	}
}
