//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/ui/chat"

	"example.com/pideck/internal/orchestration"
)

func backgroundDispatch(id string) toolRun {
	return toolRun{CallID: "call-" + id, Name: "subagent", Status: chat.Completed,
		Subagent: &piSubagentInfo{Mode: "single", AsyncID: id}, Output: "Background receipt"}
}

func TestDelegationBackgroundRequiresCorrelatedBackendCompletion(t *testing.T) {
	for _, tc := range []struct {
		name    string
		runs    []toolRun
		notices []piSubagentNotice
		pending bool
		failed  bool
	}{
		{name: "no dispatch"},
		{name: "foreground", runs: []toolRun{{CallID: "foreground", Name: "subagent", Status: chat.Completed, Output: "Finished inline"}}},
		{name: "receipt", runs: []toolRun{backgroundDispatch("job-1")}, pending: true},
		{name: "complete", runs: []toolRun{backgroundDispatch("job-1")}, notices: []piSubagentNotice{{RunID: "job-1", Status: "completed"}}},
		{name: "wrong run", runs: []toolRun{backgroundDispatch("job-1")}, notices: []piSubagentNotice{{RunID: "old-job", Status: "completed"}}, pending: true},
		{name: "partial batch", runs: []toolRun{backgroundDispatch("job-1"), backgroundDispatch("job-2")}, notices: []piSubagentNotice{{RunID: "job-1", Status: "completed"}}, pending: true},
		{name: "paused", runs: []toolRun{backgroundDispatch("job-1")}, notices: []piSubagentNotice{{RunID: "job-1", Status: "paused"}}, pending: true},
		{name: "failed", runs: []toolRun{backgroundDispatch("job-1")}, notices: []piSubagentNotice{{RunID: "job-1", Status: "failed"}}, pending: true, failed: true},
		{name: "stopped", runs: []toolRun{backgroundDispatch("job-1")}, notices: []piSubagentNotice{{RunID: "job-1", Status: "stopped"}}, pending: true, failed: true},
		{name: "late success", runs: []toolRun{backgroundDispatch("job-1")}, notices: []piSubagentNotice{{RunID: "job-1", Status: "failed"}, {RunID: "job-1", Status: "completed"}}, pending: true, failed: true},
		{name: "held", runs: []toolRun{{CallID: "held", Name: "subagent", Status: chat.Completed, Subagent: &piSubagentInfo{NotLaunched: true}}}},
		{name: "legacy receipt", runs: []toolRun{{CallID: "legacy", Name: "subagent", Status: chat.Completed, Output: "Async: reviewer [job-1]"}}, notices: []piSubagentNotice{{RunID: "job-1", Status: "completed"}}, pending: true},
		{name: "opaque agent", runs: []toolRun{{CallID: "opaque", Name: "Agent", Status: chat.Completed, Output: "Agent started in background."}}, pending: true},
		{name: "launch in flight", runs: []toolRun{{CallID: "starting", Name: "Agent", Status: chat.Running}}, pending: true},
		{name: "launch error", runs: []toolRun{{CallID: "failed", Name: "Agent", Status: chat.Failed, IsError: true}}, pending: true},
		{name: "ordinary content", runs: []toolRun{{CallID: "read", Name: "read", Status: chat.Completed, Output: "Agent started in background."}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turns := []turn{{ID: "main", Prompt: "<task-notification><task-id>job-1</task-id><status>completed</status></task-notification>",
				Steps: []turnStep{{Tools: tc.runs}, {Text: "All workers finished", Subagents: tc.notices}}}}
			// A stale live dispatch receipt cannot reverse structured completion.
			pending, why := delegationBackgroundOutcome(turns, tc.runs)
			if pending != tc.pending || (why != "") != tc.failed {
				t.Fatalf("background pending=%v error=%q; want pending=%v failed=%v", pending, why, tc.pending, tc.failed)
			}
		})
	}
}

func TestDelegationCompletionWaitsForBackgroundMetadata(t *testing.T) {
	for _, outcome := range []string{"completed", "failed", "cancelled"} {
		t.Run(outcome, func(t *testing.T) {
			a, screen, _, worker, _ := orchestrationFixture(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			finished := make(chan orchestration.Result, 1)
			var pending atomic.Bool
			var stop func()
			screen.Post(func() {
				worker.turns.Set([]turn{{ID: "main", Status: chat.Completed, End: time.Now(), Final: "original writer result",
					Steps: []turnStep{{Tools: []toolRun{backgroundDispatch("job-1")}}}}})
				stop = a.watchDelegationCompletion(ctx, worker, "main", finished, &pending)
			})
			screen.Settle()
			t.Cleanup(func() {
				screen.Post(func() { stop() })
				screen.Settle()
			})
			assertWaiting := func() {
				t.Helper()
				select {
				case got := <-finished:
					t.Fatalf("worker finished before background evidence: %+v", got)
				default:
				}
				if !pending.Load() {
					t.Fatal("unresolved background execution lost its ownership fence")
				}
			}
			assertWaiting()
			// The presentation projector understands this envelope. The executor
			// must not consume it as a completion receipt.
			screen.Post(func() {
				worker.turns.Update(func(turns []turn) []turn {
					return append(turns, turn{ID: "plain-notice", System: true, Status: chat.Completed,
						Prompt: "<task-notification><task-id>job-1</task-id><status>completed</status></task-notification>"})
				})
			})
			screen.Settle()
			assertWaiting()
			status := outcome
			if outcome == "cancelled" {
				cancel()
				status = "completed"
			}
			screen.Post(func() {
				details, _ := json.Marshal(map[string]any{"runs": []piSubagentNotice{{RunID: "job-1", Status: status}}})
				if !a.applyPiSubagentNotice(worker, piMessage{Role: "custom", CustomType: "subagent-notify", Content: json.RawMessage(`"background result"`), Details: details}) {
					t.Error("backend metadata was not applied")
				}
			})
			screen.Settle()
			if outcome == "cancelled" {
				assertWaiting()
				return
			}
			select {
			case result := <-finished:
				if result.Output != "original writer result" || (result.Error != "") != (outcome == "failed") || pending.Load() != (outcome == "failed") {
					t.Fatalf("wrong completion result=%+v backgroundPending=%v", result, pending.Load())
				}
			default:
				t.Fatal("correlated backend result did not settle the worker")
			}
		})
	}
}
