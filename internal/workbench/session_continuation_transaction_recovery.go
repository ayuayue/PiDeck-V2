//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
)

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
// pending pointer remains, so recovery repeats only metadata cleanup. No native
// request or projection is rolled back, copied or resent here.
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
	var err error
	c.Manifest, err = saveContinuationManifest(root, m)
	return c, err
}

// Call only after the runtime owner has proved no sender from this host is
// still active. Merely opening history or refreshing UI must not call recovery.
// A persisted sending marker is ambiguous even if no acknowledgement exists.
func (s *store) recoverInterruptedContinuationSwitch(ctx context.Context, sessionID string) (continuationSwitch, error) {
	s.continuationMu.Lock()
	defer s.continuationMu.Unlock()
	if !validContinuationID(sessionID) {
		return continuationSwitch{}, errors.New("invalid switch session identity")
	}
	if err := ctx.Err(); err != nil {
		return continuationSwitch{}, err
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
	h := c.Handoff
	switch h.Phase {
	case continuationPrepared:
		if c.Manifest.ActiveSegmentID != h.TargetSegmentID {
			return c, nil
		}
		h.Phase = continuationTargetReady
	case continuationSending:
		h.Phase = continuationDeliveryUnknown
	default:
		return finishContinuationSwitch(root, c)
	}
	c.Handoff, err = saveContinuationHandoff(root, h)
	return c, err
}
