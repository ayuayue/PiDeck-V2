//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSessionContinuationPiPrepareKeepsSynchronizedHistoryOnLaterFailure(t *testing.T) {
	f := newContinuationPiPrepareFixture(t, nil)
	appendContinuationNativeRows(t, f.binding.NativePath,
		continuationPiTestEntry("u2", "a1", continuationPiTestMessage("user", "saved new task")),
		continuationPiTestEntry("a2", "u2", continuationPiTestMessage("assistant", "saved new answer")))
	calls := 0
	inspect := func(ctx context.Context) (continuationSourceState, error) {
		calls++
		state, err := settledContinuationSource(7)(ctx)
		if calls == 2 {
			state.PendingNotices = 1
		}
		return state, err
	}
	if _, _, err := f.prepare(inspect); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatal(err)
	}
	m, err := f.st.readSessionContinuation(f.m.SessionID)
	if err != nil || m.Revision != f.m.Revision+1 || m.PendingHandoffID != "" {
		t.Fatalf("failed preparation damaged synchronization: %v", err)
	}
	history, err := (&store{dir: f.st.dir}).readContinuationHistory(context.Background(), m)
	if err != nil || len(history) != 2 || history[1].Final != "saved new answer" {
		t.Fatalf("synchronized prefix unavailable: %v", err)
	}
	journal := continuationPiJournalBytes(t, f.st, m)
	f.m = m
	if _, _, err := f.prepare(settledContinuationSource(7)); err != nil || !bytes.Equal(journal, continuationPiJournalBytes(t, f.st, m)) {
		t.Fatalf("retry rewrote synchronized rows: %v", err)
	}
}

func TestSessionContinuationPiPrepareRejectsConflictingJournalAndSmallCapacity(t *testing.T) {
	for _, mode := range []string{"partial-journal", "capacity", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			f := newContinuationPiPrepareFixture(t, nil)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			budget := continuationContextBudget{}
			path := filepath.Join(f.st.dir, "session-continuations", continuationProjectionPath(f.m.SessionID, "s1"))
			if mode == "partial-journal" {
				file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
				if err != nil {
					t.Fatal(err)
				}
				_, err = file.WriteString("{partial")
				file.Close()
				if err != nil {
					t.Fatal(err)
				}
			} else if mode == "capacity" {
				budget.PromptBytes = 1
			} else {
				cancel()
			}
			before := continuationPiJournalBytes(t, f.st, f.m)
			_, _, err := f.st.prepareContinuationPiSwitch(ctx, f.m.Revision, f.draft, f.input, f.lease, budget, settledContinuationSource(7))
			m, readErr := f.st.readSessionContinuation(f.m.SessionID)
			if err == nil || readErr != nil || m.Revision != f.m.Revision || m.PendingHandoffID != "" ||
				!bytes.Equal(before, continuationPiJournalBytes(t, f.st, m)) {
				t.Fatalf("failed preparation damaged journal/metadata: %v", err)
			}
			if _, err := f.st.readSessionHandoff(m.SessionID, f.draft.ID); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("failed preparation saved handoff")
			}
		})
	}
}

func TestSessionContinuationSwitchPrepareRequiresExplicitCheck(t *testing.T) {
	f := newContinuationPiPrepareFixture(t, nil)
	h, _, err := f.st.buildNativeSessionHandoff(context.Background(), f.m.SessionID, f.m.Revision, f.draft, continuationContextBudget{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.prepareContinuationSwitchWithCheck(context.Background(), f.m.Revision, h, nil); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("nil check accepted: %v", err)
	}
}
