//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// Promote only a durably completed target. Ordinary prompts remain fenced for
// uncertain delivery, incomplete projection and retired native connections.
func (run *continuationPiRuntime) promote(c continuationSwitch) error {
	if run == nil || run.client == nil || run.lease == nil || run.input == nil ||
		c.Handoff.Phase != continuationCompleted || c.Manifest.PendingHandoffID != "" ||
		c.Manifest.ActiveSegmentID != c.Handoff.TargetSegmentID {
		return errContinuationSourceBusy
	}
	end, err := run.beginActivity()
	if err != nil {
		return err
	}
	defer end()
	run.lease.mu.Lock()
	defer run.lease.mu.Unlock()
	// Verify the durable completion rather than trusting the caller's copy.
	run.store.continuationMu.Lock()
	defer run.store.continuationMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	metadata, err := run.store.lockContinuationMetadata(ctx, c.Manifest.SessionID)
	if err != nil {
		return err
	}
	defer metadata.Close()
	root, err := run.store.continuationRoot(false)
	if err != nil {
		return err
	}
	defer root.Close()
	manifest, err := readContinuationManifest(root, c.Manifest.SessionID)
	if err != nil {
		return err
	}
	handoff, err := readContinuationHandoff(root, c.Manifest.SessionID, c.Handoff.ID)
	if err != nil {
		return err
	}
	stored := continuationSwitch{Manifest: manifest, Handoff: handoff}
	if stored.token() != c.token() || handoff.Phase != continuationCompleted ||
		manifest.PendingHandoffID != "" || manifest.ActiveSegmentID != handoff.TargetSegmentID {
		return errContinuationConflict
	}
	if err := run.lease.validate(run.store, stored); err != nil {
		return err
	}
	matched := false
	for _, segment := range manifest.Segments {
		matched = matched || segment.ID == handoff.TargetSegmentID && segment.Binding == run.binding
	}
	if !matched {
		return errContinuationConflict
	}
	client := run.client
	client.mu.Lock()
	defer client.mu.Unlock()
	p := client.continuationPrompt
	if p == nil || !p.verified || p.owner != run.input || len(client.pending) != 0 ||
		client.checkContinuationPiPrompt(p, false) != nil {
		return errContinuationSourceBusy
	}
	run.input.invalid = true
	client.continuationPrompt, client.continuationSource = nil, nil
	return nil
}

// Completion is a separate operation from receipt. The live sender retains its
// input fence and writer even after this succeeds; no background-idle claim is
// inferred from agent_end or a finished native transcript.
func (run *continuationPiRuntime) complete(ctx context.Context, token continuationSwitchToken) (continuationSwitch, error) {
	if run == nil || run.store == nil || run.client == nil || run.lease == nil || run.plan == nil || run.input == nil {
		return continuationSwitch{}, errors.New("pi completion requires its reserved native runtime")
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
	if err := run.plan.checkScope(); err != nil {
		return continuationSwitch{}, err
	}
	check := func() error {
		if err := run.checkNotRetiring(); err != nil {
			return err
		}
		run.client.mu.Lock()
		defer run.client.mu.Unlock()
		p := run.client.continuationPrompt
		if p == nil || !p.verified || p.owner != run.input || run.input.generation != token.Generation ||
			run.client.checkContinuationPiPrompt(p, false) != nil {
			return errContinuationSourceBusy
		}
		return nil
	}
	if err := check(); err != nil {
		return continuationSwitch{}, err
	}
	return run.store.finishContinuationPiProjection(ctx, token, run.lease, run.binding, check)
}

// Caller holds lease.mu. Every retry rereads the native branch and verifies the
// complete saved journal prefix, including blobs. Only storage is retried; this
// function cannot start a process, resume a session or send input.
func (st *store) finishContinuationPiProjection(ctx context.Context, token continuationSwitchToken,
	lease *continuationWriterLease, binding continuationNativeBinding, check func() error) (c continuationSwitch, err error) {
	c, root, release, err := st.lockContinuationSwitch(ctx, token)
	if err != nil {
		return c, err
	}
	defer release()
	if lease == nil || binding.Driver != "pi" || check == nil {
		return c, errors.New("pi projection requires its native writer and runtime observation")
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
	turns, before, err := continuationPiTerminalProjection(ctx, binding, c.Handoff)
	if err != nil {
		return c, err
	}
	count, err := continuationJournalPrefix(ctx, root, c.Manifest.SessionID, segment, turns)
	if err != nil {
		return c, err
	}
	verify := func() error {
		if err := check(); err != nil {
			return err
		}
		return checkContinuationPiFile(ctx, binding.NativePath, before)
	}
	if err := verify(); err != nil {
		return c, err
	}
	for _, t := range turns[count:] {
		if err := ctx.Err(); err != nil {
			return c, err
		}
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
	next := segment
	next.FirstTurn, next.LastTurn = turns[0].ID, turns[len(turns)-1].ID
	for _, t := range turns {
		if t.Model != "" {
			next.Model = t.Model
		}
	}
	if next.FirstTurn != segment.FirstTurn || next.LastTurn != segment.LastTurn || next.Model != segment.Model {
		m := c.Manifest
		m.Segments = append([]continuationSegment(nil), m.Segments...)
		m.Segments[i] = next
		updatedManifest, err := saveContinuationManifest(root, m)
		if err != nil {
			return c, err
		}
		c.Manifest = updatedManifest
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
	return finishContinuationSwitch(root, c)
}

func continuationPiTerminalProjection(ctx context.Context, binding continuationNativeBinding,
	h continuationHandoff) ([]turn, continuationNativeFile, error) {
	branch, before, err := readContinuationPiBranch(ctx, binding)
	if err != nil {
		return nil, before, err
	}
	id, err := continuationPiReceiptEntry(branch, h)
	if err != nil || id != h.NativeTurnID {
		return nil, before, errors.Join(errContinuationConflict, err)
	}
	lastStop := ""
	for _, entry := range branch {
		if entry.Type != "message" {
			continue
		}
		var m piMessage
		if err := json.Unmarshal(entry.Message, &m); err != nil {
			return nil, before, err
		}
		if m.Role == "assistant" {
			lastStop = m.StopReason
		}
	}
	switch lastStop {
	case "stop", "length", "error", "aborted":
	default:
		return nil, before, errors.New("pi projection has no verified terminal assistant message")
	}
	native, err := continuationPiDisplayHistory(ctx, branch)
	if err == nil {
		native, err = continuationPiHandoffTurns(h, native)
	}
	if err == nil {
		err = checkContinuationPiFile(ctx, binding.NativePath, before)
	}
	return native, before, err
}
