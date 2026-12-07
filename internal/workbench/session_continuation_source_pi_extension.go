//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

const (
	continuationPiCommand   = "pideck-continuation"
	continuationPiStatusKey = "pideck:continuation"
	continuationPiMaxStatus = 16 << 10
)

// Version 1 is an observation protocol, not a complete work/freeze capability.
// In particular, neither a zero queue nor this extension's own idle state can
// establish that unrelated extensions have no work left to deliver.
type continuationPiInspection struct {
	Version            int    `json:"version"`
	Kind               string `json:"kind"`
	RequestID          string `json:"requestID"`
	SessionID          string `json:"sessionId"`
	SessionFile        string `json:"sessionFile"`
	IsIdle             *bool  `json:"isIdle"`
	HasPendingMessages *bool  `json:"hasPendingMessages"`
	BackgroundKnown    *bool  `json:"backgroundKnown"`
	FreezeSupported    *bool  `json:"freezeSupported"`
}

// All fields are guarded by client.mu and exist for one serialized inspection.
type continuationPiProbe struct {
	requestID string
	command   string
	message   string
	reply     *continuationPiInspection
}

// Control statuses never reach the UI. Only the exact expected inspection may
// cross a held input fence; announcements, duplicates and late replies revoke
// that owner just as other unsolicited pi events do.
func (c *piClient) captureContinuationPiStatus(req uiRequest) bool {
	if req.Method != "setStatus" || req.StatusKey != continuationPiStatusKey {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var result continuationPiInspection
	valid := req.StatusText != nil && len(*req.StatusText) <= continuationPiMaxStatus &&
		json.Unmarshal([]byte(*req.StatusText), &result) == nil && result.Version == 1
	if r := c.continuationSource; r != nil {
		p := r.probe
		if !c.closed && !r.invalid && !r.revoked.Load() && valid && p != nil && p.command == "prompt" && p.reply == nil &&
			result.Kind == "inspection" && result.RequestID == p.requestID && result.SessionID == r.sessionID &&
			samePath(result.SessionFile, r.sessionFile) && result.IsIdle != nil && result.HasPendingMessages != nil &&
			result.BackgroundKnown != nil && !*result.BackgroundKnown && result.FreezeSupported != nil && !*result.FreezeSupported {
			p.reply = &result
		} else {
			r.invalid = true
		}
	} else {
		// Availability is only a hint to query get_commands. It never permits a
		// slash command by itself, nor does it survive an unsupported reply.
		c.continuationAvailable = !c.closed && valid && result.Kind == "available"
	}
	return true
}

func (r *continuationPiSource) inspectExtension(ctx context.Context) (*continuationPiInspection, error) {
	c := r.client
	c.mu.Lock()
	if c.closed || c.continuationSource != r || r.invalid || r.revoked.Load() || r.probe != nil {
		c.mu.Unlock()
		return nil, errContinuationSourceBusy
	}
	c.seq++
	p := &continuationPiProbe{requestID: fmt.Sprintf("continuation-%d", c.seq), command: "get_commands"}
	p.message = "/" + continuationPiCommand + " " + p.requestID
	r.probe = p
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		r.probe = nil
		c.mu.Unlock()
	}()

	var commands struct {
		Commands []struct {
			Name   string `json:"name"`
			Source string `json:"source"`
		} `json:"commands"`
	}
	if err := c.callReserved(ctx, map[string]any{"type": "get_commands"}, &commands, 5*time.Second, r); err != nil {
		return nil, err
	}
	found := 0
	for _, cmd := range commands.Commands {
		if cmd.Name == continuationPiCommand {
			found++
			if cmd.Source != "extension" {
				return nil, errContinuationSourceBusy
			}
		}
	}
	if found != 1 {
		// Unknown slash commands reach the model; never probe by sending one.
		return nil, errContinuationSourceBusy
	}
	c.mu.Lock()
	p.command = "prompt"
	c.mu.Unlock()
	var disposition struct {
		Disposition string `json:"disposition"`
	}
	if err := c.callReserved(ctx, map[string]any{"type": "prompt", "message": p.message}, &disposition, 5*time.Second, r); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.continuationSource != r || r.invalid || r.revoked.Load() || ctx.Err() != nil ||
		disposition.Disposition != "handled" || p.reply == nil {
		return nil, errContinuationSourceBusy
	}
	return p.reply, nil
}

// c.mu is held. A probe permits only its current command, with no user message,
// images, delivery mode or other prompt modifiers smuggled into the request.
func (p *continuationPiProbe) allows(cmd map[string]any) bool {
	if cmd["type"] != p.command {
		return false
	}
	expected := 1
	if p.command == "prompt" {
		expected++
		if cmd["message"] != p.message {
			return false
		}
	}
	if _, ok := cmd["id"]; ok {
		expected++
	}
	return len(cmd) == expected
}
