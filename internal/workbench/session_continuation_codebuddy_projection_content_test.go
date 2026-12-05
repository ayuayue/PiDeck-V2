//go:build !js && !android && !ios

package workbench

import (
	"context"
	"os"
	"testing"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestSessionContinuationCodeBuddyProjectionPreservesToolShapes(t *testing.T) {
	for _, mode := range []string{"object", "blocks", "failed", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, _ := continuationCodeBuddyProjectionFixture(t, "projection-normal")
			rewriteContinuationCodeBuddyProjection(t, run.binding.NativePath, func(r []map[string]any) []map[string]any {
				switch mode {
				case "object":
					r[4]["output"] = map[string]any{"type": "text", "text": "native object output"}
				case "blocks":
					r[4]["output"] = []map[string]any{{"type": "text", "text": "first\n"}, {"type": "text", "text": "second"}}
				default:
					r[4]["status"] = mode
				}
				return r
			})
			done, err := run.complete(context.Background(), c.token())
			if err != nil {
				t.Fatal(err)
			}
			history, err := st.readContinuationHistory(context.Background(), done.Manifest)
			if err != nil || len(history) != 1 {
				t.Fatal("saved tool shape could not be reopened", err)
			}
			tool := history[0].Steps[2].Tools[0]
			switch mode {
			case "object":
				if tool.Output != "native object output" {
					t.Fatal("object output lost")
				}
			case "blocks":
				if tool.Output != "first\nsecond" {
					t.Fatal("block order lost")
				}
			case "failed":
				if tool.Status != chat.Failed || !tool.IsError {
					t.Fatal("tool failure lost")
				}
			case "cancelled":
				if tool.Status != chat.Cancelled || !tool.IsError {
					t.Fatal("tool cancellation lost")
				}
			}
		})
	}
}

func TestSessionContinuationCodeBuddyProjectionRechecksNativeAfterSave(t *testing.T) {
	st, c, run, _ := continuationCodeBuddyProjectionFixture(t, "projection-normal")
	checks := 0
	run.lease.mu.Lock()
	got, err := st.finishContinuationCodeBuddyProjection(context.Background(), c.token(), run.lease, run.binding, run.stopReason, func() error {
		checks++
		if checks == 2 {
			file, err := os.OpenFile(run.binding.NativePath, os.O_APPEND|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			_, err = file.WriteString("{}\n")
			_ = file.Close()
			return err
		}
		return nil
	})
	run.lease.mu.Unlock()
	if err == nil || got.Handoff.Phase != continuationAccepted {
		t.Fatal("concurrently changed native source cleared accepted receipt")
	}
	m, err := st.readSessionContinuation(c.Manifest.SessionID)
	if err != nil || m.PendingHandoffID != c.Handoff.ID || m.Segments[1].FirstTurn != "" {
		t.Fatal("native change published terminal references")
	}
}
