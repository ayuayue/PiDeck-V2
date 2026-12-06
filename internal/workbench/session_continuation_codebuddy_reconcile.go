//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"time"
)

// Explicit offline reconciliation, never a history preview callback. The
// runtime owner must prove that the old sender and its process have exited;
// neither a free kernel lock nor an absent response proves retirement.
// senderStopped must check that evidence without reentering store or lease.
// Keep both native writers throughout success and failure. No command from the
// prepared plan is started, resumed, or sent input, even if delivery is unknown.
func (st *store) reconcileContinuationCodeBuddy(ctx context.Context, token continuationSwitchToken,
	lease *continuationWriterLease, plan *continuationCodeBuddyPlan,
	senderStopped func(context.Context) error) (c continuationSwitch, err error) {
	if lease == nil || plan == nil || senderStopped == nil {
		return c, errors.New("CodeBuddy recovery requires its writer, prepared scope and sender retirement evidence")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	plan.mu.Lock()
	defer plan.mu.Unlock()
	lease.mu.Lock()
	defer lease.mu.Unlock()
	c, _, release, err := st.lockContinuationSwitch(ctx, token)
	if err != nil {
		return c, err
	}
	err = lease.validate(st, c)
	release()
	if err != nil {
		return c, err
	}
	if c.Handoff.Target != plan.selection {
		return c, errContinuationConflict
	}
	switch c.Handoff.Phase {
	case continuationSending, continuationDeliveryUnknown, continuationAccepted, continuationCompleted:
	default:
		return c, errContinuationPhase
	}
	segment := c.Manifest.Segments[len(c.Manifest.Segments)-1]
	binding := segment.Binding
	if segment.ID != c.Handoff.TargetSegmentID || segment.HandoffID != c.Handoff.ID {
		return c, errContinuationConflict
	}
	check := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := plan.checkBinding(binding); err != nil {
			return err
		}
		return senderStopped(ctx)
	}
	if c.Handoff.Phase == continuationSending {
		c, err = st.advanceContinuationSwitchWithCheck(ctx, c.token(), continuationDeliveryUnknown, "", check)
		if err != nil {
			return c, err
		}
	} else if err := check(); err != nil {
		return c, err
	}
	id, before, err := readContinuationCodeBuddyReceipt(ctx, binding, c.Handoff)
	if err != nil {
		return c, err
	}
	if c.Handoff.NativeTurnID != "" && c.Handoff.NativeTurnID != id {
		return c, errContinuationConflict
	}
	verify := func() error {
		if err := check(); err != nil {
			return err
		}
		return checkContinuationCodeBuddyFile(ctx, before)
	}
	if c.Handoff.Phase == continuationDeliveryUnknown {
		c, err = st.advanceContinuationSwitchWithCheck(ctx, c.token(), continuationAccepted, id, verify)
		if err != nil {
			return c, err
		}
	} else if err := verify(); err != nil {
		return c, err
	}
	// A verified user receipt survives a missing or uninterpretable native end.
	// Only the complete, attributed terminal chain may publish a finished turn.
	next, err := st.finishContinuationCodeBuddyProjection(ctx, c.token(), lease, binding, "", verify)
	if next.Manifest.SessionID != "" {
		c = next
	}
	return c, err
}
