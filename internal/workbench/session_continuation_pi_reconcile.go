//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"time"
)

// The runtime owner must first prove the previous sender and its process have
// exited, then acquire both bindings. A kernel lease alone cannot prove an
// orphaned child has stopped. This explicit recovery operation is never called
// from history preview. The plan only pins scopes; no command is started and no
// native input is sent. The caller retains the writer on success and failure.
// senderStopped must recheck actual exit and sender drainage without reentering
// store or lease. Both locks may be held when it runs, including after Sync.
func (st *store) reconcileContinuationPi(ctx context.Context, token continuationSwitchToken,
	lease *continuationWriterLease, plan *continuationPiPlan,
	senderStopped func(context.Context) error) (c continuationSwitch, err error) {
	if lease == nil || plan == nil || senderStopped == nil {
		return c, errors.New("pi recovery requires its writer, prepared native scope and sender retirement evidence")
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
	if binding.Driver != "pi" || segment.ID != c.Handoff.TargetSegmentID || segment.HandoffID != c.Handoff.ID {
		return c, errContinuationConflict
	}
	checkScope := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := plan.checkScope(); err != nil {
			return err
		}
		if err := plan.checkTranscriptPath(binding.NativePath); err != nil {
			return err
		}
		return senderStopped(ctx)
	}
	if c.Handoff.Phase == continuationSending {
		c, err = st.advanceContinuationSwitchWithCheck(ctx, c.token(), continuationDeliveryUnknown, "", checkScope)
		if err != nil {
			return c, err
		}
	} else if err := checkScope(); err != nil {
		return c, err
	}
	branch, before, err := readContinuationPiBranch(ctx, binding)
	if err != nil {
		return c, err
	}
	id, err := continuationPiReceiptEntry(branch, c.Handoff)
	if err != nil {
		return c, err
	}
	if c.Handoff.NativeTurnID != "" && c.Handoff.NativeTurnID != id {
		return c, errContinuationConflict
	}
	verify := func() error {
		if err := checkScope(); err != nil {
			return err
		}
		return checkContinuationPiFile(ctx, binding.NativePath, before)
	}
	if c.Handoff.Phase == continuationDeliveryUnknown {
		c, err = st.advanceContinuationSwitchWithCheck(ctx, c.token(), continuationAccepted, id, verify)
		if err != nil {
			return c, err
		}
	} else if err := verify(); err != nil {
		return c, err
	}
	// A receipt survives even if the interrupted transcript has no complete,
	// interpretable terminal reply. In that case return accepted plus an error,
	// retaining pending; neither running nor completed is inferred from silence.
	next, err := st.finishContinuationPiProjection(ctx, c.token(), lease, binding, verify)
	if next.Manifest.SessionID != "" {
		c = next
	}
	return c, err
}
