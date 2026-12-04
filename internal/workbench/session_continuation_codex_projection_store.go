//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"reflect"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

// The sender still holds lease.mu and its native turn reservation has ended.
// Persist the finished display snapshot before clearing the handoff. A crash
// can leave an accepted transaction with an idempotent snapshot, never a reason
// to replay native input. Errors retain the last durable transaction token.
func (st *store) finishContinuationCodexProjection(ctx context.Context, token continuationSwitchToken,
	lease *continuationWriterLease, t turn) (c continuationSwitch, err error) {
	c, root, release, err := st.lockContinuationSwitch(ctx, token)
	if err != nil {
		return c, err
	}
	defer release()
	if lease == nil {
		return c, errors.New("Codex projection requires its native writer")
	}
	if err := lease.validate(st, c); err != nil {
		return c, err
	}
	h := c.Handoff
	if h.Phase != continuationAccepted || t.sourceEntryID != h.NativeTurnID || t.ID != h.Request.TurnID ||
		t.Prompt != h.Request.Text || !reflect.DeepEqual(t.Images, h.Request.Images) || t.System || t.sourcePrompt != "" ||
		(t.Status != chat.Completed && t.Status != chat.Failed && t.Status != chat.Cancelled) {
		return c, errors.New("Codex terminal projection does not match the accepted request")
	}
	index := -1
	for i, segment := range c.Manifest.Segments {
		if segment.ID == h.TargetSegmentID && segment.Binding.Driver == codexNativeID {
			index = i
		}
	}
	if index < 0 {
		return c, errContinuationConflict
	}
	segment := c.Manifest.Segments[index]
	if (segment.FirstTurn != "" && segment.FirstTurn != t.ID) || (segment.LastTurn != "" && segment.LastTurn != t.ID) {
		return c, errContinuationConflict
	}
	raw, record, err := continuationTurnRecord(h.SessionID, h.TargetSegmentID, t)
	if err != nil {
		return c, err
	}
	if _, err := st.appendContinuationRecord(root, h.SessionID, h.TargetSegmentID, raw, record); err != nil {
		return c, err
	}
	if segment.FirstTurn == "" || segment.LastTurn == "" {
		m := c.Manifest
		m.Segments = append([]continuationSegment(nil), m.Segments...)
		m.Segments[index].FirstTurn, m.Segments[index].LastTurn = t.ID, t.ID
		c.Manifest, err = saveContinuationManifest(root, m)
		if err != nil {
			return c, err
		}
	}
	h.Phase = continuationCompleted
	c.Handoff, err = saveContinuationHandoff(root, h)
	if err != nil {
		return c, err
	}
	return finishContinuationSwitch(root, c)
}
