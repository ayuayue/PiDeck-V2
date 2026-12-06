//go:build !js && !android && !ios

package workbench

import "context"

// Only a fresh native preparation on this continuously held writer proves
// that no target has started. An unused command, a reopened manifest or a new
// writer cannot recreate the receipt. Launchers consume it under lease.mu
// before process creation. A launcher may retain it only when it proves that
// process creation was never attempted, not merely because no handle returned.
func (st *store) cancelUnstartedContinuationSwitch(ctx context.Context, token continuationSwitchToken,
	lease *continuationWriterLease) (c continuationSwitch, err error) {
	if lease == nil || token.SessionID == "" {
		return c, errContinuationConflict
	}
	if err := ctx.Err(); err != nil {
		return c, err
	}
	if !lease.mu.TryLock() {
		return c, errContinuationSourceBusy
	}
	defer lease.mu.Unlock()
	if lease.unstarted != token {
		return c, errContinuationConflict
	}
	c, _, release, err := st.lockContinuationSwitch(ctx, token)
	if err != nil {
		return c, err
	}
	var source []continuationNativeBinding
	if c.Handoff.Phase != continuationPrepared {
		err = errContinuationPhase
	}
	for _, segment := range c.Manifest.Segments {
		if segment.ID == c.Handoff.TargetSegmentID {
			err = errContinuationConflict
		}
		if segment.ID == c.Handoff.SourceSegmentID {
			source = append(source, segment.Binding)
		}
	}
	if len(source) != 1 {
		err = errContinuationConflict
	}
	if err == nil {
		err = lease.validateBindings(st, c.Manifest.SessionID, source)
	}
	release()
	if err != nil {
		return c, err
	}
	c, err = st.cancelContinuationSwitch(ctx, token, func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if lease.unstarted != token {
			return errContinuationConflict
		}
		return lease.validateBindings(st, token.SessionID, source)
	})
	if err == nil {
		lease.unstarted = continuationSwitchToken{}
	}
	return c, err
}
