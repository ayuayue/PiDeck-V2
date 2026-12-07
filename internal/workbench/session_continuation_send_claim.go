//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
)

var errContinuationSourceBusy = errors.New("source native work is not settled")

// Supplied by the owning runtime adapter under its event/command reservation,
// not inferred from a finished foreground turn or a stored phase. Unknown
// background state must fail closed. Generation fences a stale inspection.
type continuationSourceState struct {
	Generation            uint64
	Loaded                bool
	Running               bool
	PendingRequests       bool
	Stopping              bool
	Deleting              bool
	Worker                bool
	BackgroundKnown       bool
	BackgroundTasks       int
	PendingNotices        int
	AutomaticContinuation bool
	retained              *continuationRetainedSource
}

func (state continuationSourceState) check(generation uint64) error {
	if err := state.checkGraph(generation); err != nil {
		return err
	}
	if state.retained != nil {
		return state.retained.check(generation)
	}
	if !state.BackgroundKnown || state.BackgroundTasks != 0 || state.PendingNotices != 0 {
		return errContinuationSourceBusy
	}
	return nil
}

func (state continuationSourceState) checkGraph(generation uint64) error {
	if state.Generation != generation || !state.Loaded || state.Running || state.PendingRequests ||
		state.Stopping || state.Deleting || state.Worker || state.AutomaticContinuation {
		return errContinuationSourceBusy
	}
	return nil
}

// This is the only transaction entry into sending. Inspect must be a current,
// non-reentrant adapter inspection (including pending child notifications), not
// a UI snapshot captured when the backend menu opened. The runtime must retain
// the lease and its command reservation until the native write/stop is settled;
// this durable marker alone is never permission to replay a transport write.
func (s *store) claimContinuationSend(ctx context.Context, token continuationSwitchToken, lease *continuationWriterLease,
	inspect func(context.Context) (continuationSourceState, error)) (continuationSwitch, error) {
	if lease == nil || inspect == nil {
		return continuationSwitch{}, errors.New("sending requires a native writer and source inspection")
	}
	lease.mu.Lock()
	defer lease.mu.Unlock()
	return s.claimContinuationSendLocked(ctx, token, lease, inspect)
}

// The caller holds lease.mu through its transport reservation.
func (s *store) claimContinuationSendLocked(ctx context.Context, token continuationSwitchToken, lease *continuationWriterLease,
	inspect func(context.Context) (continuationSourceState, error)) (continuationSwitch, error) {
	c, root, release, err := s.lockContinuationSwitch(ctx, token)
	if err != nil {
		return c, err
	}
	defer release()
	if c.Handoff.Phase != continuationTargetReady {
		return c, errContinuationPhase
	}
	if err := lease.validate(s, c); err != nil {
		return c, err
	}
	state, err := inspect(ctx)
	if err != nil {
		return c, err
	}
	if err := state.check(token.Generation); err != nil {
		return c, err
	}
	if err := ctx.Err(); err != nil {
		return c, err
	}
	h := c.Handoff
	h.Phase = continuationSending
	updated, err := saveContinuationHandoff(root, h)
	if err == nil {
		c.Handoff = updated
	}
	return c, err
}
