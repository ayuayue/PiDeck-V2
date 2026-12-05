//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

// A new target has exactly one user request. Only an unambiguous, linear native
// reply ending at its matching terminal fact can become the initial snapshot.
// An empty expected stop is reserved for explicit offline recovery after the
// caller has proved sender retirement; the native terminal still needs its
// complete attribution and a recognized stop reason.
func continuationCodeBuddyTerminalProjection(ctx context.Context, binding continuationNativeBinding,
	h continuationHandoff, stop string) (t turn, before continuationNativeFile, assets []continuationCodeBuddyImageAsset, err error) {
	t = turn{ID: h.Request.TurnID, Prompt: h.Request.Text, sourceEntryID: h.NativeTurnID,
		Images: slices.Clone(h.Request.Images), Status: chat.Completed}
	for i := range t.Images {
		t.Images[i].Data = slices.Clone(t.Images[i].Data)
	}
	requestID, rootID, last := "", "", ""
	terminal := false
	calls := map[string]*toolRun{}
	before, err = readContinuationCodeBuddyRecords(ctx, binding, func(r continuationCodeBuddyRecord) error {
		if r.Type == "session-meta" || r.Type == "ai-title" {
			return nil
		}
		if terminal || r.ID == "" || r.Timestamp <= 0 {
			return errors.New("CodeBuddy terminal history contains late or unidentified work")
		}
		at := time.UnixMilli(r.Timestamp)
		if r.Type == "message" && r.Role == "user" {
			if last != "" || r.ID != h.NativeTurnID || r.Cwd == "" || r.ProviderData.RequestID == "" || r.ProviderData.SkipRun {
				return errContinuationConflict
			}
			if err := checkContinuationCodeBuddyRequest(ctx, binding, r.Content, h); err != nil {
				return err
			}
			requestID, rootID, last, t.Start = r.ProviderData.RequestID, r.ProviderData.RootRequestID, r.ID, at
			return nil
		}
		if last == "" || r.ParentID != last || (r.ProviderData.RequestID != "" && r.ProviderData.RequestID != requestID) ||
			(r.ProviderData.RootRequestID != "" && r.ProviderData.RootRequestID != rootID) {
			return errors.New("CodeBuddy terminal history has foreign or non-linear attribution")
		}
		last = r.ID
		if r.ProviderData.Model != "" {
			t.Model = r.ProviderData.Model
		} else if r.RequestModelID != "" {
			t.Model = r.RequestModelID
		}
		if r.Type == "acp-terminal-state" {
			if r.RequestID != requestID || r.RootRequestID != rootID || !r.ProviderData.Terminal || !r.ProviderData.SkipRun ||
				(stop != "" && r.StopReason != stop) || at.Before(t.Start) {
				return errors.New("CodeBuddy native terminal fact does not match the request or expected response")
			}
			switch r.StopReason {
			case "end_turn", "max_tokens", "max_turn_requests", "refusal":
			case "cancelled":
				t.Status = chat.Cancelled
			default:
				return errors.New("CodeBuddy terminal fact has an unknown stop reason")
			}
			for _, call := range calls {
				if call.Status == chat.Running {
					return errors.New("CodeBuddy terminal history has an unresolved tool call")
				}
			}
			t.Err = continuationCodeBuddyTerminalError(r.Error)
			if t.Err != "" {
				t.Status = chat.Failed
			}
			t.End, terminal = at, true
			return nil
		}
		if r.ProviderData.SkipRun || continuationCodeBuddyTerminalError(r.ProviderData.Error) != "" {
			return errors.New("CodeBuddy reply contains unsupported injected or error content")
		}
		return appendContinuationCodeBuddyReply(ctx, binding, &t, r, calls, &assets)
	})
	if err == nil && !terminal {
		err = errors.New("CodeBuddy projection has no verified native terminal fact")
	}
	return t, before, assets, err
}

func appendContinuationCodeBuddyReply(ctx context.Context, binding continuationNativeBinding, t *turn, r continuationCodeBuddyRecord,
	calls map[string]*toolRun, assets *[]continuationCodeBuddyImageAsset) error {
	// Each native content item keeps its own step identity. Tool results update
	// only the exact preceding call, never an inferred or synthesized call.
	step := turnStep{ID: r.ID, Start: time.UnixMilli(r.Timestamp)}
	switch r.Type {
	case "message":
		text, err := continuationCodeBuddyText(r.Content, "output_text")
		if err != nil || r.Role != "assistant" {
			return errors.Join(errors.New("CodeBuddy assistant content is unsupported"), err)
		}
		step.Text, t.Final = text, text
	case "reasoning":
		raw := r.RawContent
		if len(raw) == 0 || string(raw) == "null" {
			raw = r.Content
		}
		text, err := continuationCodeBuddyText(raw, "reasoning_text")
		if err != nil {
			return err
		}
		step.Thinking = text
	case "function_call":
		if r.CallID == "" || r.Name == "" || calls[r.CallID] != nil {
			return errors.New("CodeBuddy tool call has missing or duplicate identity")
		}
		args := r.Arguments
		var encoded string
		if json.Unmarshal(args, &encoded) == nil {
			args = json.RawMessage(encoded)
		}
		if !json.Valid(args) {
			return errors.New("CodeBuddy tool call has invalid arguments")
		}
		step.Tools = []toolRun{{CallID: r.CallID, Name: r.Name, Invocation: string(args), Detail: string(args),
			Status: chat.Running, Start: step.Start}}
		calls[r.CallID] = &step.Tools[0]
		t.Tools++
	case "function_call_result":
		call := calls[r.CallID]
		if call == nil || call.Status != chat.Running || (r.Name != "" && r.Name != call.Name) {
			return errors.New("CodeBuddy tool result has no unique matching call")
		}
		status := chat.Completed
		switch r.Status {
		case "completed":
		case "failed":
			status = chat.Failed
		case "cancelled":
			status = chat.Cancelled
		default:
			return errors.New("CodeBuddy tool result is not terminal")
		}
		output, images, isError, err := continuationCodeBuddyToolOutput(ctx, binding, r, assets)
		if err != nil {
			return err
		}
		if isError && status == chat.Completed {
			status = chat.Failed
		}
		call.Output, call.Images, call.Status, call.IsError = output, images, status, isError || status != chat.Completed
		call.DurationMs = step.Start.Sub(call.Start).Milliseconds()
		if call.DurationMs < 0 {
			return errors.New("CodeBuddy tool result predates its call")
		}
		return nil
	default:
		return errors.New("CodeBuddy reply contains an unsupported record")
	}
	t.Steps = append(t.Steps, step)
	return nil
}

// Unsupported blocks are rejected rather than discarded from the saved turn.
func continuationCodeBuddyText(raw json.RawMessage, kind string) (string, error) {
	var text string
	if json.Unmarshal(raw, &text) == nil && string(raw) != "null" {
		return text, nil
	}
	type block struct {
		Type string  `json:"type"`
		Text *string `json:"text"`
	}
	var single block
	if json.Unmarshal(raw, &single) == nil && single.Type == kind && single.Text != nil {
		return *single.Text, nil
	}
	var blocks []block
	if len(raw) == 0 || string(raw) == "null" || json.Unmarshal(raw, &blocks) != nil {
		return "", errors.New("CodeBuddy reply has unsupported content encoding")
	}
	for _, block := range blocks {
		if block.Type != kind || block.Text == nil {
			return "", errors.New("CodeBuddy reply contains an unknown content block")
		}
		text += *block.Text
	}
	return text, nil
}
