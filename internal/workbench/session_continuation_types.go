//go:build !js && !android && !ios

package workbench

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"example.com/pideck/internal/remotewire"
)

const sessionContinuationVersion = 1

var (
	errContinuationVersion  = errors.New("unsupported session continuation version")
	errContinuationConflict = errors.New("session continuation revision conflict")
)

// sessionContinuation owns identity and ordering, never the native transcript.
// Revision is a compare-and-swap token for writes through one host store.
type sessionContinuation struct {
	Version          int                   `json:"version"`
	Revision         uint64                `json:"revision"`
	SessionID        string                `json:"sessionId"`
	Workspace        string                `json:"workspace"`
	ActiveSegmentID  string                `json:"activeSegmentId"`
	Segments         []continuationSegment `json:"segments"`
	ContextBoundary  *continuationTurnRef  `json:"contextBoundary,omitempty"`
	PendingHandoffID string                `json:"pendingHandoffId,omitempty"`
}

type continuationNativeBinding struct {
	Target          string `json:"target"` // target.key(); empty means local
	Driver          string `json:"driver"`
	Preset          string `json:"preset,omitempty"`
	Profile         string `json:"profile"` // non-secret scope identity
	Cwd             string `json:"cwd"`     // normalized by the owning adapter
	NativeSessionID string `json:"nativeSessionId"`
	NativePath      string `json:"nativePath,omitempty"`
}

type continuationBackendSelection struct {
	Target  string `json:"target"`
	Driver  string `json:"driver"`
	Preset  string `json:"preset,omitempty"`
	Profile string `json:"profile"`
	Cwd     string `json:"cwd"`
}

type continuationSegment struct {
	ID        string                    `json:"id"`
	Binding   continuationNativeBinding `json:"binding"`
	Aliases   []string                  `json:"aliases,omitempty"`
	FirstTurn string                    `json:"firstTurn,omitempty"`
	LastTurn  string                    `json:"lastTurn,omitempty"`
	Title     string                    `json:"title,omitempty"`
	Model     string                    `json:"model,omitempty"`
	HandoffID string                    `json:"handoffId,omitempty"`
}

type continuationTurnRef struct {
	SegmentID    string `json:"segmentId"`
	TurnID       string `json:"turnId"`
	NativeTurnID string `json:"nativeTurnId,omitempty"`
}

type continuationHandoffPhase string

const (
	continuationPrepared        continuationHandoffPhase = "prepared"
	continuationTargetReady     continuationHandoffPhase = "target_ready"
	continuationSending         continuationHandoffPhase = "sending"
	continuationAccepted        continuationHandoffPhase = "accepted"
	continuationCompleted       continuationHandoffPhase = "completed"
	continuationFailed          continuationHandoffPhase = "failed"
	continuationDeliveryUnknown continuationHandoffPhase = "delivery_unknown"
)

// A handoff freezes the original request and selected context separately. Its
// phase describes delivery progress; it is not a second owner of running().
type continuationHandoff struct {
	Version         int                          `json:"version"`
	Revision        uint64                       `json:"revision"`
	SessionID       string                       `json:"sessionId"`
	ID              string                       `json:"id"`
	SourceSegmentID string                       `json:"sourceSegmentId"`
	TargetSegmentID string                       `json:"targetSegmentId"`
	Generation      uint64                       `json:"generation"`
	Target          continuationBackendSelection `json:"target"`
	Phase           continuationHandoffPhase     `json:"phase"`
	Request         continuationRequest          `json:"request"`
	History         string                       `json:"history"`
	HistoryHash     string                       `json:"historyHash,omitempty"`
	PromptHash      string                       `json:"promptHash,omitempty"`
	HistoryBytes    int                          `json:"historyBytes"`
	BudgetBytes     int                          `json:"budgetBytes"`
	Sources         []continuationTurnRef        `json:"sources,omitempty"`
	Omitted         []continuationTurnRef        `json:"omitted,omitempty"`
	NativeTurnID    string                       `json:"nativeTurnId,omitempty"`
}

type continuationRequest struct {
	TurnID string             `json:"turnId"`
	Text   string             `json:"text"`
	Images []remotewire.Image `json:"images,omitempty"`
}

