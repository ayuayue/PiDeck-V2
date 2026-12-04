//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"fmt"
	"time"

	"example.com/pideck/internal/remotewire"
)

type codexPromptResult struct {
	Stop     string
	TurnID   string
	Terminal bool
}

func codexPromptInput(text string, images []remotewire.Image) []map[string]any {
	input := []map[string]any{{"type": "text", "text": text, "text_elements": []any{}}}
	for _, image := range encodeImages(images) {
		if data, ok := image["data"].(string); ok {
			input = append(input, map[string]any{"type": "image", "url": fmt.Sprintf("data:%s;base64,%s", image["mimeType"], data)})
		}
	}
	return input
}

// beforeSend runs with the target turn reserved, before any turn/start write.
// accepted runs after positive confirmation and before waiting for completion.
// Neither callback runs on the protocol reader, so durable writes cannot hold
// up approvals or streaming events. An acceptance callback error retires the
// connection because the native request has already been consumed.
func (c *acpClient) promptCodexRun(ctx context.Context, sid, text string, images []remotewire.Image,
	beforeSend func() error, accepted func(string) error, projection *continuationCodexProjection) (result codexPromptResult, err error) {
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if c.isClosed() {
		return result, errors.New("Codex connection is closed")
	}
	input := codexPromptInput(text, images)
	x := c.codex
	x.mu.Lock()
	if sid != x.thread || x.active != nil {
		x.mu.Unlock()
		return result, errors.New("Codex thread is unavailable or running")
	}
	active := &codexActiveTurn{finished: make(chan codexTurn, 1), textItems: map[string]bool{}, projection: projection}
	x.active = active
	params := map[string]any{"threadId": sid, "input": input}
	if x.model != "" {
		params["model"] = x.model
	}
	if x.effort != "" {
		params["effort"] = x.effort
	}
	x.mu.Unlock()
	defer func() {
		x.mu.Lock()
		if x.active == active {
			x.active = nil
		}
		x.mu.Unlock()
	}()
	if beforeSend != nil {
		if err := beforeSend(); err != nil {
			return result, err
		}
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	var out struct {
		Turn codexTurn `json:"turn"`
	}
	if err := c.callContext(ctx, "turn/start", params, &out, 45*time.Second); err != nil {
		// A lost response may leave native work running. Do not reuse this
		// connection even if a completion notification arrived before EOF.
		c.retireCodexConnection()
		return result, err
	}
	if out.Turn.ID == "" {
		c.retireCodexConnection()
		return result, errors.New("Codex returned no turn ID")
	}
	x.mu.Lock()
	mismatch := active.id != "" && active.id != out.Turn.ID
	if !mismatch {
		active.id = out.Turn.ID
		if turn, ok := active.completed[out.Turn.ID]; ok {
			select {
			case active.finished <- turn:
			default:
			}
		}
		active.completed = nil
	}
	cancel, model := active.cancel, x.model
	x.mu.Unlock()
	if mismatch {
		c.retireCodexConnection()
		return result, errors.New("Codex returned a different turn ID than its notification")
	}
	result.TurnID = out.Turn.ID
	if projection != nil {
		projection.bind(out.Turn.ID, model)
	}
	if accepted != nil {
		if err := accepted(out.Turn.ID); err != nil {
			c.retireCodexConnection()
			return result, err
		}
	}
	if cancel {
		c.interruptCodex(sid, out.Turn.ID)
	}
	timer := time.NewTimer(6 * time.Hour)
	defer timer.Stop()
	finish := func(turn codexTurn) (codexPromptResult, error) {
		result.Terminal = turn.Status == "completed" || turn.Status == "interrupted" || turn.Status == "failed"
		switch turn.Status {
		case "completed":
			result.Stop = "end_turn"
			return result, nil
		case "interrupted":
			result.Stop = "cancelled"
			return result, nil
		default:
			if turn.Error != nil && turn.Error.Message != "" {
				return result, errors.New(turn.Error.Message)
			}
			return result, fmt.Errorf("Codex turn ended with status %q", turn.Status)
		}
	}
	for {
		select {
		case turn := <-active.finished:
			if turn.ID == out.Turn.ID {
				return finish(turn)
			}
		case <-c.done:
			// Completion may have been queued immediately before stdout EOF.
			select {
			case turn := <-active.finished:
				if turn.ID == out.Turn.ID {
					return finish(turn)
				}
			default:
			}
			return result, errors.New("Codex App Server disconnected during the turn")
		case <-ctx.Done():
			c.retireCodexConnection()
			return result, ctx.Err()
		case <-timer.C:
			c.interruptCodex(sid, out.Turn.ID)
			c.retireCodexConnection()
			return result, errors.New("Codex turn timed out")
		}
	}
}

func (c *acpClient) retireCodexConnection() {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	go c.stop()
}
