//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/ui/chat"

	"example.com/pideck/internal/remotewire"
)

// Unlike the permissive display reader, conversion must not skip damaged or
// unsupported context. Only the last on-disk leaf's ancestry is imported.
type continuationPiEntry struct {
	Type             string          `json:"type"`
	ID               string          `json:"id"`
	ParentID         json.RawMessage `json:"parentId"`
	Timestamp        string          `json:"timestamp"`
	Version          int             `json:"version"`
	Cwd              string          `json:"cwd"`
	Message          json.RawMessage `json:"message"`
	Summary          string          `json:"summary"`
	FirstKeptEntryID string          `json:"firstKeptEntryId"`
	TokensBefore     int             `json:"tokensBefore"`
	FromID           string          `json:"fromId"`
	SystemMessage    json.RawMessage `json:"systemMessage"`
	TargetID         string          `json:"targetId"`
	Replacement      json.RawMessage `json:"replacement"`
	CustomType       string          `json:"customType"`
	Content          json.RawMessage `json:"content"`
	Display          bool            `json:"display"`
	parent           string
}

func readContinuationPiBranch(ctx context.Context, binding continuationNativeBinding) ([]continuationPiEntry, continuationNativeFile, error) {
	var empty continuationNativeFile
	if binding.Target != "" || binding.Driver != "pi" || binding.Profile == "" ||
		!filepath.IsAbs(binding.NativePath) || !filepath.IsAbs(binding.Cwd) || binding.NativeSessionID == "" {
		return nil, empty, errors.New("pi conversion requires a complete local native binding")
	}
	before, err := readContinuationNativeFile(ctx, binding.NativePath)
	if err != nil {
		return nil, empty, err
	}
	entries := map[string]continuationPiEntry{}
	leaf, lineNo := "", 0
	tail, err := readTail(binding.NativePath, 0, func(raw []byte) error {
		lineNo++
		if err := ctx.Err(); err != nil {
			return err
		}
		if !utf8.Valid(raw) {
			return errors.New("pi history contains invalid UTF-8")
		}
		var entry continuationPiEntry
		if err := json.Unmarshal(raw, &entry); err != nil {
			return fmt.Errorf("pi history line %d: %w", lineNo, err)
		}
		if _, err := time.Parse(time.RFC3339Nano, entry.Timestamp); err != nil {
			return fmt.Errorf("pi history line %d has no valid timestamp", lineNo)
		}
		if lineNo == 1 {
			if entry.Type != "session" || entry.Version != 3 || entry.ID != binding.NativeSessionID || !samePath(entry.Cwd, binding.Cwd) {
				return errors.New("pi history header does not match version, native identity or workspace")
			}
			return nil
		}
		if entry.Type == "session" || entry.ID == "" || len(entry.ParentID) == 0 {
			return errors.New("pi history has an invalid tree entry")
		}
		if _, exists := entries[entry.ID]; exists {
			return errors.New("pi history contains a duplicate entry identity")
		}
		if string(entry.ParentID) != "null" {
			if err := json.Unmarshal(entry.ParentID, &entry.parent); err != nil || entry.parent == "" {
				return errors.New("pi history has an invalid parent identity")
			}
			if _, exists := entries[entry.parent]; !exists {
				return errors.New("pi history refers to a missing or forward parent")
			}
		}
		entries[entry.ID], leaf = entry, entry.ID
		return nil
	})
	if err != nil {
		return nil, empty, err
	}
	if lineNo == 0 || tail.Consumed != before.info.Size() {
		return nil, empty, errContinuationSourceChanged
	}
	var branch []continuationPiEntry
	for id := leaf; id != ""; id = entries[id].parent {
		branch = append(branch, entries[id])
	}
	slices.Reverse(branch)
	return branch, before, nil
}

func readContinuationPiHistory(ctx context.Context, binding continuationNativeBinding) ([]turn, continuationNativeFile, error) {
	var empty continuationNativeFile
	branch, before, err := readContinuationPiBranch(ctx, binding)
	if err != nil {
		return nil, empty, err
	}
	messages, err := continuationPiBranchMessages(ctx, branch)
	if err != nil {
		return nil, empty, err
	}
	turns, err := continuationPiHistoryTurns(messages)
	if err != nil {
		return nil, empty, err
	}
	if err := checkContinuationPiFile(ctx, binding.NativePath, before); err != nil {
		return nil, empty, err
	}
	return turns, before, nil
}

func continuationPiHistoryTurns(messages []piMessage) ([]turn, error) {
	turns := turnsFromMessages(messages)
	requests, results, stops := map[string]piMessage{}, map[string]piMessage{}, map[string]string{}
	requestID := ""
	for _, message := range messages {
		switch message.Role {
		case "user":
			requestID = message.EntryID
			requests[requestID] = message
		case "assistant":
			stops[requestID] = message.StopReason
		case "toolResult":
			results[message.ToolCallID] = message
		}
	}
	for i := range turns {
		// Stable native entry IDs replace the display reader's ordinal IDs.
		turns[i].ID = turns[i].sourceEntryID
		turns[i].sourcePrompt = ""
		request := requests[turns[i].ID]
		turns[i].Images = continuationPiImages(request.blocks())
		if turns[i].ID == "" || turns[i].running() {
			return nil, errors.New("pi history contains an unowned turn")
		}
		switch stops[turns[i].ID] {
		case "aborted":
			turns[i].Status = chat.Cancelled
		case "error":
			turns[i].Status = chat.Failed
		}
		for j := range turns[i].Steps {
			for k := range turns[i].Steps[j].Tools {
				tool := &turns[i].Steps[j].Tools[k]
				if result, ok := results[tool.CallID]; ok {
					tool.Output = piBlockText(result.blocks())
					tool.Images = continuationPiImages(result.blocks())
				}
				// A verified tool result may report cancellation independently.
				if tool.Status == chat.Running || tool.Status == chat.Waiting {
					return nil, errors.New("pi history has unfinished tool state")
				}
			}
		}
	}
	return turns, nil
}

