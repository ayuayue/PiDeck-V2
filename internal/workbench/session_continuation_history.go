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
	}
	return history, nil
}

func (a *app) loadContinuationHistory(s *session) {
	if s.continuation == nil || s.historyLoading || s.loaded.GetUntracked() {
		return
	}
	s.historyGeneration++
	generation, st, manifest := s.historyGeneration, a.st, *s.continuation
	s.historyLoading = true
	go func() {
		history, err := st.readContinuationHistory(a.lifetime, manifest)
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
