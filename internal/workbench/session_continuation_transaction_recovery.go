//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
)

var errContinuationTerminalEvidence = errors.New("continuation completion requires the target adapter's terminal proof")

func validateContinuationSwitchContext(h continuationHandoff) error {
	if h.HistoryHash == "" || h.PromptHash == "" || h.HistoryHash != continuationContentHash([]byte(h.History)) ||
		h.BudgetBytes > continuationHistoryBudget || continuationEncodedBytes(h.History) > h.BudgetBytes {
		return errors.New("switch requires a frozen context within budget")
	}
	if hash, err := continuationPromptHash(h); err != nil || hash != h.PromptHash {
		return errors.New("switch prompt does not match frozen context")
	}
	return nil
}

func readContinuationSwitch(root *os.Root, sessionID string) (continuationSwitch, error) {
	var c continuationSwitch
	if !validContinuationID(sessionID) {
		return c, errors.New("invalid switch session identity")
	}
	m, err := readContinuationManifest(root, sessionID)
	if err != nil {
		return c, err
	}
	c.Manifest = m
	if m.PendingHandoffID == "" {
		return c, errors.New("session has no pending switch")
	}
	h, err := readContinuationHandoff(root, sessionID, m.PendingHandoffID)
	if err != nil {
		return c, err
	}
	c.Handoff = h
	if err := validateContinuationSwitchContext(h); err != nil {
		return c, err
	}
	sourceFound, bound := false, false
	for _, segment := range m.Segments {
		sourceFound = sourceFound || segment.ID == h.SourceSegmentID
		if segment.ID != h.TargetSegmentID {
			continue
		}
		b := segment.Binding
		selection := continuationBackendSelection{Target: b.Target, Driver: b.Driver, Preset: b.Preset, Profile: b.Profile, Cwd: b.Cwd}
		if selection != h.Target || segment.HandoffID != h.ID {
			return c, errors.New("pending switch native binding mismatch")
		}
		bound = true
	}
	if !sourceFound {
		return c, errors.New("pending switch source is missing")
	}
	switch h.Phase {
	case continuationPrepared:
		if (!bound && m.ActiveSegmentID == h.SourceSegmentID) || (bound && m.ActiveSegmentID == h.TargetSegmentID) {
			return c, nil
		}
	case continuationFailed:
		if m.ActiveSegmentID == h.SourceSegmentID || (bound && m.ActiveSegmentID == h.TargetSegmentID) {
			return c, nil
		}
	default:
		if bound && m.ActiveSegmentID == h.TargetSegmentID {
			return c, nil
		}
	}
	return c, errors.New("pending switch phase does not match the active native binding")
}

// Finalize metadata after the handoff phase is durable. On write failure the
// pending pointer remains. A completed handoff must return through the target
// adapter's terminal projection; metadata recovery may only finalize failures.
// No native request or projection is rolled back, copied or resent here.
func finishContinuationSwitch(root *os.Root, c continuationSwitch) (continuationSwitch, error) {
	h, m := c.Handoff, c.Manifest
	switch h.Phase {
	case continuationFailed:
		m.ActiveSegmentID = h.SourceSegmentID
	case continuationCompleted:
		m.ActiveSegmentID = h.TargetSegmentID
	default:
		return c, nil
	}
	m.PendingHandoffID = ""
	updated, err := saveContinuationManifest(root, m)
	if err == nil {
		c.Manifest = updated
	}
	return c, err
}

// Recovery only repairs metadata. senderStopped must passively prove that
// the original sender for token and its process have stopped, without
// reentering store or lease. The runtime lock alone cannot prove process exit.
// Ordinary history reads must not call recovery.
func (s *store) recoverInterruptedContinuationSwitch(ctx context.Context, token continuationSwitchToken, senderStopped func(context.Context) error) (continuationSwitch, error) {
	s.continuationMu.Lock()
	defer s.continuationMu.Unlock()
	sessionID := token.SessionID
	if !validContinuationID(sessionID) {
		return continuationSwitch{}, errors.New("invalid switch session identity")
	}
	if err := ctx.Err(); err != nil {
		return continuationSwitch{}, err
	}
	if senderStopped == nil {
		return continuationSwitch{}, errContinuationSourceBusy
	}
	owner, err := s.lockContinuationResource(ctx, "runtime\x00"+sessionID)
	if err != nil {
		return continuationSwitch{}, err
	}
	defer owner.Close()
	lease, err := s.lockContinuationMetadata(ctx, sessionID)
	if err != nil {
		return continuationSwitch{}, err
	}
	defer lease.Close()
	root, err := s.continuationRoot(false)
	if err != nil {
		return continuationSwitch{}, err
	}
	defer root.Close()
	c, err := readContinuationSwitch(root, sessionID)
	if err != nil {
		return c, err
	}
	if c.token() != token {
		return c, errContinuationConflict
	}
	if err := ctx.Err(); err != nil {
		return c, err
	}
	if err := senderStopped(ctx); err != nil {
		return c, err
	}
	if err := ctx.Err(); err != nil {
		return c, err
	}
	h := c.Handoff
	switch h.Phase {
	case continuationPrepared:
		if c.Manifest.ActiveSegmentID != h.TargetSegmentID {
			return c, nil
		}
		h.Phase = continuationTargetReady
	case continuationSending:
		h.Phase = continuationDeliveryUnknown
	case continuationFailed:
		return finishContinuationSwitch(root, c)
	case continuationCompleted:
		return c, errContinuationTerminalEvidence
	default:
		return c, nil
	}
	updated, err := saveContinuationHandoff(root, h)
	if err == nil {
		c.Handoff = updated
	}
	return c, err
}
