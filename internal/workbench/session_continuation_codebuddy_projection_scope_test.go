//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSessionContinuationCodeBuddyProjectionRechecksDurableBoundaries(t *testing.T) {
	for _, entry := range []string{"live", "recovery"} {
		for _, boundary := range []string{"manifest", "handoff", "unchanged"} {
			for _, failure := range []string{"runtime-proof", "native-file"} {
				if boundary == "unchanged" && failure == "native-file" {
					continue
				}
				t.Run(entry+"/"+boundary+"/"+failure, func(t *testing.T) {
					var (
						st       *store
						c        continuationSwitch
						run      *continuationCodeBuddyRuntime
						lease    *continuationWriterLease
						plan     *continuationCodeBuddyPlan
						commands string
						stop     string
					)
					if entry == "recovery" {
						st, c, lease, plan, commands = continuationCodeBuddyRecoveryFixture(t, "projection-normal")
						c = mustAdvanceContinuationSwitch(t, st, c, continuationAccepted, "native-user-entry")
					} else {
						st, c, run, commands = continuationCodeBuddyProjectionFixture(t, "projection-normal")
						lease, stop = run.lease, run.stopReason
					}
					binding := c.Manifest.Segments[1].Binding
					read := func(path string) []byte {
						t.Helper()
						raw, err := os.ReadFile(path)
						if err != nil {
							t.Fatal(err)
						}
						return raw
					}
					sourcePath := c.Manifest.Segments[0].Binding.NativePath
					sourceBefore, nativeBefore := read(sourcePath), read(binding.NativePath)
					nativeWant := nativeBefore
					commandsBefore, commandErr := os.ReadFile(commands)
					if commandErr != nil && !errors.Is(commandErr, os.ErrNotExist) {
						t.Fatal(commandErr)
					}
					invalidated := false
					check := func() error {
						if run != nil {
							if err := run.checkReceiptScope(); err != nil {
								return err
							}
						}
						// These reads do not reacquire metadata or writer locks. The
						// saved state, rather than callback counts or timing, is the barrier.
						m, err := st.readSessionContinuation(c.Manifest.SessionID)
						if err != nil {
							return err
						}
						h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
						if err != nil {
							return err
						}
						reached := boundary == "manifest" && m.Segments[1].FirstTurn != "" ||
							boundary == "handoff" && h.Phase == continuationCompleted
						if !reached {
							return nil
						}
						if failure == "runtime-proof" {
							invalidated = true
							return errContinuationSourceBusy
						}
						if !invalidated {
							invalidated = true
							nativeWant = append(append([]byte(nil), nativeBefore...), '\n')
							return os.WriteFile(binding.NativePath, nativeWant, 0600)
						}
						return nil
					}
					var got continuationSwitch
					var err error
					if entry == "recovery" {
						got, err = st.reconcileContinuationCodeBuddy(context.Background(), c.token(), lease, plan, func(ctx context.Context) error {
							if err := ctx.Err(); err != nil {
								return err
							}
							return check()
						})
					} else {
						lease.mu.Lock()
						got, err = st.finishContinuationCodeBuddyProjection(context.Background(), c.token(), lease, binding, stop, check)
						lease.mu.Unlock()
					}
					journalPath := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
					if boundary != "unchanged" {
						if err == nil || !invalidated {
							t.Fatalf("completion skipped %s evidence check: phase=%s pending=%q invalidated=%v err=%v", boundary,
								got.Handoff.Phase, got.Manifest.PendingHandoffID, invalidated, err)
						}
						if failure == "runtime-proof" && !errors.Is(err, errContinuationSourceBusy) {
							t.Fatalf("original runtime evidence failure lost: %v", err)
						}
						m, readErr := st.readSessionContinuation(c.Manifest.SessionID)
						if readErr != nil {
							t.Fatal(readErr)
						}
						h, readErr := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
						if readErr != nil {
							t.Fatal(readErr)
						}
						want := continuationAccepted
						if boundary == "handoff" {
							want = continuationCompleted
						}
						if h.Phase != want || h.NativeTurnID != c.Handoff.NativeTurnID || m.PendingHandoffID != h.ID ||
							m.Segments[1].FirstTurn != c.Handoff.Request.TurnID || m.Segments[1].LastTurn != c.Handoff.Request.TurnID ||
							m.Segments[1].Model != "native-codebuddy-model" || !sameContinuationHandoffPayload(c.Handoff, h) ||
							!reflect.DeepEqual(m, got.Manifest) || !reflect.DeepEqual(h, got.Handoff) {
							t.Fatalf("last durable state lost: manifest=%+v handoff=%+v", m, h)
						}
						journalBefore := read(journalPath)
						if bytes.Count(journalBefore, []byte{'\n'}) != 1 {
							t.Fatal("failed completion lost or duplicated its saved journal")
						}
						// A later explicit retry can finish with restored runtime proof.
						// Damaged native evidence must still fail without replay or repair.
						if entry == "recovery" {
							got, err = st.reconcileContinuationCodeBuddy(context.Background(), got.token(), lease, plan, stoppedContinuationCodeBuddyFixture)
						} else {
							got, err = run.complete(context.Background(), got.token())
						}
						if !bytes.Equal(journalBefore, read(journalPath)) {
							t.Fatal("explicit retry rewrote the saved journal")
						}
						if failure == "native-file" && (err == nil || !reflect.DeepEqual(m, got.Manifest) || !reflect.DeepEqual(h, got.Handoff)) {
							t.Fatalf("damaged native retry changed durable state: phase=%s pending=%q err=%v", got.Handoff.Phase, got.Manifest.PendingHandoffID, err)
						}
					}
					if boundary == "unchanged" || failure == "runtime-proof" {
						if err != nil || got.Handoff.Phase != continuationCompleted || got.Manifest.PendingHandoffID != "" {
							t.Fatalf("completion or explicit retry: phase=%s pending=%q err=%v", got.Handoff.Phase, got.Manifest.PendingHandoffID, err)
						}
					}
					if !bytes.Equal(sourceBefore, read(sourcePath)) || !bytes.Equal(nativeWant, read(binding.NativePath)) {
						t.Fatal("terminal persistence changed native evidence")
					}
					history, err := (&store{dir: st.dir}).readContinuationHistory(context.Background(), got.Manifest)
					if err != nil || len(history) != 1 || history[0].Final != "answer\n完整回复" {
						t.Fatalf("ordinary reload lost terminal history: %+v, %v", history, err)
					}
					commandsAfter, afterErr := os.ReadFile(commands)
					if !bytes.Equal(commandsBefore, commandsAfter) || commandErr == nil && afterErr != nil ||
						commandErr != nil && !errors.Is(afterErr, os.ErrNotExist) {
						t.Fatal("terminal persistence replayed input or launched a command")
					}
					if entry == "recovery" && plan.command.Process != nil {
						t.Fatal("offline recovery launched CodeBuddy")
					}
					for _, b := range []continuationNativeBinding{c.Manifest.Segments[0].Binding, binding} {
						other, err := st.acquireContinuationWriter(context.Background(), "other-owner", []continuationNativeBinding{b})
						if !errors.Is(err, errContinuationLeaseBusy) {
							if other != nil {
								_ = other.Close()
							}
							t.Fatalf("terminal persistence released a native writer: %v", err)
						}
					}
				})
			}
		}
	}
}