func checkContinuationPiFile(ctx context.Context, path string, before continuationNativeFile) error {
	after, err := readContinuationNativeFile(ctx, path)
	if err != nil {
		return err
	}
	if !os.SameFile(before.info, after.info) || before.info.Size() != after.info.Size() ||
		!before.info.ModTime().Equal(after.info.ModTime()) || before.tail != after.tail {
		return errContinuationSourceChanged
	}
	return nil
}

func continuationPiBranchMessages(ctx context.Context, branch []continuationPiEntry) ([]piMessage, error) {
	var messages []piMessage
	calls, seenCalls := map[string]bool{}, map[string]bool{}
	prompt, answered := false, false
	for _, entry := range branch {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		switch entry.Type {
		case "model_change", "thinking_level_change", "label", "session_info", "usage", "custom":
			continue // Native state-only records do not contribute model context.
		case "message":
		default:
			return nil, fmt.Errorf("pi conversion does not yet support active context entry %q", entry.Type)
		}
		var m piMessage
		if err := json.Unmarshal(entry.Message, &m); err != nil {
			return nil, fmt.Errorf("pi message %s: %w", entry.ID, err)
		}
		m.EntryID = entry.ID
		if m.Timestamp <= 0 {
			at, _ := time.Parse(time.RFC3339Nano, entry.Timestamp)
			m.Timestamp = at.UnixMilli()
		}
		if err := validateContinuationPiContent(m); err != nil {
			return nil, err
		}
		switch m.Role {
		case "user":
			if len(calls) != 0 || (prompt && !answered) {
				return nil, errors.New("pi history contains an unresolved request")
			}
			prompt, answered = true, false
		case "assistant":
			switch m.StopReason {
			case "stop", "length", "toolUse", "error", "aborted":
			default:
				return nil, errors.New("pi history contains an unknown assistant stop reason")
			}
			if !prompt {
				return nil, errors.New("pi history contains an assistant without a request")
			}
			answered = len(m.toolCalls()) == 0
			for _, call := range m.toolCalls() {
				if seenCalls[call.ID] {
					return nil, errors.New("pi history contains a duplicate tool call identity")
				}
				calls[call.ID], seenCalls[call.ID] = true, true
			}
		case "toolResult":
			if !calls[m.ToolCallID] {
				return nil, errors.New("pi history contains an unowned tool result")
			}
			delete(calls, m.ToolCallID)
		default:
			return nil, fmt.Errorf("pi conversion does not yet support message role %q", m.Role)
		}
		messages = append(messages, m)
	}
	if len(calls) != 0 || (prompt && !answered) {
		return nil, errors.New("pi history contains unfinished native work")
	}
	return messages, nil
}

// Conversion retains source bytes; preview limits belong to the renderer.
// validateContinuationPiContent has already verified the base64 payloads.
func continuationPiImages(blocks []piContent) []remotewire.Image {
	var images []remotewire.Image
	for _, block := range blocks {
		if block.Type == "image" {
			data, _ := base64.StdEncoding.DecodeString(block.Data)
			images = append(images, remotewire.Image{Data: data, MimeType: block.MimeType, Name: "图片"})
		}
	}
	return images
}

func validateContinuationPiContent(m piMessage) error {
	if len(m.Content) == 0 || string(m.Content) == "null" {
		return errors.New("pi history contains invalid message content")
	}
	var text string
	if json.Unmarshal(m.Content, &text) == nil {
		if m.Role != "user" {
			return errors.New("pi conversion requires structured assistant and tool content")
		}
		return nil
	}
	var blocks []piContent
	if json.Unmarshal(m.Content, &blocks) != nil {
		return errors.New("pi history contains invalid message content")
	}
	for _, block := range blocks {
		switch block.Type {
		case "text":
		case "thinking":
			if m.Role != "assistant" {
				return errors.New("pi history contains misplaced reasoning")
			}
		case "toolCall":
			if m.Role != "assistant" || block.ID == "" || block.Name == "" || len(block.Arguments) == 0 || !json.Valid(block.Arguments) {
				return errors.New("pi history contains an invalid tool call")
			}
		case "image":
			if m.Role == "assistant" || block.MimeType == "" {
				return errors.New("pi history contains an unsupported image")
			}
			if _, err := base64.StdEncoding.DecodeString(block.Data); err != nil {
				return errors.New("pi history contains invalid image data")
			}
		default:
			return fmt.Errorf("pi history contains unsupported content %q", block.Type)
		}
	}
	return nil
}
