//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
)

func TestSessionContinuationPiInitialPrepareRejectsInvalidOwnership(t *testing.T) {
	for _, mode := range []string{"nil-input", "nil-writer", "nil-inspection", "logical-id", "segment-id", "driver", "remote", "preset", "generation", "native-id", "native-path", "released-input", "revoked-input", "closed-writer", "foreign-root", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			f := newContinuationPiInitialPrepareFixture(t, nil)
			st, input, lease := f.st, f.input, f.lease
			inspect := settledContinuationSource(7)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch mode {
			case "nil-input":
				input = nil
			case "nil-writer":
				lease = nil
			case "nil-inspection":
				inspect = nil
			case "logical-id":
				f.draft.SessionID = "../outside"
			case "segment-id":
				f.draft.SourceSegmentID = "../outside"
			case "driver":
				f.binding.Driver = "codex-native"
			case "remote":
				f.binding.Target = "remote-host"
			case "preset":
				f.binding.Preset = "foreign"
			case "generation":
				f.draft.Generation++
			case "native-id":
				f.input.sessionID = "foreign-pi"
			case "native-path":
				f.input.sessionFile += ".foreign"
			case "released-input":
				f.input.release()
			case "revoked-input":
				f.input.revoked.Store(true)
			case "closed-writer":
				f.lease.Close()
			case "foreign-root":
				st = &store{dir: t.TempDir()}
			case "cancelled":
				cancel()
			}
			_, _, err := st.prepareInitialContinuationPiSwitch(ctx, f.draft, f.binding, input, lease, continuationContextBudget{}, inspect)
			if err == nil || f.reads.Load() != 0 {
				t.Fatalf("invalid initial ownership issued commands: %v", err)
			}
			assertContinuationPiInitialUnpublished(t, f)
		})
	}
}

func TestSessionContinuationPiInitialPrepareKeepsUnknownNativeWorkBlocked(t *testing.T) {
	for _, mode := range []string{"get-state-only", "streaming", "compacting", "queued", "foreign-session", "worker"} {
		t.Run(mode, func(t *testing.T) {
			f := newContinuationPiInitialPrepareFixture(t, func(state map[string]any) {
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
			inspect := settledContinuationSource(7)
			if mode == "get-state-only" {
				inspect = f.input.inspect
			} else if mode == "worker" {
				inspect = func(ctx context.Context) (continuationSourceState, error) {
					state, err := settledContinuationSource(7)(ctx)
					state.Worker = true
					return state, err
				}
			}
			if _, _, err := f.prepareInitial(inspect); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatalf("unproven source was adopted: %v", err)
			}
			assertContinuationPiInitialUnpublished(t, f)
		})
	}
}

func TestSessionContinuationPiInitialPrepareRechecksPublicationAndPreparation(t *testing.T) {
	for _, mode := range []string{"background", "notice", "event", "error", "native-change"} {
		for at := 1; at <= 6; at++ {
			t.Run(fmt.Sprintf("%s/%d", mode, at), func(t *testing.T) {
				f := newContinuationPiInitialPrepareFixture(t, nil)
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
						case "error":
							return state, errors.New("initial source inspection failed")
						case "native-change":
							appendContinuationNativeRows(t, f.binding.NativePath,
								continuationPiContextRecord("label", "late", "a1", map[string]any{}))
						}
					}
					return state, err
				}
				_, _, err := f.prepareInitial(inspect)
				if mode == "native-change" && (at == 1 || at == 3 || at == 4) {
					if err != nil {
						t.Fatal(err)
					}
					return
				}
				if err == nil || calls != at {
					t.Fatalf("initial boundary bypassed: calls=%d err=%v", calls, err)
				}
				if at <= 2 {
					assertContinuationPiInitialUnpublished(t, f)
				} else {
					m, err := f.st.readSessionContinuation("logical")
					if err != nil || m.Revision != 1 || m.PendingHandoffID != "" {
						t.Fatalf("later failure damaged published import: %v", err)
					}
					h, err := f.st.readSessionHandoff("logical", "h1")
					if at == 6 {
						if err != nil || h.Phase != continuationPrepared {
							t.Fatalf("last boundary lost durable orphan: %v", err)
						}
					} else if !errors.Is(err, os.ErrNotExist) {
						t.Fatal("earlier failure persisted handoff")
					}
				}
				assertContinuationPiStagingEmpty(t, f.st)
			})
		}
	}
}

func assertContinuationPiInitialUnpublished(t *testing.T, f *continuationPiPrepareFixture) {
	t.Helper()
	manifests, failed := f.st.readSessionContinuationEntries()
	if len(manifests) != 0 || len(failed) != 0 {
		t.Fatal("failed initial switch published an incomplete import")
	}
	if _, err := f.st.readSessionHandoff("logical", "h1"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed initial switch saved a handoff")
	}
	assertContinuationPiStagingEmpty(t, f.st)
	before, _ := os.ReadFile(f.binding.NativePath)
	if len(before) == 0 || !bytes.HasSuffix(before, []byte{'\n'}) {
		t.Fatal("initial failure damaged native history")
	}
}
