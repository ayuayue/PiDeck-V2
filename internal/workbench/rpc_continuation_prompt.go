//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// A target prompt keeps its input fence for the rest of this connection. A
// successful RPC has no native entry ID; the caller must verify the transcript.
// All mutable fields are guarded by client.mu, including reader observations.
type continuationPiPrompt struct {
	owner    *continuationPiSource
	id       string
	written  bool
	replied  bool
	invalid  bool
	verified bool
	ended    chan struct{}
	failed   chan struct{}
}

func (p *continuationPiPrompt) reject() {
	if !p.invalid {
		p.invalid = true
		close(p.failed)
	}
}

// Called before dispatch invalidates the source observation or invokes hooks.
// Post-write events are expected, but malformed or uncorrelated responses are
// not. agent_end only triggers a native read; it is never an acknowledgement.
func (c *piClient) observeContinuationPiPrompt(line []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.continuationPrompt
	if p == nil {
		return
	}
	var record struct {
		Type    string `json:"type"`
		ID      string `json:"id"`
		Command string `json:"command"`
	}
	if !p.written || json.Unmarshal(line, &record) != nil || record.Type == "" {
		p.reject()
		return
	}
	if record.Type == "response" {
		if record.ID != p.id || record.Command != "prompt" || p.replied {
			p.reject()
		}
		p.replied = true
	} else if record.Type == "agent_end" {
		select {
		case p.ended <- struct{}{}:
		default:
		}
	}
}

func (c *piClient) checkContinuationPiPrompt(p *continuationPiPrompt, beforeWrite bool) error {
	if c.closed || c.continuationPrompt != p || c.continuationSource != p.owner || p.invalid ||
		beforeWrite && (p.written || p.owner.invalid) {
		return errContinuationSourceBusy
	}
	return nil
}

// Register and serialize before claiming durable sending. Only this private
// record may cross the fence, and even a partial write consumes that permission.
func (c *piClient) promptContinuationPi(ctx context.Context, owner *continuationPiSource, command map[string]any, beforeSend func() error) error {
	if owner == nil || beforeSend == nil || command["type"] != "prompt" {
		return errContinuationSourceBusy
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	if c.closed || c.continuationPrompt != nil || c.continuationSource != owner || owner.client != c ||
		owner.invalid || owner.inspecting || len(c.pending) != 0 || c.resourceReload != nil || c.modelOptionsReply != nil {
		c.mu.Unlock()
		return errContinuationSourceBusy
	}
	c.seq++
	id := fmt.Sprintf("req-%d", c.seq)
	command["id"] = id
	record, err := json.Marshal(command)
	if err != nil {
		c.mu.Unlock()
		return err
	}
	p := &continuationPiPrompt{owner: owner, id: id, ended: make(chan struct{}, 1), failed: make(chan struct{})}
	ch := make(chan response, 1)
	c.continuationPrompt, c.pending[id] = p, ch
	c.mu.Unlock()
	defer c.forget(id)
	defer func() {
		c.mu.Lock()
		// An unsuccessful claim did not consume the native write. The source
		// reservation still fences input, including any intervening invalidation.
		if !p.written && c.continuationPrompt == p {
			c.continuationPrompt = nil
		}
		c.mu.Unlock()
	}()

	if err := beforeSend(); err != nil {
		return err
	}
	c.mu.Lock()
	err = ctx.Err()
	if err == nil {
		err = c.checkContinuationPiPrompt(p, true)
	}
	if err == nil {
		p.written = true
		err = writeContinuationPiPrompt(ctx, c.in, append(record, '\n'))
	}
	c.mu.Unlock()
	if err != nil {
		return err
	}

	acknowledged, ended := false, false
	for !acknowledged || !ended {
		select {
		case r, ok := <-ch:
			if !ok {
				return errors.New("pi exited before native receipt could be checked")
			}
			var data struct {
				Disposition string `json:"disposition"`
			}
			if r.Command != "prompt" || !r.Success || json.Unmarshal(r.Data, &data) != nil || data.Disposition != "started" {
				return errors.New("pi prompt has no verified started disposition")
			}
			acknowledged = true
			ch = nil
		case <-p.ended:
			ended = true
		case <-p.failed:
			return errContinuationSourceBusy
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	c.mu.Lock()
	err = errors.Join(c.checkContinuationPiPrompt(p, false), ctx.Err())
	p.verified = err == nil
	c.mu.Unlock()
	return err
}

// Cancellation must unblock a full stdin pipe even while the client mutex
// protects the actual write. Closing this captured pipe does not need that lock.
func writeContinuationPiPrompt(ctx context.Context, input io.WriteCloser, record []byte) error {
	done, exited := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(exited)
		select {
		case <-ctx.Done():
			_ = input.Close()
		case <-done:
		}
	}()
	n, err := input.Write(record)
	close(done)
	<-exited
	if err == nil && n != len(record) {
		err = io.ErrShortWrite
	}
	return errors.Join(err, ctx.Err())
}

// Retire transport permission, not writer ownership or process lifetime. The
// runtime handle must still be stopped and its process exit observed by caller.
func (c *piClient) retireContinuationPi() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	if c.in != nil {
		_ = c.in.Close()
	}
}
