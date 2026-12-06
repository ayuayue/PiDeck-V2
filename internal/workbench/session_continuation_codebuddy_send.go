//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"time"
)

// The ACP response only triggers native receipt verification. Keep pending and
// both writers until terminal projection or explicit recovery can finish it.
func (run *continuationCodeBuddyRuntime) send(ctx context.Context, token continuationSwitchToken,
	inspect func(context.Context) (continuationSourceState, error)) (c continuationSwitch, err error) {
	return run.sendWithPermission(ctx, token, inspect, nil)
}

func (run *continuationCodeBuddyRuntime) sendWithPermission(ctx context.Context, token continuationSwitchToken,
	inspect func(context.Context) (continuationSourceState, error), ask continuationACPPermissionHandler) (c continuationSwitch, err error) {
	if run == nil || run.store == nil || run.client == nil || run.lease == nil || run.input == nil || run.plan == nil || inspect == nil {
		return c, errors.New("CodeBuddy sending requires its native runtime, writer and source reservation")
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
	c, _, release, err := run.store.lockContinuationSwitch(ctx, token)
	if err != nil {
		return c, err
	}
	err = run.lease.validate(run.store, c)
	if err == nil {
		var target continuationNativeBinding
		for _, segment := range c.Manifest.Segments {
			if segment.ID == c.Handoff.TargetSegmentID {
				target = segment.Binding
			}
		}
		if c.Handoff.Phase != continuationTargetReady || target != run.binding ||
			run.input.binding != target || run.input.generation != c.Handoff.Generation {
			err = errContinuationPhase
		}
	}
	release()
	if err != nil {
		return c, err
	}
	check := func(ctx context.Context) (continuationSourceState, error) {
		if err := run.checkSendSource(ctx); err != nil {
			return continuationSourceState{}, err
		}
		state, err := inspect(ctx)
		if err != nil {
			return state, err
		}
		return state, run.checkSendSource(ctx)
	}
	claimed := false
	var stop string
	stop, err = run.client.promptContinuationACPWithPermission(ctx, run.input, c.Handoff, func() error {
		var claimErr error
		c, claimErr = run.store.claimContinuationSendLocked(ctx, token, run.lease, check)
		claimed = claimErr == nil
		return claimErr
	}, ask)
	if !claimed {
		return c, err
	}
	if err == nil {
		run.stopReason = stop
	}
	if err == nil {
		var entryID string
		if err = run.checkReceiptScope(); err == nil {
			entryID, err = continuationCodeBuddyNativeReceipt(ctx, run.binding, c.Handoff)
		}
		if err == nil {
			err = run.checkReceiptScope()
		}
		if err == nil {
			updated, saveErr := run.store.advanceContinuationSwitch(context.Background(), c.token(), continuationAccepted, entryID)
			err = saveErr
			if updated.Handoff.ID == c.Handoff.ID {
				c = updated
			}
		}
	}
	if err != nil {
		run.client.retireContinuationACP(run.input)
	}
	if c.Handoff.Phase == continuationSending {
		updated, saveErr := run.store.advanceContinuationSwitch(context.Background(), c.token(), continuationDeliveryUnknown, "")
		if updated.Handoff.ID == c.Handoff.ID {
			c = updated
		}
		err = errors.Join(err, saveErr)
	}
	return c, err
}

// Called within the durable claim: never reenter store from here.
func (run *continuationCodeBuddyRuntime) checkSendSource(ctx context.Context) error {
	if err := run.checkReceiptScope(); err != nil {
		return err
	}
	if err := checkContinuationCodeBuddyFile(ctx, run.target); err != nil {
		return err
	}
	return run.store.checkContinuationSource(ctx, run.source, sessionContinuation{SessionID: run.source.sessionID, Segments: run.source.segments})
}

func (run *continuationCodeBuddyRuntime) checkReceiptScope() error {
	if err := run.checkNotRetiring(); err != nil {
		return err
	}
	if err := run.plan.checkBinding(run.binding); err != nil {
		return err
	}
	run.client.mu.Lock()
	defer run.client.mu.Unlock()
	return run.client.checkContinuationACP(run.input)
}
