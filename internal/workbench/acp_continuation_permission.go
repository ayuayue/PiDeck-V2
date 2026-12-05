//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
)

// The caller binds this handler to its logical session and runtime generation.
// An expired callback has no authority to write to the private connection.
type continuationACPPermissionHandler func(context.Context, acpPermission) (string, error)

// Called by the reader with c.mu held. Bound retained IDs and allow only one
// unresolved request so neither replay nor concurrent approval can cross turns.
func (c *acpClient) queueContinuationPermission(input *continuationACPInput, id int, raw json.RawMessage) bool {
	if !input.permissionEnabled || input.replied || input.permission != nil || input.permissionIDs[id] || len(input.permissionIDs) >= 128 {
		return false
	}
	var p struct {
		SessionID string `json:"sessionId"`
		ToolCall  struct {
			ID    string `json:"toolCallId"`
			Title string `json:"title"`
		} `json:"toolCall"`
		Options []struct {
			ID   string `json:"optionId"`
			Name string `json:"name"`
			Kind string `json:"kind"`
		} `json:"options"`
	}
	if json.Unmarshal(raw, &p) != nil || p.SessionID != input.binding.NativeSessionID || p.ToolCall.ID == "" || len(p.Options) == 0 || len(p.Options) > 32 {
		return false
	}
	req := acpPermission{ID: id, SessionID: p.SessionID, ToolID: p.ToolCall.ID, Title: p.ToolCall.Title}
	seen := make(map[string]bool)
	for _, option := range p.Options {
		if option.ID == "" || seen[option.ID] {
			return false
		}
		switch option.Kind {
		case "allow_once", "allow_always", "reject_once", "reject_always":
		default:
			return false
		}
		seen[option.ID] = true
		req.Options = append(req.Options, acpPermissionOption{ID: option.ID, Name: option.Name, Kind: option.Kind})
	}
	input.permissionIDs[id] = true
	input.permission = &req
	input.permissions <- req
	return true
}

func (c *acpClient) answerContinuationPermission(ctx context.Context, input *continuationACPInput, req acpPermission, ask continuationACPPermissionHandler) error {
	c.mu.Lock()
	err := c.checkContinuationACP(input)
	if err == nil && (input.replied || input.permission == nil || input.permission.ID != req.ID || ask == nil) {
		err = errContinuationSourceBusy
	}
	c.mu.Unlock()
	if err != nil {
		return err
	}
	decisionCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	req.Done = decisionCtx.Done()
	// Keep a private list: UI code may retain or mutate its request copy.
	options := append([]acpPermissionOption(nil), req.Options...)
	type decision struct {
		choice string
		err    error
	}
	answered := make(chan decision, 1)
	go func() { choice, err := ask(decisionCtx, req); answered <- decision{choice, err} }()
	var result decision
	select {
	case result = <-answered:
	case <-ctx.Done():
		return ctx.Err()
	case <-input.failed:
		return errContinuationSourceBusy
	case <-c.done:
		return errors.New("ACP exited while permission was pending")
	}
	if result.err != nil {
		return result.err
	}
	outcome := map[string]string{"outcome": "cancelled"}
	if result.choice != "" {
		valid := false
		for _, option := range options {
			valid = valid || option.ID == result.choice
		}
		if !valid {
			return errors.New("ACP permission selected an unoffered option")
		}
		outcome = map[string]string{"outcome": "selected", "optionId": result.choice}
	}
	record, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"outcome": outcome}})
	if err != nil {
		return err
	}
	select {
	case input.client.writeGate <- struct{}{}:
		defer func() { <-input.client.writeGate }()
	case <-ctx.Done():
		return ctx.Err()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := errors.Join(c.checkContinuationACP(input), ctx.Err()); err != nil {
		return err
	}
	if input.replied || input.permission == nil || input.permission.ID != req.ID {
		return errContinuationSourceBusy
	}
	// Recheck ownership at the actual write, just like the one-shot prompt.
	if err := writeAgentRecord(ctx, c.in, append(record, '\n')); err != nil {
		return err
	}
	input.permission = nil
	return nil
}
