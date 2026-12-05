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

type continuationCodeBuddyRecord struct {
	Type           string          `json:"type"`
	ID             string          `json:"id"`
	ParentID       string          `json:"parentId"`
	SessionID      string          `json:"sessionId"`
	Cwd            string          `json:"cwd"`
	Role           string          `json:"role"`
	Timestamp      int64           `json:"timestamp"`
	Content        json.RawMessage `json:"content"`
	RawContent     json.RawMessage `json:"rawContent"`
	CallID         string          `json:"callId"`
	Name           string          `json:"name"`
	Arguments      json.RawMessage `json:"arguments"`
	Output         json.RawMessage `json:"output"`
	Status         string          `json:"status"`
	RequestID      string          `json:"requestId"`
	RootRequestID  string          `json:"rootRequestId"`
	StopReason     string          `json:"stopReason"`
	Error          json.RawMessage `json:"error"`
	RequestModelID string          `json:"requestModelId"`
	ProviderData   struct {
		RequestID     string          `json:"conversationRequestId"`
		RootRequestID string          `json:"rootRequestId"`
		Model         string          `json:"model"`
		SkipRun       bool            `json:"skipRun"`
		Terminal      bool            `json:"acpTerminalState"`
		Error         json.RawMessage `json:"error"`
		ToolResult    json.RawMessage `json:"toolResult"`
	} `json:"providerData"`
}

// Receipt parsing is deliberately stricter than the lossy history preview. It
// never strips injected markup or reconstructs missing identity from a slug.
func continuationCodeBuddyNativeReceipt(ctx context.Context, binding continuationNativeBinding, h continuationHandoff) (string, error) {
	id, _, err := readContinuationCodeBuddyReceipt(ctx, binding, h)
	return id, err
}

func readContinuationCodeBuddyReceipt(ctx context.Context, binding continuationNativeBinding,
	h continuationHandoff) (string, continuationNativeFile, error) {
	userID := ""
	before, err := readContinuationCodeBuddyRecords(ctx, binding, func(record continuationCodeBuddyRecord) error {
		if record.Type == "message" && record.Role == "user" {
			if userID != "" || record.ID == "" || !filepath.IsAbs(record.Cwd) || !samePath(record.Cwd, binding.Cwd) {
				return errors.New("CodeBuddy native request is ambiguous or lacks workspace identity")
			}
			if err := checkContinuationCodeBuddyRequest(ctx, binding, record.Content, h); err != nil {
				return err
			}
			userID = record.ID
		}
		return nil
	})
	if err != nil {
		return "", before, err
	}
	if userID == "" {
		return "", before, errors.New("CodeBuddy history has no native user acknowledgement")
	}
	return userID, before, nil
}

// A whole-file observation covers both request receipt and terminal projection.
// The callback cannot publish storage while the native file is being scanned.
func readContinuationCodeBuddyRecords(ctx context.Context, binding continuationNativeBinding,
	visit func(continuationCodeBuddyRecord) error) (before continuationNativeFile, err error) {
	if binding.Target != "" || binding.Driver != "acp" || binding.Preset != "codebuddy" || binding.Profile == "" ||
		binding.NativeSessionID == "" || !filepath.IsAbs(binding.NativePath) || !filepath.IsAbs(binding.Cwd) || visit == nil {
		return before, errors.New("CodeBuddy receipt requires a complete local native binding")
	}
	before, err = readContinuationNativeFile(ctx, binding.NativePath)
	if err != nil {
		return before, err
	}
	info, err := os.Lstat(binding.NativePath)
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(info, before.info) {
		return before, errContinuationSourceChanged
	}
	file, err := os.Open(binding.NativePath)
	if err != nil {
		return before, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(opened, before.info) || opened.Size() != before.info.Size() || !opened.ModTime().Equal(before.info.ModTime()) {
		return before, errContinuationSourceChanged
	}
	scan := bufio.NewScanner(file)
	scan.Buffer(make([]byte, 4096), continuationRecordBytes)
	ids := map[string]bool{}
	for scan.Scan() {
		if err := ctx.Err(); err != nil {
			return before, err
		}
		if !utf8.Valid(scan.Bytes()) {
			return before, errors.New("CodeBuddy receipt has invalid UTF-8")
		}
		var record continuationCodeBuddyRecord
		if err := json.Unmarshal(scan.Bytes(), &record); err != nil {
			return before, err
		}
		if record.SessionID != binding.NativeSessionID || (record.Cwd != "" && (!filepath.IsAbs(record.Cwd) || !samePath(record.Cwd, binding.Cwd))) ||
			(record.ID != "" && ids[record.ID]) {
			return before, errors.New("CodeBuddy receipt contains foreign or duplicate identity")
		}
		if record.ID != "" {
			ids[record.ID] = true
		}
		switch record.Type {
		case "session-meta", "ai-title", "reasoning", "function_call", "function_call_result", "acp-terminal-state":
		case "message":
			if record.Role != "user" && record.Role != "assistant" {
				return before, errors.New("CodeBuddy receipt contains an unknown message role")
			}
		default:
			return before, errors.New("CodeBuddy receipt contains an unknown record type")
		}
		if err := visit(record); err != nil {
			return before, err
		}
	}
	if err := scan.Err(); err != nil {
		return before, err
	}
	return before, checkContinuationCodeBuddyFile(ctx, before)
}
