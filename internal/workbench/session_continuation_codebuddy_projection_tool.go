//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"example.com/pideck/internal/remotewire"
)

// Supplemental display data is not interchangeable with the model-facing
// output. Keep both explicitly, and reject fields we cannot faithfully project.
func continuationCodeBuddyToolOutput(ctx context.Context, binding continuationNativeBinding, r continuationCodeBuddyRecord,
	assets *[]continuationCodeBuddyImageAsset) (string, []remotewire.Image, bool, error) {
	main, err := continuationCodeBuddyText(r.Output, "text")
	if err != nil {
		return "", nil, false, err
	}
	encoded, _ := json.Marshal(main)
	var images []remotewire.Image
	output, err := continuationCodeBuddyToolContent(ctx, binding, encoded, &images, assets)
	if err != nil {
		return "", nil, false, err
	}
	raw := bytes.TrimSpace(r.ProviderData.ToolResult)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return output, images, false, nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return "", nil, false, errors.New("CodeBuddy supplemental tool result is not an object")
	}
	values := map[string]string{}
	for key, value := range fields {
		switch key {
		case "title", "error":
			var text string
			if bytes.Equal(bytes.TrimSpace(value), []byte("null")) || json.Unmarshal(value, &text) != nil {
				return "", nil, false, errors.New("CodeBuddy supplemental tool label or error is not text")
			}
			values[key] = text
		case "content":
			// Native persistence can mirror the same blocks in both fields.
			// Validate them once and retain one ordered image collection.
			if continuationCodeBuddySameToolContent(encoded, value) {
				continue
			}
			text, err := continuationCodeBuddyToolContent(ctx, binding, value, &images, assets)
			if err != nil {
				return "", nil, false, err
			}
			values[key] = text
		default:
			return "", nil, false, errors.New("CodeBuddy tool result has an unsupported supplemental field")
		}
	}
	original := output
	for _, key := range []string{"title", "content", "error"} {
		if text := values[key]; text != "" && text != original {
			output += "\n\n[CodeBuddy tool result " + key + "]\n" + text
		}
	}
	return output, images, values["error"] != "", nil
}

func continuationCodeBuddySameToolContent(left, right json.RawMessage) bool {
	var leftText, rightText string
	if json.Unmarshal(left, &leftText) != nil {
		return false
	}
	if json.Unmarshal(right, &rightText) == nil && !bytes.Equal(bytes.TrimSpace(right), []byte("null")) {
		if leftText == rightText {
			return true
		}
		right = []byte(rightText)
	}
	left = []byte(leftText)
	if !bytes.HasPrefix(bytes.TrimSpace(left), []byte("[")) || !bytes.HasPrefix(bytes.TrimSpace(right), []byte("[")) {
		return false
	}
	var a, b bytes.Buffer
	return json.Compact(&a, left) == nil && json.Compact(&b, right) == nil && bytes.Equal(a.Bytes(), b.Bytes())
}
