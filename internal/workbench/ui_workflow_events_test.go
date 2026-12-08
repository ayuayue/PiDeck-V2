//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"example.com/pideck/internal/orchestration"
)

func timelinePage(seq int64, cursor string, more bool) orchestration.WorkflowEventCursorPage {
	return orchestration.WorkflowEventCursorPage{WorkflowEventPage: orchestration.WorkflowEventPage{RunID: "run", Next: seq, Head: 3, HasMore: more,
		Events: []orchestration.WorkflowEvent{{Seq: seq, Data: json.RawMessage(`{"entityId":"reviewer","state":"failed","fence":2,"recordedAt":"2026-12-08T20:00:01.000Z"}`)}}}, NextCursor: cursor}
}

func TestWorkflowEventsPageRefreshAndHistoryReset(t *testing.T) {
	var calls, resets atomic.Int32
	var stale atomic.Bool
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.Scroll{Style: core.Style{FlexGrow: 1}, Children: []core.Node{workflowEvents(cx,
			func(_ context.Context, cursor string) (orchestration.WorkflowEventCursorPage, error) {
				calls.Add(1)
				if cursor == "" {
					return timelinePage(1, "first", true), nil
				}
				if cursor != "first" {
					t.Errorf("unexpected cursor %q", cursor)
				}
				if stale.Load() {
					return orchestration.WorkflowEventCursorPage{}, orchestration.ErrWorkflowSnapshotRequired
				}
				return timelinePage(2, "second", false), nil
			}, func() { resets.Add(1) })}}
	}, nsgotest.Size(1000, 800))
	if calls.Load() != 0 {
		t.Fatal("collapsed timeline read events")
	}
	screen.Press("id:workflow-events")
	screen.WaitFor("id:workflow-event-1", 3*time.Second)
	screen.WaitFor("text:2026-12-08T20:00:01.000Z", 3*time.Second)
	screen.Press("text:完整事件事实")
	screen.WaitFor("text:/\"fence\": 2/", 3*time.Second)
	screen.Press("id:workflow-events-more")
	screen.WaitFor("id:workflow-event-2", 3*time.Second)
	if screen.Exists("id:workflow-event-1") || screen.Enabled("id:workflow-events-more") {
		t.Fatal("page was accumulated or offered invalid continuation")
	}
	screen.Press("id:workflow-events-refresh")
	screen.WaitUntil(3*time.Second, func() bool { return calls.Load() == 3 && screen.Exists("id:workflow-event-2") })
	stale.Store(true)
	screen.Press("id:workflow-events-refresh")
	screen.WaitFor("text:历史已变化，请重新读取运行状态和事件。", 3*time.Second)
	if screen.Enabled("id:workflow-events-more") || screen.Enabled("id:workflow-events-refresh") || screen.Exists("id:workflow-event-2") {
		t.Fatal("stale page remained actionable")
	}
	screen.Press("id:workflow-events-reset")
	screen.WaitFor("id:workflow-event-1", 3*time.Second)
	if calls.Load() != 5 || resets.Load() != 1 {
		t.Fatalf("reads/reset = %d/%d", calls.Load(), resets.Load())
	}
}

func TestWorkflowEventsCancelLateReadAndRetry(t *testing.T) {
	var calls atomic.Int32
	cancelled, release := make(chan struct{}), make(chan struct{})
	releaseRead := sync.OnceFunc(func() { close(release) })
	defer releaseRead()
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return workflowEvents(cx, func(ctx context.Context, _ string) (orchestration.WorkflowEventCursorPage, error) {
			switch calls.Add(1) {
			case 1:
				<-ctx.Done()
				close(cancelled)
				<-release
				return timelinePage(99, "stale", false), nil
			case 2:
				return orchestration.WorkflowEventCursorPage{}, errors.New("event read unavailable")
			default:
				return orchestration.WorkflowEventCursorPage{}, nil
			}
		}, func() {})
	})
	screen.Press("id:workflow-events")
	screen.WaitUntil(3*time.Second, func() bool { return calls.Load() == 1 })
	screen.Press("id:workflow-events")
	select {
	case <-cancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("panel close did not cancel read")
	}
	screen.Press("id:workflow-events")
	screen.WaitFor("text:event read unavailable", 3*time.Second)
	if screen.Enabled("id:workflow-events-more") {
		t.Fatal("error offered continuation")
	}
	screen.Press("id:workflow-events-refresh")
	screen.WaitFor("text:暂无已记录的事件；旧运行不会补造历史。", 3*time.Second)
	releaseRead()
	screen.Settle()
	if screen.Exists("id:workflow-event-99") {
		t.Fatal("late result replaced current page")
	}
}

