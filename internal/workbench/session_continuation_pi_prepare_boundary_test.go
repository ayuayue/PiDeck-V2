//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
)

func TestSessionContinuationPiPrepareRejectsInvalidOwnership(t *testing.T) {
	for _, mode := range []string{"nil-input", "nil-writer", "nil-inspection", "stale-revision", "generation", "native-id", "native-path", "source-segment", "released-input", "revoked-input", "closed-writer", "foreign-root"} {
		t.Run(mode, func(t *testing.T) {
			f := newContinuationPiPrepareFixture(t, nil)
			st, revision, input, lease := f.st, f.m.Revision, f.input, f.lease
			inspect := settledContinuationSource(7)
			switch mode {
			case "nil-input":
				input = nil
			case "nil-writer":
				lease = nil
			case "nil-inspection":
				inspect = nil
			case "stale-revision":
				revision++
			case "generation":
				f.draft.Generation++
			case "native-id":
				f.input.sessionID = "foreign-pi"
			case "native-path":
				f.input.sessionFile += ".foreign"
			case "source-segment":
				f.draft.SourceSegmentID = "foreign"
			case "released-input":
				f.input.release()
			case "revoked-input":
				f.input.revoked.Store(true)
			case "closed-writer":
				f.lease.Close()
			case "foreign-root":
				st = &store{dir: t.TempDir()}
			}
			_, _, err := st.prepareContinuationPiSwitch(context.Background(), revision, f.draft, input, lease, continuationContextBudget{}, inspect)
			if err == nil {
				t.Fatal("invalid ownership prepared switch")
			}
			m, _ := f.st.readSessionContinuation(f.m.SessionID)
			if m.Revision != f.m.Revision || m.PendingHandoffID != "" || f.reads.Load() != 0 {
				t.Fatal("invalid ownership changed metadata or issued native command")
			}
		})
	}
}

func TestSessionContinuationPiPrepareRejectsNativeActivity(t *testing.T) {
	for _, mode := range []string{"streaming", "compacting", "queued", "foreign-session"} {
		t.Run(mode, func(t *testing.T) {
			f := newContinuationPiPrepareFixture(t, func(state map[string]any) {
				switch mode {
				case "streaming":
					state["isStreaming"] = true
				case "compacting":
					state["isCompacting"] = true
				case "queued":
					state["pendingMessageCount"] = 1
				case "foreign-session":
					state["sessionId"] = "foreign-pi"
				}
			})
			_, _, err := f.prepare(settledContinuationSource(7))
			if !errors.Is(err, errContinuationSourceBusy) || f.reads.Load() != 1 {
				t.Fatalf("native activity bypassed inspection: %v", err)
			}
			m, _ := f.st.readSessionContinuation(f.m.SessionID)
			if m.Revision != f.m.Revision || m.PendingHandoffID != "" {
				t.Fatal("busy native source changed metadata")
			}
		})
	}
}

func TestSessionContinuationPiPrepareChecksAtEachDurableBoundary(t *testing.T) {
	for _, mode := range []string{"background", "notice", "event", "native-change", "error"} {
		for _, at := range []int{1, 2, 3, 4} {
			t.Run(mode+"/"+string(rune('0'+at)), func(t *testing.T) {
				f := newContinuationPiPrepareFixture(t, nil)
				prefix := continuationPiJournalBytes(t, f.st, f.m)
				calls := 0
				inspect := func(ctx context.Context) (continuationSourceState, error) {
					calls++
					state, err := settledContinuationSource(7)(ctx)
					if calls == at {
						switch mode {
						case "background":
							state.BackgroundKnown = false
						case "notice":
							state.PendingNotices = 1
						case "event":
							f.wire.client.invalidateContinuationSource()
						case "native-change":
							// A fresh completed native row before capture is valid.
							appendContinuationNativeRows(t, f.binding.NativePath,
								continuationPiContextRecord("label", "late", "a1", map[string]any{}))
						case "error":
							return state, errors.New("source inspection failed")
						}
					}
					return state, err
				}
				_, _, err := f.prepare(inspect)
				if mode == "native-change" && at <= 2 {
					if err != nil {
						t.Fatal(err)
					}
					return
				}
				if err == nil || calls != at {
					t.Fatalf("source failure bypassed boundary %d: calls=%d err=%v", at, calls, err)
				}
				m, readErr := f.st.readSessionContinuation(f.m.SessionID)
				if readErr != nil || m.PendingHandoffID != "" || m.Revision != f.m.Revision ||
					!bytes.Equal(prefix, continuationPiJournalBytes(t, f.st, m)) {
					t.Fatal("failed prepare published switch or rewrote history")
				}
				h, handoffErr := f.st.readSessionHandoff(m.SessionID, f.draft.ID)
				if at == 4 {
					if handoffErr != nil || h.Phase != continuationPrepared || h.Revision != 1 {
						t.Fatalf("durable orphan was not retained: %v", handoffErr)
					}
					if _, _, retryErr := f.prepare(settledContinuationSource(7)); retryErr == nil {
						t.Fatal("reused abandoned handoff identity")
					}
				} else if !errors.Is(handoffErr, os.ErrNotExist) {
					t.Fatalf("failed boundary persisted handoff: %v", handoffErr)
				}
			})
		}
	}
}
