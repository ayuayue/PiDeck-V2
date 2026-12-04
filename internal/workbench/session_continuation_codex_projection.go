//go:build !js && !android && !ios

package workbench

import (
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

// One native turn owns this display accumulator. It never writes on the reader
// goroutine or replaces the UI's running turn. Before acknowledgement, events
// remain attributed to their native turn ID; only the confirmed ID is replayed.
type continuationCodexProjection struct {
	mu      sync.Mutex
	sid     string
	id      string
	pending []continuationCodexEvent
	ended   bool
	invalid bool
	turn    turn
}

type continuationCodexEvent struct {
	id     string
	update acpUpdate
	end    bool
}

func newContinuationCodexProjection(c continuationSwitch) *continuationCodexProjection {
	t := turn{ID: c.Handoff.Request.TurnID, Prompt: c.Handoff.Request.Text, Status: chat.Running,
		Images: slices.Clone(c.Handoff.Request.Images)}
	for i := range t.Images {
		t.Images[i].Data = slices.Clone(t.Images[i].Data)
	}
	for _, segment := range c.Manifest.Segments {
		if segment.ID == c.Handoff.TargetSegmentID {
			return &continuationCodexProjection{sid: segment.Binding.NativeSessionID, turn: t}
		}
	}
	return &continuationCodexProjection{turn: t, invalid: true}
}

func (p *continuationCodexProjection) accept(id string, u acpUpdate, end bool) {
	if p == nil || u.SessionID != p.sid || u.SuppressContent {
		return
	}
	switch u.Kind {
	case "agent_message_chunk", "agent_thought_chunk", "tool_call", "tool_call_update":
	default:
		if !end {
			return
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ended {
		return
	}
	if id == "" {
		// An unattributed content event must not become another turn's text.
		p.invalid = true
		return
	}
	u.RawInput = slices.Clone(u.RawInput)
	u.Locations = slices.Clone(u.Locations)
	e := continuationCodexEvent{id: id, update: u, end: end}
	if p.id == "" {
		p.pending = append(p.pending, e)
		return
	}
	p.apply(e)
}

func (p *continuationCodexProjection) bind(id, model string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if id == "" || (p.id != "" && p.id != id) {
		p.invalid = true
		return
	}
	p.id, p.turn.sourceEntryID, p.turn.Model = id, id, model
	for _, event := range p.pending {
		p.apply(event)
	}
	p.pending = nil
}

func (p *continuationCodexProjection) apply(e continuationCodexEvent) {
	if e.id != p.id || p.ended {
		return
	}
	if e.end {
		p.ended = true
		return
	}
	u := e.update
	switch u.Kind {
	case "agent_message_chunk", "agent_thought_chunk":
		if len(p.turn.Steps) == 0 {
			p.addStep()
		}
		step := &p.turn.Steps[len(p.turn.Steps)-1]
		if u.Kind == "agent_message_chunk" {
			if step.Text == "" {
				step.TextAt = len(step.Tools)
			}
			step.Text += u.Text
		} else {
			step.Thinking += u.Text
		}
	case "tool_call", "tool_call_update":
		if u.ToolID == "" {
			p.invalid = true
			return
		}
		status := chat.Running
		switch u.Status {
		case "completed", "success":
			status = chat.Completed
		case "failed", "error":
			status = chat.Failed
		case "cancelled":
			status = chat.Cancelled
		}
		run := acpToolRun(u, status)
		for i := range p.turn.Steps {
			for j, previous := range p.turn.Steps[i].Tools {
				if previous.CallID == u.ToolID {
					p.turn.Steps[i].Tools[j] = mergeRun(previous, run)
					return
				}
			}
		}
		// Preserve an orphan result as a result with its native identity;
		// never manufacture the missing call's arguments or success status.
		if len(p.turn.Steps) == 0 || p.turn.Steps[len(p.turn.Steps)-1].Text != "" {
			p.addStep()
		}
		step := &p.turn.Steps[len(p.turn.Steps)-1]
		step.Tools = append(step.Tools, run)
		p.turn.Tools++
	}
}

func (p *continuationCodexProjection) addStep() {
	p.turn.Steps = append(p.turn.Steps, turnStep{ID: fmt.Sprintf("%s-s%d", p.turn.ID, len(p.turn.Steps))})
}

// No partial snapshot is frozen as a finished turn. On disconnect the accepted
// transaction stays pending for native-history reconciliation by its owner.
func (p *continuationCodexProjection) finish(result codexPromptResult, nativeErr error) (turn, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.invalid || p.id == "" || p.id != result.TurnID || !p.ended || !result.Terminal {
		return turn{}, errors.New("Codex projection has no verified native terminal turn")
	}
	p.turn.Status = chat.Completed
	if result.Stop == "cancelled" {
		p.turn.Status = chat.Cancelled
	} else if nativeErr != nil {
		p.turn.Status = chat.Failed
	}
	if nativeErr != nil {
		p.turn.Err = nativeErr.Error()
	}
	for i := len(p.turn.Steps) - 1; i >= 0; i-- {
		if p.turn.Steps[i].Text != "" {
			p.turn.Final = p.turn.Steps[i].Text
			break
		}
	}
	return p.turn, nil
}
