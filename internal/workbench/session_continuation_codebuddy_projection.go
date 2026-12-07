//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// The live response and the native terminal fact must agree. Neither proof
// alone makes a partial transcript safe to publish as a finished display turn.
func (run *continuationCodeBuddyRuntime) complete(ctx context.Context, token continuationSwitchToken) (continuationSwitch, error) {
	if run == nil || run.store == nil || run.client == nil || run.lease == nil || run.plan == nil || run.input == nil {
		return continuationSwitch{}, errors.New("CodeBuddy completion requires its reserved native runtime")
	}
	end, err := run.beginActivity()
	if err != nil {
		return continuationSwitch{}, err
	}
	defer end()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	run.lease.mu.Lock()
	defer run.lease.mu.Unlock()
	check := func() error {
		if err := run.checkReceiptScope(); err != nil {
			return err
		}
		run.client.mu.Lock()
		defer run.client.mu.Unlock()
		if err := run.client.checkContinuationACP(run.input); err != nil {
			return err
		}
		if !run.input.used || !run.input.written || !run.input.replied || run.input.binding != run.binding ||
			run.input.generation != token.Generation || run.stopReason == "" {
			return errContinuationSourceBusy
		}
		return nil
	}
	if err := check(); err != nil {
		return continuationSwitch{}, err
	}
	return run.store.finishContinuationCodeBuddyProjection(ctx, token, run.lease, run.binding, run.stopReason, check)
}

// Caller holds lease.mu. Retries only verify and publish saved native data;
// they never resume a process, send input or repair conflicting saved evidence.
func (st *store) finishContinuationCodeBuddyProjection(ctx context.Context, token continuationSwitchToken,
	lease *continuationWriterLease, binding continuationNativeBinding, stop string, check func() error) (c continuationSwitch, err error) {
	c, root, release, err := st.lockContinuationSwitch(ctx, token)
	if err != nil {
		return c, err
	}
	defer release()
	if lease == nil || check == nil {
		return c, errors.New("CodeBuddy projection requires its native writer and runtime observation")
	}
	if err := lease.validate(st, c); err != nil {
		return c, err
	}
	if c.Handoff.Phase != continuationAccepted && c.Handoff.Phase != continuationCompleted {
		return c, errContinuationPhase
	}
	i := len(c.Manifest.Segments) - 1
	segment := c.Manifest.Segments[i]
	if segment.ID != c.Handoff.TargetSegmentID || segment.Binding != binding || segment.HandoffID != c.Handoff.ID {
		return c, errContinuationConflict
	}
	t, before, assets, err := continuationCodeBuddyTerminalProjection(ctx, binding, c.Handoff, stop)
	if err != nil {
		return c, err
	}
	count, err := continuationJournalPrefix(ctx, root, c.Manifest.SessionID, segment, []turn{t})
	if err != nil {
		return c, err
	}
	verify := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := check(); err != nil {
			return err
		}
		if err := checkContinuationCodeBuddyFile(ctx, before); err != nil {
			return err
		}
		return checkContinuationCodeBuddyAssets(ctx, assets)
	}
	if err := verify(); err != nil {
		return c, err
	}
	if count == 0 {
		raw, record, err := continuationTurnRecord(c.Manifest.SessionID, segment.ID, t)
		if err != nil {
			return c, err
		}
		if _, err := st.appendContinuationRecord(root, c.Manifest.SessionID, segment.ID, raw, record); err != nil {
			return c, err
		}
	}
	if err := verify(); err != nil {
		return c, err
	}
	if segment.FirstTurn != t.ID || segment.LastTurn != t.ID || segment.Model != t.Model {
		m := c.Manifest
		m.Segments = append([]continuationSegment(nil), m.Segments...)
		m.Segments[i].FirstTurn, m.Segments[i].LastTurn, m.Segments[i].Model = t.ID, t.ID, t.Model
		updatedManifest, err := saveContinuationManifest(root, m)
		if err != nil {
			return c, err
		}
		c.Manifest = updatedManifest
	}
	if err := verify(); err != nil {
		return c, err
	}
	if c.Handoff.Phase != continuationCompleted {
		h := c.Handoff
		h.Phase = continuationCompleted
		updatedHandoff, err := saveContinuationHandoff(root, h)
		if err != nil {
			return c, err
		}
		c.Handoff = updatedHandoff
	}
	if err := verify(); err != nil {
		return c, err
	}
	return finishContinuationSwitch(root, c)
}

// Keep terminal errors in their original shape, including native error codes.
func continuationCodeBuddyTerminalError(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	return string(raw)
}
