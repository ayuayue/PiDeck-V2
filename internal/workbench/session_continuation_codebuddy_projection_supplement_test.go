//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestSessionContinuationCodeBuddyProjectionSupplementPreservesNativeText(t *testing.T) {
	for _, mode := range []string{"text", "duplicate", "empty", "error", "large"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, commands := continuationCodeBuddyProjectionFixture(t, "projection-supplement-"+mode)
			native, err := os.ReadFile(run.binding.NativePath)
			if err != nil {
				t.Fatal(err)
			}
			done, err := run.complete(context.Background(), c.token())
			if err != nil {
				t.Fatal("native text supplement blocked completion", err)
			}
			reopened := &store{dir: st.dir}
			history, err := reopened.readContinuationHistory(context.Background(), done.Manifest)
			if err != nil || len(history) != 1 {
				t.Fatal("supplemental result could not be reopened", err)
			}
			tool := history[0].Steps[2].Tools[0]
			want := "whole tool output"
			switch mode {
			case "text":
				want += "\n\n[CodeBuddy tool result title]\nRead complete\n\n[CodeBuddy tool result content]\nfirst\n完整正文"
			case "error":
				want += "\n\n[CodeBuddy tool result error]\nUser declined to enter plan mode"
			case "large":
				want += "\n\n[CodeBuddy tool result content]\n" + strings.Repeat("完整补充正文\n", 30000)
			}
			status := chat.Completed
			if mode == "error" {
				status = chat.Failed
			}
			if tool.Output != want || tool.Status != status || tool.IsError != (mode == "error") || tool.DurationMs != 100 ||
				tool.Invocation != `{"path":"test.txt"}` || history[0].Final != "answer\n完整回复" || history[0].Status != chat.Completed {
				t.Fatal("supplement, tool error or original call details lost")
			}
			if mode == "large" {
				path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
				raw, err := os.ReadFile(path)
				var record continuationProjectionRecord
				if err != nil || json.Unmarshal(raw, &record) != nil || !record.External {
					t.Fatal("large supplement was not saved through the blob-backed journal", err)
				}
			}
			after, err := os.ReadFile(run.binding.NativePath)
			if err != nil || string(after) != string(native) {
				t.Fatal("saving supplemental content changed native history", err)
			}
			log, err := os.ReadFile(commands)
			if err != nil || strings.Count(string(log), "session/prompt\n") != 1 || strings.Contains(string(log), "session/load") {
				t.Fatal("supplement projection sent native input", err)
			}
		})
	}
}
