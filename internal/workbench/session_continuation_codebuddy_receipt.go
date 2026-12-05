//go:build !js && !android && !ios

package workbench

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"unicode/utf8"
)

// Receipt parsing is deliberately stricter than the lossy history preview. It
// never strips injected markup or reconstructs missing identity from a slug.
func continuationCodeBuddyNativeReceipt(ctx context.Context, binding continuationNativeBinding, h continuationHandoff) (string, error) {
	if binding.Target != "" || binding.Driver != "acp" || binding.Preset != "codebuddy" || binding.Profile == "" ||
		binding.NativeSessionID == "" || !filepath.IsAbs(binding.NativePath) || !filepath.IsAbs(binding.Cwd) {
		return "", errors.New("CodeBuddy receipt requires a complete local native binding")
	}
	before, err := readContinuationNativeFile(ctx, binding.NativePath)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(binding.NativePath)
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(info, before.info) {
		return "", errContinuationSourceChanged
	}
	file, err := os.Open(binding.NativePath)
	if err != nil {
		return "", err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(opened, before.info) || opened.Size() != before.info.Size() || !opened.ModTime().Equal(before.info.ModTime()) {
		return "", errContinuationSourceChanged
	}
	scan := bufio.NewScanner(file)
	scan.Buffer(make([]byte, 4096), continuationRecordBytes)
	ids, userID := map[string]bool{}, ""
	for scan.Scan() {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if !utf8.Valid(scan.Bytes()) {
			return "", errors.New("CodeBuddy receipt has invalid UTF-8")
		}
		var record struct {
			Type      string          `json:"type"`
			ID        string          `json:"id"`
			SessionID string          `json:"sessionId"`
			Cwd       string          `json:"cwd"`
			Role      string          `json:"role"`
			Content   json.RawMessage `json:"content"`
		}
		if err := json.Unmarshal(scan.Bytes(), &record); err != nil {
			return "", err
		}
		if record.SessionID != binding.NativeSessionID || (record.Cwd != "" && (!filepath.IsAbs(record.Cwd) || !samePath(record.Cwd, binding.Cwd))) ||
			(record.ID != "" && ids[record.ID]) {
			return "", errors.New("CodeBuddy receipt contains foreign or duplicate identity")
		}
		if record.ID != "" {
			ids[record.ID] = true
		}
		switch record.Type {
		case "session-meta", "ai-title", "reasoning", "function_call", "function_call_result":
		case "message":
			if record.Role != "user" && record.Role != "assistant" {
				return "", errors.New("CodeBuddy receipt contains an unknown message role")
			}
			if record.Role == "user" {
				if userID != "" || record.ID == "" || !filepath.IsAbs(record.Cwd) || !samePath(record.Cwd, binding.Cwd) {
					return "", errors.New("CodeBuddy native request is ambiguous or lacks workspace identity")
				}
				if err := checkContinuationCodeBuddyRequest(ctx, binding, record.Content, h); err != nil {
					return "", err
				}
				userID = record.ID
			}
		default:
			return "", errors.New("CodeBuddy receipt contains an unknown record type")
		}
	}
	if err := scan.Err(); err != nil {
		return "", err
	}
	if userID == "" {
		return "", errors.New("CodeBuddy history has no native user acknowledgement")
	}
	if err := checkContinuationCodeBuddyFile(ctx, before); err != nil {
		return "", err
	}
	return userID, nil
}
