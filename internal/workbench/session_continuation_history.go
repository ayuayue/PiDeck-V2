//go:build !js && !android && !ios

package workbench

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"

	"github.com/nsgo-dev/nsgo/ui"
)

// Only the segment's own projection supplies these rows. A missing or damaged
// projection must not silently load an unrelated native file or start a CLI.
func (s *store) readContinuationHistory(ctx context.Context, m sessionContinuation) ([]turn, error) {
	var history []turn
	for _, segment := range m.Segments {
		cursor := continuationProjectionCursor{}
		seen := map[string]bool{}
		first := ""
		for {
			if err := ctx.Err(); err != nil {
				return history, err
			}
			page, err := s.readContinuationTurns(m.SessionID, segment.ID, cursor, continuationPageTurns)
			for _, t := range page.Turns {
				if seen[t.ID] {
					return history, errors.New("duplicate turn identity across continuation pages")
				}
				seen[t.ID] = true
				if first == "" {
					first = t.ID
				}
				source := continuationTurnRef{SegmentID: segment.ID, TurnID: t.ID, NativeTurnID: t.sourceEntryID}
				// Provider replay IDs are often only unique inside one thread.
				// Keep the original ID in the source and use a stable view key.
				t.ID = fmt.Sprintf("ct-%x", sha256.Sum256([]byte(m.SessionID+"\x00"+segment.ID+"\x00"+t.ID)))
				t.continuationSource = &source
				history = append(history, t)
			}
			if errors.Is(err, os.ErrNotExist) && page.Next.SessionID == "" && cursor.Sequence == 0 && segment.FirstTurn == "" && segment.LastTurn == "" {
				break
			}
			if err != nil {
				return history, fmt.Errorf("read continuation segment %s: %w", segment.ID, err)
			}
			if !page.More {
				break
			}
			cursor = page.Next
		}
		// An interrupted save can leave valid journal rows beyond LastTurn.
		if (segment.FirstTurn != "" && first != segment.FirstTurn) || (segment.LastTurn != "" && !seen[segment.LastTurn]) {
			return history, fmt.Errorf("read continuation segment %s: %w: committed turn references do not match projection", segment.ID, errContinuationConflict)
		}
	}
	return history, nil
}

// History loading validates persisted switch metadata without recovering it.
// Read the display journal even when pending is corrupt so its good prefix
// remains available. Only the metadata lock is taken; no native/runtime writer
// is claimed, and no phase, binding or pending pointer is changed.
func (s *store) readContinuationHistoryForLoad(ctx context.Context, m sessionContinuation) ([]turn, error) {
	history, historyErr := s.readContinuationHistory(ctx, m)
	_, switchErr := s.readContinuationDisplaySegment(ctx, m)
	return history, errors.Join(historyErr, switchErr)
}

// The result is for display only: publishing a native binding is not evidence
// of delivery and must not decide who can send or recover the switch.
func (s *store) readContinuationDisplaySegment(ctx context.Context, m sessionContinuation) (string, error) {
	s.continuationMu.Lock()
	defer s.continuationMu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	lease, err := s.lockContinuationMetadata(ctx, m.SessionID)
	if err != nil {
		return "", err
	}
	defer lease.Close()
	root, err := s.continuationRoot(false)
	if err != nil {
		return "", err
	}
	defer root.Close()
	current, err := readContinuationManifest(root, m.SessionID)
	if err != nil {
		return "", err
	}
	if current.Revision != m.Revision {
		return "", errContinuationConflict
	}
	if current.PendingHandoffID == "" {
		return current.ActiveSegmentID, nil
	}
	c, err := readContinuationSwitch(root, m.SessionID)
	if err != nil {
		return "", fmt.Errorf("read pending continuation switch: %w", err)
	}
	if c.Handoff.Phase == continuationAccepted || c.Handoff.Phase == continuationCompleted {
		return c.Handoff.TargetSegmentID, nil
	}
	return c.Handoff.SourceSegmentID, nil
}

func (a *app) loadContinuationHistory(s *session) {
	if s.continuation == nil || s.historyLoading || s.loaded.GetUntracked() {
		return
	}
	s.historyGeneration++
	generation, st, manifest := s.historyGeneration, a.st, *s.continuation
	s.historyLoading = true
	go func() {
		history, err := st.readContinuationHistoryForLoad(a.lifetime, manifest)
		a.cx.Post(func() {
			if a.st != st || a.byID[s.ID] != s || s.deleting || s.historyGeneration != generation ||
				s.continuation == nil || s.continuation.Revision != manifest.Revision {
				return
			}
			s.historyLoading = false
			s.turns.Set(history)
			s.loaded.Set(true)
			if err != nil {
				s.continuationError = err
				s.notice.Set(err.Error())
				a.toast(ui.ToastError, "重新读取会话失败", err.Error())
			}
		})
	}()
}
