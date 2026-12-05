//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// A terminal ACP response is only a trigger for native receipt verification; it
// contains no native user entry ID. This primitive does not advance accepted.
// beforeSend owns the durable sending claim and source/target revalidation.
func (c *acpClient) promptContinuationACP(ctx context.Context, input *continuationACPInput, h continuationHandoff, beforeSend func() error) (string, error) {
	return c.promptContinuationACPWithPermission(ctx, input, h, beforeSend, nil)
}

func (c *acpClient) promptContinuationACPWithPermission(ctx context.Context, input *continuationACPInput, h continuationHandoff, beforeSend func() error, ask continuationACPPermissionHandler) (reason string, err error) {
	if input == nil || beforeSend == nil {
		return "", errContinuationSourceBusy
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	c.mu.Lock()
	if err := c.checkContinuationACP(input); err != nil || input.used || len(c.pending) != 0 ||
		input.generation != h.Generation || len(h.Request.Images) != 0 && !c.imageSupported || h.Target.Driver != input.binding.Driver || h.Target.Preset != input.binding.Preset ||
		h.Target.Target != input.binding.Target || h.Target.Profile != input.binding.Profile || h.Target.Cwd != input.binding.Cwd {
		c.mu.Unlock()
		return "", errContinuationSourceBusy
	}
	c.seq++
	id, gate := c.seq, c.writeGate
	c.mu.Unlock()
	prompt := append([]map[string]any{{"type": "text", "text": h.History + h.Request.Text}}, encodeImages(h.Request.Images)...)
	record, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": "session/prompt",
		"params": map[string]any{"sessionId": input.binding.NativeSessionID, "prompt": prompt}})
	if err != nil {
		return "", err
	}
	select {
	case gate <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	// Keep write ownership across the durable claim. No ordinary writer can
	// pass its final fence check, even if it started before the reservation.
	claimed, started := false, false
	defer func() {
		if !started {
			<-gate
		}
		if err != nil && claimed {
			c.retireContinuationACP(input)
		}
	}()
	c.mu.Lock()
	err = c.checkContinuationACP(input)
	if err == nil && (input.used || len(c.pending) != 0) {
		err = errContinuationSourceBusy
	}
	c.mu.Unlock()
	if err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if err = beforeSend(); err != nil {
		return "", err
	}
	claimed = true
	c.mu.Lock()
	// A successful durable claim consumes permission even if cancellation or
	// an event prevents the subsequent write. The caller must reconcile it.
	input.used = true
	err = errors.Join(c.checkContinuationACP(input), ctx.Err())
	if err == nil {
		input.permissionEnabled = ask != nil
		input.permissionIDs = make(map[int]bool)
		input.id, input.written = id, true
		// Holding mu orders reader observations after this one record. The
		// cancellation watcher closes stdin without taking mu, unblocking I/O.
		err = writeAgentRecord(ctx, c.in, append(record, '\n'))
	}
	c.mu.Unlock()
	<-gate
	started = true
	if err != nil {
		return "", err
	}
	var response acpResponse
waitResponse:
	for {
		select {
		case request := <-input.permissions:
			if err = c.answerContinuationPermission(ctx, input, request, ask); err != nil {
				return "", err
			}
		case response = <-input.response:
			break waitResponse
		case <-input.failed:
			return "", errContinuationSourceBusy
		case <-ctx.Done():
			return "", ctx.Err()
		case <-c.done:
			select {
			case response = <-input.response:
				break waitResponse
			default:
				return "", errors.New("ACP exited before native receipt could be checked")
			}
		}
	}
	c.mu.Lock()
	err = errors.Join(c.checkContinuationACP(input), ctx.Err())
	c.mu.Unlock()
	if err != nil {
		return "", err
	}
	return continuationACPStopReason(response)
}
