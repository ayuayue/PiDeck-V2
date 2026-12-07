//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"slices"
	"time"
)

// Count the entire operation, including metadata work after native input ends.
func (run *continuationPiRuntime) beginActivity() (func(), error) {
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

func (run *continuationPiRuntime) checkNotRetiring() error {
	run.activityMu.Lock()
	defer run.activityMu.Unlock()
	if run.retiring {
		return errContinuationSourceBusy
	}
	return nil
}

// Cancel only this runtime's bound target or its failed, still-unbound startup.
// An admitted sender wins; don't wait on its writer or interrupt its transport.
func (run *continuationPiRuntime) cancelUnsent(ctx context.Context, token continuationSwitchToken) (c continuationSwitch, err error) {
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

func (run *continuationPiRuntime) retire(ctx context.Context) error {
	return run.retireTarget(ctx, false)
}

// Keep both writers and pending evidence. Stdin and exited are pinned before
// publication. Close stdin before stop can wait on a writer holding client.mu.
// A timeout leaves admission closed and is never an exit receipt. If holding
// the writer lease, require an idle target so no admitted sender waits on us.
func (run *continuationPiRuntime) retireTarget(ctx context.Context, idleOnly bool) error {
	if run == nil || run.client == nil || run.client.in == nil || run.client.exited == nil {
		return errors.New("pi retirement requires its native process handle")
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
			run.input.revoked.Store(true)
		}
		run.drained = make(chan struct{})
		if run.active == 0 {
			close(run.drained)
		}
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

// Passive evidence for explicit offline reconciliation. This proves drainage
// and this child being reaped, not detached tasks or an orphan after restart.
// It never reenters store/lease and can be checked while those locks are held.
func (run *continuationPiRuntime) senderStopped(ctx context.Context) error {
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