// Unlike archiveName, this rejects unsafe names rather than mapping distinct
// IDs onto the same path. Native IDs remain opaque data, not path components.
func validContinuationID(id string) bool {
	if !utf8.ValidString(id) || !validPiSessionID(id) || !filepath.IsLocal(id) || filepath.Base(id) != id {
		return false
	}
	stem := strings.ToUpper(strings.SplitN(id, ".", 2)[0])
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return false
	}
	return true
}

func (m sessionContinuation) validate() error {
	if m.Version != sessionContinuationVersion {
		return fmt.Errorf("%w: %d", errContinuationVersion, m.Version)
	}
	if !validContinuationID(m.SessionID) || !validContinuationID(m.ActiveSegmentID) || strings.TrimSpace(m.Workspace) == "" {
		return errors.New("invalid continuation identity or workspace")
	}
	if m.PendingHandoffID != "" && !validContinuationID(m.PendingHandoffID) {
		return errors.New("invalid pending handoff identity")
	}
	ids := make(map[string]bool, len(m.Segments))
	bindings := make(map[continuationNativeBinding]bool, len(m.Segments))
	for _, segment := range m.Segments {
		if !validContinuationID(segment.ID) || ids[segment.ID] {
			return errors.New("invalid or duplicate continuation segment")
		}
		ids[segment.ID] = true
		binding := segment.Binding
		if strings.TrimSpace(binding.Driver) == "" || strings.TrimSpace(binding.Profile) == "" ||
			strings.TrimSpace(binding.Cwd) == "" || strings.TrimSpace(binding.NativeSessionID) == "" {
			return errors.New("incomplete native binding")
		}
		// The source path is metadata; it cannot distinguish two writers of
		// the same native identity in the same execution/profile scope.
		binding.NativePath = ""
		if bindings[binding] {
			return errors.New("duplicate native binding")
		}
		bindings[binding] = true
		if segment.HandoffID != "" && !validContinuationID(segment.HandoffID) {
			return errors.New("invalid segment handoff identity")
		}
	}
	if !ids[m.ActiveSegmentID] {
		return errors.New("active segment is missing")
	}
	if m.ContextBoundary != nil && (!ids[m.ContextBoundary.SegmentID] || m.ContextBoundary.TurnID == "") {
		return errors.New("invalid continuation context boundary")
	}
	return nil
}

func (h continuationHandoff) validate() error {
	if h.Version != sessionContinuationVersion {
		return fmt.Errorf("%w: %d", errContinuationVersion, h.Version)
	}
	if !validContinuationID(h.SessionID) || !validContinuationID(h.ID) ||
		!validContinuationID(h.SourceSegmentID) || !validContinuationID(h.TargetSegmentID) ||
		h.SourceSegmentID == h.TargetSegmentID || h.Generation == 0 || h.Request.TurnID == "" {
		return errors.New("invalid continuation handoff identity")
	}
	if strings.TrimSpace(h.Target.Driver) == "" || strings.TrimSpace(h.Target.Profile) == "" || strings.TrimSpace(h.Target.Cwd) == "" {
		return errors.New("incomplete handoff target scope")
	}
	switch h.Phase {
	case continuationPrepared, continuationTargetReady, continuationSending, continuationAccepted,
		continuationCompleted, continuationFailed, continuationDeliveryUnknown:
	default:
		return errors.New("invalid continuation handoff phase")
	}
	if !utf8.ValidString(h.History) || !utf8.ValidString(h.Request.Text) {
		return errors.New("invalid UTF-8 in continuation handoff")
	}
	if h.HistoryBytes != len(h.History) || h.BudgetBytes < 0 || h.HistoryBytes > h.BudgetBytes {
		return errors.New("invalid continuation history budget")
	}
	for _, ref := range append(append([]continuationTurnRef(nil), h.Sources...), h.Omitted...) {
		if !validContinuationID(ref.SegmentID) || ref.TurnID == "" {
			return errors.New("invalid continuation history source")
		}
	}
	return validateContinuationHandoffState(h)
}
