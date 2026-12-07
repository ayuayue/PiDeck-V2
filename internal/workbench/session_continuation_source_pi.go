//go:build !js && !android && !ios

package workbench

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"time"
)

// This reservation fences this pi connection's commands, not external clients
// or detached child processes. All mutable fields are guarded by client.mu.
type continuationPiSource struct {
	client      *piClient
	generation  uint64
	sessionID   string
	sessionFile string
	invalid     bool
	inspecting  bool
	probe       *continuationPiProbe
	// Retirement can revoke input without waiting for a blocked client write.
	revoked atomic.Bool
}

func (c *piClient) reserveContinuationPi(generation uint64, sessionID, sessionFile string) (*continuationPiSource, error) {
	if c == nil || generation == 0 || !validPiSessionID(sessionID) || !filepath.IsAbs(sessionFile) {
		return nil, errContinuationSourceBusy
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.continuationSource != nil || c.continuationPrompt != nil || len(c.pending) != 0 || c.resourceReload != nil || c.modelOptionsReply != nil {
		return nil, errContinuationSourceBusy
	}
	r := &continuationPiSource{client: c, generation: generation, sessionID: sessionID, sessionFile: sessionFile}
	c.continuationSource = r
	return r, nil
}

// Invalidating retains the input fence until the runtime explicitly releases
// its owner. Reader-side invalidation precedes any asynchronous UI callback.
func (c *piClient) invalidateContinuationSource() {
	c.mu.Lock()
	if c.continuationSource != nil {
		c.continuationSource.invalid = true
	}
	c.mu.Unlock()
}

func (r *continuationPiSource) release() {
	if r == nil || r.client == nil {
		return
	}
	c := r.client
	c.mu.Lock()
	defer c.mu.Unlock()
	r.invalid = true
	if p := c.continuationPrompt; p != nil && p.owner == r {
		p.reject()
	}
	if c.continuationSource == r {
		c.continuationSource = nil
	}
}

// get_state and the optional public extension preflight prove foreground/queue
// facts only. Neither covers all child tasks or pending notifications, so
// BackgroundKnown stays false and this inspection alone cannot allow send.
func (r *continuationPiSource) inspect(ctx context.Context) (continuationSourceState, error) {
	state := continuationSourceState{}
	if r == nil || r.client == nil {
		return state, errContinuationSourceBusy
	}
	if err := ctx.Err(); err != nil {
		return state, err
	}
	c := r.client
	c.mu.Lock()
	if c.closed || c.continuationSource != r || r.invalid || r.revoked.Load() || r.inspecting || len(c.pending) != 0 {
		c.mu.Unlock()
		return state, errContinuationSourceBusy
	}
	r.inspecting = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		r.inspecting = false
		c.mu.Unlock()
	}()

	var native struct {
		SessionID           string `json:"sessionId"`
		SessionFile         string `json:"sessionFile"`
		IsStreaming         *bool  `json:"isStreaming"`
		IsCompacting        *bool  `json:"isCompacting"`
		PendingMessageCount *int   `json:"pendingMessageCount"`
	}
	if err := c.callReserved(ctx, map[string]any{"type": "get_state"}, &native, 5*time.Second, r); err != nil {
		return state, err
	}
	c.mu.Lock()
	if c.closed || c.continuationSource != r || r.invalid || r.revoked.Load() || ctx.Err() != nil {
		c.mu.Unlock()
		return state, errContinuationSourceBusy
	}
	available := c.continuationAvailable
	c.mu.Unlock()
	if native.SessionID != r.sessionID || !samePath(native.SessionFile, r.sessionFile) ||
		native.IsStreaming == nil || native.IsCompacting == nil || native.PendingMessageCount == nil || *native.PendingMessageCount < 0 {
		return state, errContinuationSourceBusy
	}
	state.Generation, state.Loaded = r.generation, true
	state.Running = *native.IsStreaming || *native.IsCompacting
	state.PendingRequests = *native.PendingMessageCount != 0
	if available && !state.Running && !state.PendingRequests {
		inspection, err := r.inspectExtension(ctx)
		if err != nil {
			return continuationSourceState{}, err
		}
		state.Running = !*inspection.IsIdle
		state.PendingRequests = *inspection.HasPendingMessages
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.continuationSource != r || r.invalid || r.revoked.Load() || ctx.Err() != nil {
		return continuationSourceState{}, errContinuationSourceBusy
	}
	return state, nil
}
