//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"time"
)

// accepted establishes receipt by native user entry ID, not completion of the
// model's work or durable display projection. The pending handoff stays fenced.
func (run *continuationPiRuntime) send(ctx context.Context, token continuationSwitchToken,
	inspect func(context.Context) (continuationSourceState, error)) (c continuationSwitch, err error) {
	if run == nil || run.store == nil || run.client == nil || run.lease == nil || run.input == nil || run.plan == nil || inspect == nil {
		return c, errors.New("pi continuation requires its native runtime, writer and source reservation")
	}
	end, err := run.beginActivity()
	if err != nil {
		return c, err
	}
	defer end()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	run.lease.mu.Lock()
	defer run.lease.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return c, err
	}
	st := run.store
	c, _, release, err := st.lockContinuationSwitch(ctx, token)
	if err != nil {
		return c, err
	}
	err = run.lease.validate(st, c)
	if err == nil {
		target := continuationNativeBinding{}
		for _, segment := range c.Manifest.Segments {
			if segment.ID == c.Handoff.TargetSegmentID {
				target = segment.Binding
			}
		}
		if c.Handoff.Phase != continuationTargetReady || target != run.binding ||
			run.input.sessionID != target.NativeSessionID || run.input.sessionFile != target.NativePath ||
			run.input.generation != c.Handoff.Generation {
			err = errContinuationPhase
		}
	}
	release()
	if err != nil {
		return c, err
	}
	// Recheck the still-empty target through its reserved connection before
	// registering the sole prompt. Existing events already invalidate this owner.
	var state continuationPiStartupState
	if err = run.client.callReserved(ctx, map[string]any{"type": "get_state"}, &state, 5*time.Second, run.input); err != nil {
		return c, err
	}
	if err = state.check(run.plan); err != nil {
		return c, err
	}
	if err = state.checkRequest(c.Handoff.Request); err != nil {
		return c, err
	}
	if state.SessionFile != run.binding.NativePath {
		return c, errContinuationConflict
	}
	check := func(ctx context.Context) (continuationSourceState, error) {
		if err := run.checkSendSource(ctx); err != nil {
			return continuationSourceState{}, err
		}
		source, err := inspect(ctx)
		if err != nil {
			return source, err
		}
		return source, run.checkSendSource(ctx)
	}
	claimed := false
	command := map[string]any{"type": "prompt", "message": c.Handoff.History + c.Handoff.Request.Text}
	if images := encodeImages(c.Handoff.Request.Images); len(images) != 0 {
		command["images"] = images
	}
	err = run.client.promptContinuationPi(ctx, run.input, command, func() error {
		var claimErr error
		c, claimErr = st.claimContinuationSendLocked(ctx, token, run.lease, check)
		claimed = claimErr == nil
		return claimErr
	})
	if !claimed {
		return c, err
	}
	if err == nil {
		err = run.checkReceiptScope()
	}
	if err == nil {
		var entryID string
		entryID, err = continuationPiNativeReceipt(ctx, run.binding, c.Handoff)
		if err == nil {
			var updated continuationSwitch
			updated, err = st.advanceContinuationSwitchWithCheck(context.Background(), c.token(), continuationAccepted, entryID, run.checkReceiptScope)
			if updated.Handoff.ID == c.Handoff.ID {
				c = updated
			}
		}
	}
	if err != nil {
		run.client.retireContinuationPi()
	}
	if c.Handoff.Phase == continuationSending {
		updated, saveErr := st.advanceContinuationSwitch(context.Background(), c.token(), continuationDeliveryUnknown, "")
		if updated.Handoff.ID == c.Handoff.ID {
			c = updated
		}
		err = errors.Join(err, saveErr)
	}
	return c, err
}

// Receipt publication also calls this under the metadata lock. It must not
// reenter store or lease; the transcript may already contain the sent request.
func (run *continuationPiRuntime) checkReceiptScope() error {
	if err := run.checkNotRetiring(); err != nil {
		return err
	}
	if err := run.plan.checkScope(); err != nil {
		return err
	}
	return run.plan.checkTranscriptPath(run.binding.NativePath)
}

// Called under the sending claim's metadata lock, so it must not reenter store.
func (run *continuationPiRuntime) checkSendSource(ctx context.Context) error {
	if err := run.checkNotRetiring(); err != nil {
		return err
	}
	if err := run.plan.checkScope(); err != nil {
		return err
	}
	if err := run.plan.checkNewPath(run.binding.NativePath); err != nil {
		return err
	}
	m := sessionContinuation{SessionID: run.source.sessionID, Segments: run.source.segments}
	return run.store.checkContinuationSource(ctx, run.source, m)
}
