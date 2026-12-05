//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestSessionContinuationCodeBuddyRecoveryPreservesSupplement(t *testing.T) {
	for _, mode := range []string{"text", "error", "large"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, plan, commands := continuationCodeBuddyRecoveryFixture(t, "projection-supplement-"+mode)
			binding := c.Manifest.Segments[1].Binding
			native, err := os.ReadFile(binding.NativePath)
			if err != nil {
				t.Fatal(err)
			}
			got, err := st.reconcileContinuationCodeBuddy(context.Background(), c.token(), lease, plan, stoppedContinuationCodeBuddyFixture)
			if err != nil || got.Manifest.PendingHandoffID != "" {
				t.Fatal("offline supplement could not complete", err)
			}
			history, err := (&store{dir: st.dir}).readContinuationHistory(context.Background(), got.Manifest)
			if err != nil || len(history) != 1 {
				t.Fatal("offline supplement could not be reopened", err)
			}
			tool := history[0].Steps[2].Tools[0]
			want := "first\n完整正文"
			if mode == "large" {
				want = strings.Repeat("完整补充正文\n", 30000)
			} else if mode == "error" {
				want = "User declined to enter plan mode"
			}
			if !strings.Contains(tool.Output, want) || tool.IsError != (mode == "error") || (mode == "error" && tool.Status != chat.Failed) {
				t.Fatal("offline save lost supplement or error status")
			}
			after, err := os.ReadFile(binding.NativePath)
			if err != nil || !bytes.Equal(native, after) || plan.command.Process != nil {
				t.Fatal("offline save changed native data or started a process", err)
			}
			if _, err := os.Stat(commands); !os.IsNotExist(err) {
				t.Fatal("offline save sent native input")
			}
		})
	}
}

func TestSessionContinuationCodeBuddyProjectionSupplementRetriesOnlyStorage(t *testing.T) {
	st, c, run, commands := continuationCodeBuddyProjectionFixture(t, "projection-supplement-large")
	checks := 0
	run.lease.mu.Lock()
	got, err := st.finishContinuationCodeBuddyProjection(context.Background(), c.token(), run.lease, run.binding, run.stopReason, func() error {
		checks++
		if checks == 2 {
			return errors.New("test: interrupted supplemental journal save")
		}
		return nil
	})
	run.lease.mu.Unlock()
	if err == nil || got.Handoff.Phase != continuationAccepted {
		t.Fatal("interrupted supplement save cleared pending")
	}
	path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
	before, err := os.ReadFile(path)
	if err != nil || len(before) == 0 {
		t.Fatal("interrupted supplement save lost synced evidence", err)
	}
	done, err := run.complete(context.Background(), got.token())
	if err != nil || done.Manifest.PendingHandoffID != "" {
		t.Fatal("supplemental journal retry failed", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("supplement retry rewrote the synced snapshot", err)
	}
	history, err := st.readContinuationHistory(context.Background(), done.Manifest)
	if err != nil || len(history) != 1 || !strings.Contains(history[0].Steps[2].Tools[0].Output, strings.Repeat("完整补充正文\n", 30000)) {
		t.Fatal("retry lost the complete supplement", err)
	}
	log, err := os.ReadFile(commands)
	if err != nil || bytes.Count(log, []byte("session/prompt\n")) != 1 {
		t.Fatal("storage retry replayed native input", err)
	}
}
