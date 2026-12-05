//go:build !js && !android && !ios

package workbench

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

func migrateLegacyTextSettings(source, destination string) error {
	var settings struct {
		Template string   `json:"enhanceSystemPrompt"`
		Quick    []string `json:"quickMessages"`
	}
	if err := readLegacyJSON(filepath.Join(source, "settings.json"), &settings); err != nil {
		return err
	}
	var firstErr error
	if strings.TrimSpace(settings.Template) != "" {
		path := filepath.Join(destination, promptTemplateFile)
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			if err := validatePromptTemplate(settings.Template); err != nil {
				firstErr = err
			} else {
				firstErr = writeFileAtomic(path, []byte(settings.Template), 0o600)
			}
		} else if err != nil {
			firstErr = err
		}
	}
	var quickRaw json.RawMessage
	if err := readLegacyJSON(filepath.Join(source, "quick-messages.json"), &quickRaw); err != nil {
		return errors.Join(firstErr, err)
	}
	if len(quickRaw) > 0 {
		if quickRaw[0] == '[' {
			if err := json.Unmarshal(quickRaw, &settings.Quick); err != nil {
				return errors.Join(firstErr, err)
			}
		} else {
			var envelope struct {
				Items []string `json:"items"`
			}
			if err := json.Unmarshal(quickRaw, &envelope); err != nil {
				return errors.Join(firstErr, err)
			}
			if envelope.Items == nil {
				return errors.Join(firstErr, fmt.Errorf("unrecognized quick-messages.json format"))
			}
			settings.Quick = envelope.Items
		}
	}
	if settings.Quick != nil {
		path := filepath.Join(destination, replyShortcutsFile)
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			data := defaultReplyShortcuts()
			data.QuickMessages = settings.Quick
			clean, err := prepareReplyShortcuts(data, true)
			if err != nil {
				return errors.Join(firstErr, err)
			}
			raw, err := yaml.Marshal(clean)
			if err == nil {
				err = writeFileAtomic(path, raw, 0o600)
			}
			return errors.Join(firstErr, err)
		} else if err != nil {
			return errors.Join(firstErr, err)
		}
	}
	return firstErr
}
