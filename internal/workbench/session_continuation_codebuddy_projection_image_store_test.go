//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSessionContinuationCodeBuddyRecoveryToolImages(t *testing.T) {
	for _, mode := range []string{"array", "serialized", "output", "mirrored", "large", "missing"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, plan, commands := continuationCodeBuddyRecoveryFixture(t, "sending")
			binding := c.Manifest.Segments[1].Binding
			want := continuationCodeBuddyToolImages(t, binding, mode)
			if mode == "missing" {
				path := filepath.Join(plan.home, "blobs", continuationContentHash(want[0].Data)[:2], continuationContentHash(want[0].Data)+".png")
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			native, _ := os.ReadFile(binding.NativePath)
			done, err := st.reconcileContinuationCodeBuddy(context.Background(), c.token(), lease, plan, stoppedContinuationCodeBuddyFixture)
			if mode == "missing" {
				if err == nil || done.Handoff.Phase != continuationAccepted || done.Manifest.PendingHandoffID == "" {
					t.Fatal("missing tool image completed recovery", err)
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				if err := os.RemoveAll(filepath.Join(plan.home, "blobs")); err != nil {
					t.Fatal(err)
				}
				history, err := (&store{dir: st.dir}).readContinuationHistory(context.Background(), done.Manifest)
				if err != nil || len(history) != 1 || !reflect.DeepEqual(history[0].Steps[2].Tools[0].Images, want) {
					t.Fatal("offline image bytes could not reopen", err)
				}
			}
			after, _ := os.ReadFile(binding.NativePath)
			if !bytes.Equal(native, after) || plan.command.Process != nil {
				t.Fatal("offline image recovery wrote native data or started command")
			}
			if _, err := os.Stat(commands); !os.IsNotExist(err) {
				t.Fatal("offline image recovery sent native input")
			}
		})
	}
}

func TestSessionContinuationCodeBuddyProjectionToolImagesRecheckAroundSync(t *testing.T) {
	for _, checkAt := range []int{1, 2} {
		t.Run(string(rune('0'+checkAt)), func(t *testing.T) {
			st, c, run, commands := continuationCodeBuddyProjectionFixture(t, "projection-normal")
			images := continuationCodeBuddyToolImages(t, run.binding, "large")
			id := continuationContentHash(images[0].Data)
			path := filepath.Join(run.plan.home, "blobs", id[:2], id+".png")
			checks := 0
			run.lease.mu.Lock()
			got, err := st.finishContinuationCodeBuddyProjection(context.Background(), c.token(), run.lease, run.binding, run.stopReason, func() error {
				checks++
				if checks == checkAt {
					return os.WriteFile(path, bytes.Repeat([]byte{1}, len(images[0].Data)), 0600)
				}
				return nil
			})
			run.lease.mu.Unlock()
			if err == nil || got.Handoff.Phase != continuationAccepted {
				t.Fatal("changed native image was published", err)
			}
			m, err := st.readSessionContinuation(c.Manifest.SessionID)
			if err != nil || m.PendingHandoffID == "" || m.Segments[1].FirstTurn != "" {
				t.Fatal("changed image cleared pending", err)
			}
			journal := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
			before, readErr := os.ReadFile(journal)
			if checkAt == 1 && !os.IsNotExist(readErr) {
				t.Fatal("image changed before sync but journal was written")
			}
			if checkAt == 2 && (readErr != nil || len(before) == 0) {
				t.Fatal("post-sync image change lost saved evidence", readErr)
			}
			if err := os.WriteFile(path, images[0].Data, 0600); err != nil {
				t.Fatal(err)
			}
			done, err := run.complete(context.Background(), got.token())
			if err != nil {
				t.Fatal("image save retry failed", err)
			}
			if checkAt == 2 {
				after, _ := os.ReadFile(journal)
				if !bytes.Equal(before, after) {
					t.Fatal("retry rewrote synced image snapshot")
				}
			}
			history, err := st.readContinuationHistory(context.Background(), done.Manifest)
			if err != nil || len(history) != 1 || !reflect.DeepEqual(history[0].Steps[2].Tools[0].Images, images) {
				t.Fatal("image retry lost full content", err)
			}
			log, _ := os.ReadFile(commands)
			if strings.Count(string(log), "session/prompt\n") != 1 {
				t.Fatal("image retry replayed prompt")
			}
		})
	}
}