func TestWorkflowEventTimelineUsesStoreWithoutExecution(t *testing.T) {
	a, screen, parent, _ := workflowRepairResumeFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	engine, store, err := a.orchestration.open()
	if err != nil {
		t.Fatal(err)
	}
	run := seedRepairPlanHost(t, ctx, store, orchestration.Scope{Owner: parent.ID, Project: parent.WS, Grant: "past-turn", Deadline: time.Now().Add(time.Hour)})
	for i := 0; i < 55; i++ {
		run.Revision++
		run.Error = fmt.Sprintf("audit revision %d", i)
		if err := store.SaveWorkflow(ctx, run); err != nil {
			t.Fatal(err)
		}
	}
	before := repairStageSnapshot(t, ctx, store, parent.ID, run)
	first, err := engine.WorkflowEventsSince(ctx, parent.ID, parent.WS, run.ID, "", 50)
	if err != nil || !first.HasMore {
		t.Fatalf("first page: %v", err)
	}
	second, err := engine.WorkflowEventsSince(ctx, parent.ID, parent.WS, run.ID, first.NextCursor, 50)
	if err != nil {
		t.Fatal(err)
	}
	var sessions int
	screen.Post(func() {
		sessions = len(a.byID)
		a.workflows.project.Set(parent.WS)
		a.workflows.run.Set(workflowRef{parent.WS, parent.ID, run.ID})
	})
	screen.WaitFor("id:workflow-events", 3*time.Second)
	screen.ScrollIntoView("id:workflow-events")
	screen.Press("id:workflow-events")
	screen.WaitFor("id:workflow-event-1", 3*time.Second)
	screen.ScrollIntoView("id:workflow-events-more")
	screen.Press("id:workflow-events-more")
	screen.WaitFor(fmt.Sprintf("id:workflow-event-%d", second.Events[0].Seq), 3*time.Second)
	if screen.Exists("id:workflow-event-1") {
		t.Fatal("next page retained old rows")
	}
	// Polling run details must not reset timeline pagination.
	screen.Post(func() { a.workflows.refresh.Update(func(n uint64) uint64 { return n + 1 }) })
	screen.Settle()
	screen.ScrollIntoView("id:workflow-events-refresh")
	screen.Press("id:workflow-events-refresh")
	screen.WaitFor(fmt.Sprintf("id:workflow-event-%d", second.Events[0].Seq), 3*time.Second)
	screen.Press("id:workflow-events-reset")
	screen.WaitFor("id:workflow-event-1", 3*time.Second)
	if repairStageSnapshot(t, ctx, store, parent.ID, run) != before || len(a.byID) != sessions {
		t.Fatal("audit viewing changed execution evidence or started a session")
	}
	// Trust is rechecked on every page, even for an ended original turn.
	screen.Post(func() { a.untrustProject(a.workspaceOf(parent.WS)) })
	screen.Settle()
	screen.ScrollIntoView("id:workflow-events-more")
	screen.Press("id:workflow-events-more")
	screen.WaitFor("text:workflow requires a trusted local project", 3*time.Second)
	if screen.Enabled("id:workflow-events-more") {
		t.Fatal("untrusted read retained continuation")
	}
}
