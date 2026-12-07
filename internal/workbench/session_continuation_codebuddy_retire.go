//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"slices"
	"time"
)

// Admission and drainage cover the entire sender/completion operation, including
// metadata writes after a pipe closes. Process exit alone cannot prove drainage.
func (run *continuationCodeBuddyRuntime) beginActivity() (func(), error) {
	run.activityMu.Lock()
	defer run.activityMu.Unlock()
	if run.retiring {
		return nil, errContinuationSourceBusy
	}
	run.active++
	return func() {
		run.activityMu.Lock()
		defer run.activityMu.Unlock()
		run.active--
		if run.retiring && run.active == 0 {
			close(run.drained)
		}
	}, nil
}

func (run *continuationCodeBuddyRuntime) checkNotRetiring() error {
	run.activityMu.Lock()
	defer run.activityMu.Unlock()
	if run.retiring {
		return errContinuationSourceBusy
	}
	return nil
}

// Cancel only this runtime's bound target or its failed, still-unbound startup.
// An admitted sender wins; don't wait on its writer or interrupt its transport.
func (run *continuationCodeBuddyRuntime) cancelUnsent(ctx context.Context, token continuationSwitchToken) (c continuationSwitch, err error) {
	if run == nil || run.store == nil || run.lease == nil {
		return c, errContinuationConflict
	}
	unbound := run.boundToken.SessionID == ""
	expected := run.boundToken
	if unbound {
		expected = run.startToken
	}
	if expected.SessionID == "" || token != expected {
		return c, errContinuationConflict
	}
	if err := ctx.Err(); err != nil {
		return c, err
	}
	if unbound {
		if run.plan == nil {
			return c, errContinuationConflict
		}
		if !run.plan.mu.TryLock() {
			return c, errContinuationSourceBusy
		}
		defer run.plan.mu.Unlock()
		if !run.plan.used {
			return c, errContinuationConflict
		}
	}
	if !run.lease.mu.TryLock() {
		return c, errContinuationSourceBusy
	}
	defer run.lease.mu.Unlock()
	st := run.store
	c, _, release, err := st.lockContinuationSwitch(ctx, token)
	if err != nil {
		return c, err
	}
	if unbound {
		var source []continuationNativeBinding
		for _, segment := range c.Manifest.Segments {
			if segment.ID == c.Handoff.TargetSegmentID {
				err = errContinuationConflict
			}
			if segment.ID == c.Handoff.SourceSegmentID {
				source = append(source, segment.Binding)
			}
		}
		if c.Handoff.Phase != continuationPrepared || c.Handoff.Target != run.plan.selection || len(source) != 1 {
			err = errContinuationConflict
		}
		if err == nil {
			err = run.lease.validateBindings(st, c.Manifest.SessionID, source)
		}
	} else {
		err = run.lease.validate(st, c)
	}
	release()
	if err != nil {
		return c, err
	}
	if !unbound && (c.Handoff.Phase != continuationPrepared && c.Handoff.Phase != continuationTargetReady || !slices.ContainsFunc(c.Manifest.Segments, func(segment continuationSegment) bool {
		return segment.ID == c.Handoff.TargetSegmentID && segment.HandoffID == c.Handoff.ID && segment.Binding == run.binding
	})) {
		return c, errContinuationConflict
	}
	if err := run.retireTarget(ctx, true); err != nil {
		return c, err
	}
	return st.cancelContinuationSwitch(ctx, token, run.senderStopped)
}

func (run *continuationCodeBuddyRuntime) retire(ctx context.Context) error {
	return run.retireTarget(ctx, false)
}

// Retire only this private runtime. Keep both writers and all pending evidence.
// Closing its immutable stdin before stop takes client.mu interrupts a write
// that holds that mutex. A timeout leaves admission permanently closed; it does
// not prove that either the sender or the process has finished. A caller holding
// the writer lease must require idle so no admitted sender waits on that lease.
func (run *continuationCodeBuddyRuntime) retireTarget(ctx context.Context, idleOnly bool) error {
	if run == nil || run.client == nil || run.client.in == nil || run.client.exited == nil {
		return errors.New("CodeBuddy retirement requires its native process handle")
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	run.activityMu.Lock()
	if idleOnly && run.active != 0 {
		run.activityMu.Unlock()
		return errContinuationSourceBusy
	}
	if !run.retiring {
		run.retiring = true
		if run.input != nil {
			// Revoke before scheduling pipe closure: a permission callback may
			// finish in that window and must not acquire new write authority.
			run.input.revoked.Store(true)
		}
		run.drained = make(chan struct{})
		if run.active == 0 {
			close(run.drained)
		}
		// Production stdin is assigned before the runtime is published and is
		// never replaced. Do not wait for the sender's lease or client mutex.
		go func() {
			_ = run.client.in.Close()
			run.client.stop()
		}()
	}
	drained := run.drained
	run.activityMu.Unlock()
	select {
	case <-run.client.exited:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-drained:
	case <-ctx.Done():
		return ctx.Err()
	}
	return run.senderStopped(ctx)
}

// A passive, repeatable callback for explicit offline reconciliation. It never
// acquires store/lease locks or starts/stops a process. This live handle proves
// only its own child was reaped; it cannot certify an orphan after app restart.
func (run *continuationCodeBuddyRuntime) senderStopped(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if run == nil || run.client == nil || run.client.exited == nil {
		return errContinuationSourceBusy
	}
	run.activityMu.Lock()
	defer run.activityMu.Unlock()
	if !run.retiring || run.active != 0 {
		return errContinuationSourceBusy
	}
	select {
	case <-run.client.exited:
		return nil
	default:
		return errContinuationSourceBusy
	}
}
