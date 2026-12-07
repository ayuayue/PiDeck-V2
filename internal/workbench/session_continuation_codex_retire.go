//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"slices"
	"time"
)

// A send owns terminal projection and metadata work too. Do not certify its
// drainage merely because the protocol connection or the child has exited.
func (run *continuationCodexRuntime) beginActivity() (func(), error) {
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

func (run *continuationCodexRuntime) checkNotRetiring() error {
	run.activityMu.Lock()
	defer run.activityMu.Unlock()
	if run.retiring {
		return errContinuationSourceBusy
	}
	return nil
}

// Cancel only this runtime's bound target or its failed, still-unbound startup.
// An admitted sender wins; don't wait on its writer or interrupt its transport.
func (run *continuationCodexRuntime) cancelUnsent(ctx context.Context, token continuationSwitchToken) (c continuationSwitch, err error) {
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

func (run *continuationCodexRuntime) retire(ctx context.Context) error {
	return run.retireTarget(ctx, false)
}

// Stdin and exited are immutable after publication. Close stdin before stop
// can wait for client.mu. Timeout preserves the permanent input fence, both
// writers and pending evidence; it is not a receipt of process or sender exit.
// A caller holding the writer lease must require idle so no admitted sender
// waits on that lease while retirement waits for the sender to drain.
func (run *continuationCodexRuntime) retireTarget(ctx context.Context, idleOnly bool) error {
	if run == nil || run.client == nil || run.client.in == nil || run.client.exited == nil {
		return errors.New("Codex retirement requires its native process handle")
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
		// Includes ordinary calls and late approval replies. Never wait on a
		// sender's lease or client mutex to revoke native write authority.
		run.client.continuationCodexRetired.Store(true)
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

// Passive evidence for explicit reconciliation, safe under plan/lease/store
// locks. It proves this child was reaped and runtime sends drained, not that all
// detached work stopped or that an orphan after application restart is gone.
func (run *continuationCodexRuntime) senderStopped(ctx context.Context) error {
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
