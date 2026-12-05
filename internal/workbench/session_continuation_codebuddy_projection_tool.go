//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
)

// Supplemental display data is not interchangeable with the model-facing
// output. Keep both explicitly, and reject fields we cannot faithfully project.
func continuationCodeBuddyToolOutput(r continuationCodeBuddyRecord) (string, bool, error) {
	output, err := continuationCodeBuddyText(r.Output, "text")
	if err != nil {
		return "", false, err
	}
	raw := bytes.TrimSpace(r.ProviderData.ToolResult)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return output, false, nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return "", false, errors.New("CodeBuddy supplemental tool result is not an object")
	}
	values := map[string]string{}
	for key, value := range fields {
		switch key {
		case "title", "error":
			var text string
			if bytes.Equal(bytes.TrimSpace(value), []byte("null")) || json.Unmarshal(value, &text) != nil {
				return "", false, errors.New("CodeBuddy supplemental tool label or error is not text")
			}
			values[key] = text
		case "content":
			text, err := continuationCodeBuddySupplementText(value)
			if err != nil {
				return "", false, err
			}
			values[key] = text
		default:
			return "", false, errors.New("CodeBuddy tool result has an unsupported supplemental field")
		}
	}
	original := output
	for _, key := range []string{"title", "content", "error"} {
		if text := values[key]; text != "" && text != original {
			output += "\n\n[CodeBuddy tool result " + key + "]\n" + text
		}
	}
	return output, values["error"] != "", nil
}

func continuationCodeBuddySupplementText(raw json.RawMessage) (string, error) {
	var text string
	if json.Unmarshal(raw, &text) == nil && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		// Native image handling may serialize content blocks inside a string.
		// Never mistake those references for a complete textual projection.
		encoded := strings.TrimSpace(text)
		if !strings.HasPrefix(encoded, "[") || !json.Valid([]byte(encoded)) {
			return text, nil
		}
		raw = json.RawMessage(encoded)
	}
	type block struct {
		Type string  `json:"type"`
		Text *string `json:"text"`
	}
	var blocks []block
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&blocks); err != nil || blocks == nil {
		return "", errors.New("CodeBuddy supplemental content is not a text block sequence")
	}
	var out strings.Builder
	for _, item := range blocks {
		if item.Type != "text" || item.Text == nil {
			return "", errors.New("CodeBuddy supplemental content has an unsupported block")
		}
		out.WriteString(*item.Text)
	}
	return out.String(), nil
}
