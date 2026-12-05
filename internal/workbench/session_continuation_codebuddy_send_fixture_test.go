//go:build !js && !android && !ios

package workbench

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Models the statically inspected native encodings, not a live CodeBuddy CLI
// or a promise that a particular provider accepts the test's synthetic images.
func continuationCodeBuddySendNativeFixture(t *testing.T, mode string, frame []byte) {
	t.Helper()
	var sent struct {
		Params struct {
			SessionID string `json:"sessionId"`
			Prompt    []struct {
				Type string `json:"type"`
				Text string `json:"text"`
				Data string `json:"data"`
				Mime string `json:"mimeType"`
			} `json:"prompt"`
		} `json:"params"`
	}
	if err := json.Unmarshal(frame, &sent); err != nil || len(sent.Params.Prompt) == 0 {
		t.Fatal("invalid frozen fixture frame", err)
	}
	home, cwd := os.Getenv("CODEBUDDY_CONFIG_DIR"), ""
	cwd, _ = os.Getwd()
	path := filepath.Join(home, "projects", continuationCodeBuddyProject(cwd), sent.Params.SessionID+".jsonl")
	if mode == "no-native" {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		return
	}
	content := []map[string]any{{"type": "input_text", "text": sent.Params.Prompt[0].Text}}
	imagePaths := []string{}
	for i, block := range sent.Params.Prompt[1:] {
		data, err := base64.StdEncoding.DecodeString(block.Data)
		if err != nil || block.Type != "image" {
			t.Fatal("invalid fixture image", err)
		}
		id := continuationContentHash(data)
		ext := "png"
		if block.Mime == "image/jpeg" {
			ext = "jpg"
		}
		blob := filepath.Join(home, "blobs", id[:2], id+"."+ext)
		if err := os.MkdirAll(filepath.Dir(blob), 0700); err != nil {
			t.Fatal(err)
		}
		stored := append([]byte(nil), data...)
		if mode == "wrong-image" && i == 0 {
			stored[0] ^= 255
		}
		if mode != "missing-blob" || i != 0 {
			if err := os.WriteFile(blob, stored, 0600); err != nil {
				t.Fatal(err)
			}
		}
		image := map[string]any{"type": "image_blob_ref", "blob_id": id, "mime": block.Mime, "size": len(data), "blob_path": blob}
		if mode == "wrong-mime" && i == 0 {
			image["mime"] = "image/jpeg"
		}
		if mode == "wrong-blob-path" && i == 0 {
			image["blob_path"] = filepath.Join(home, "foreign.png")
		}
		if mode != "missing-image" || i != 0 {
			content = append(content, image)
		}
		if mode == "image-paths" || mode == "wrapped-paths" || mode == "wrong-clipboard" || mode == "missing-clipboard" || mode == "unsafe-clipboard" {
			clipboard := filepath.Join(home, "clipboard-images", id+".png")
			if mode == "unsafe-clipboard" {
				clipboard = filepath.Join(home, "foreign-images", id+".png")
			}
			if err := os.MkdirAll(filepath.Dir(clipboard), 0700); err != nil {
				t.Fatal(err)
			}
			if mode == "wrong-clipboard" && i == 0 {
				data[0] ^= 255
			}
			if mode != "missing-clipboard" || i != 0 {
				if err := os.WriteFile(clipboard, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			markup := "<image_local_path>" + clipboard + "</image_local_path>"
			imagePaths = append(imagePaths, markup)
			if mode != "wrapped-paths" {
				content = append(content, map[string]any{"type": "input_text", "text": markup})
			}
		}
	}
	if mode == "wrapped" || mode == "wrapped-paths" {
		text := sent.Params.Prompt[0].Text
		for _, path := range imagePaths {
			text += " " + path
		}
		content[0]["text"] = "<user_query>" + text + "</user_query>"
	}
	if mode == "rewritten" {
		content[0]["text"] = "rewritten by an interceptor"
	}
	if mode == "unknown-block" {
		content = append(content, map[string]any{"type": "future-content", "text": "unknown"})
	}
	user := map[string]any{"type": "message", "role": "user", "id": "native-user-entry", "sessionId": sent.Params.SessionID, "cwd": cwd,
		"timestamp": 1796428800000, "content": content}
	if strings.HasPrefix(mode, "projection-") {
		user["providerData"] = map[string]any{"conversationRequestId": "conversation-request", "rootRequestId": "root-request"}
	}
	switch mode {
	case "wrong-session":
		user["sessionId"] = "foreign-session"
	case "wrong-cwd":
		user["cwd"] = filepath.Dir(cwd)
	case "missing-id":
		delete(user, "id")
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	encoder := json.NewEncoder(file)
	if mode != "no-user" {
		if err := encoder.Encode(user); err != nil {
			t.Fatal(err)
		}
	}
	if mode == "two-users" || mode == "duplicate-id" {
		if mode == "two-users" {
			user["id"] = "second-native-user"
		}
		if err := encoder.Encode(user); err != nil {
			t.Fatal(err)
		}
	}
	if strings.HasPrefix(mode, "projection-") {
		for _, row := range continuationCodeBuddyProjectionFixtureRows(sent.Params.SessionID, cwd, mode) {
			if err := encoder.Encode(row); err != nil {
				t.Fatal(err)
			}
		}
	}
	if mode == "partial-native" {
		_, _ = file.WriteString("{partial")
	}
	if mode == "malformed-native" {
		_, _ = file.WriteString("invalid-json\n")
	}
}
