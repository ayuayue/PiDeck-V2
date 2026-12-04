//go:build !js && !android && !ios

package workbench

import (
	"errors"
	"os"
)

var errContinuationPhase = errors.New("invalid continuation handoff transition")

// The storage boundary enforces monotonic progress even for callers other than
// the transaction owner. Unknown delivery can only advance after positive
// native evidence; neither cancellation nor retry can make it sendable again.
func validateContinuationHandoffUpdate(before, after continuationHandoff) error {
	if before.Revision == 0 {
		if after.Phase != continuationPrepared || after.NativeTurnID != "" {
			return errContinuationPhase
		}
		return nil
	}
	if before.NativeTurnID != "" && after.NativeTurnID != before.NativeTurnID {
		return errors.New("native handoff acknowledgement is immutable")
	}
	if before.Phase == after.Phase {
		return nil
	}
	allowed := false
	switch before.Phase {
	case continuationPrepared:
		allowed = after.Phase == continuationTargetReady || after.Phase == continuationFailed
	case continuationTargetReady:
		allowed = after.Phase == continuationSending || after.Phase == continuationFailed
	case continuationSending:
		allowed = after.Phase == continuationAccepted || after.Phase == continuationDeliveryUnknown
	case continuationDeliveryUnknown:
		allowed = after.Phase == continuationAccepted
	case continuationAccepted:
		allowed = after.Phase == continuationCompleted
	}
	if !allowed {
		return errContinuationPhase
	}
	return nil
}

func validateContinuationHandoffState(h continuationHandoff) error {
	switch h.Phase {
	case continuationAccepted, continuationCompleted:
		if h.NativeTurnID == "" {
			return errors.New("accepted handoff lacks native turn acknowledgement")
		}
	default:
		if h.NativeTurnID != "" {
			return errors.New("unsent or unacknowledged handoff has a native turn acknowledgement")
		}
	}
	return nil
}

// A caller cannot bypass unknown-delivery protection by clearing the manifest
// pointer or redirecting the active binding through the lower-level store API.
func validateContinuationPendingUpdate(root *os.Root, before, after sessionContinuation) error {
	if before.PendingHandoffID == "" {
		return nil
	}
	h, err := readContinuationHandoff(root, before.SessionID, before.PendingHandoffID)
	if err != nil {
		return err
	}
	if after.PendingHandoffID != before.PendingHandoffID {
		if after.PendingHandoffID != "" {
			return errors.New("cannot replace a pending handoff")
		}
		if (h.Phase == continuationFailed && after.ActiveSegmentID == h.SourceSegmentID) ||
			(h.Phase == continuationCompleted && after.ActiveSegmentID == h.TargetSegmentID) {
			return nil
		}
		return errors.New("cannot clear an unresolved handoff")
	}
	if after.ActiveSegmentID == h.TargetSegmentID {
		return nil
	}
	if after.ActiveSegmentID == h.SourceSegmentID && (h.Phase == continuationPrepared || h.Phase == continuationFailed) {
		return nil
	}
	return errors.New("cannot redirect a pending handoff native binding")
}
