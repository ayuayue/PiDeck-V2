//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"example.com/pideck/internal/orchestration"
)

func TestWorkflowAttemptHistoryPagesAndPreservesEvidence(t *testing.T) {
	var calls atomic.Int32
	first := attemptHistoryRecord(1, "original output\nlast evidence line")
	first.Task.State, first.Task.Stopped = orchestration.Unknown, false
	first.Task.Configuration.Effective = &orchestration.Selection{Backend: "acp", Model: "confirmed-model"}
	second := attemptHistoryRecord(3, "later output")
	admitted := time.Date(2026, 12, 8, 1, 2, 3, 0, time.UTC)
	second.AdmittedAt = &admitted
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return core.Scroll{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			workflowAttempts(cx, first.Task.ID, func(ctx context.Context, after int64) (delegationAttemptsPage, error) {
				calls.Add(1)
				if after == 0 {
					return delegationAttemptPage(first.Task.ID, after, 1, []orchestration.AttemptRecord{first, second})
				}
				if after != 1 {
					t.Errorf("cursor = %d, want 1", after)
				}
				return delegationAttemptPage(first.Task.ID, after, 1, []orchestration.AttemptRecord{second})
			}),
		}}
	}, nsgotest.Size(1000, 800))
	if calls.Load() != 0 {
		t.Fatal("collapsed history performed a read")
	}
	screen.Press("id:workflow-attempts-history-task")
	screen.WaitFor("id:workflow-attempt-record-"+first.Task.Attempt.ID, 3*time.Second)
	screen.WaitFor("text:入场时间未知 · 执行停止未确认", 3*time.Second)
	screen.Press("text:完整执行证据")
	screen.WaitFor("text:/confirmed-model/", 3*time.Second)
	if !strings.Contains(strings.Join(screen.Texts(), "\n"), `original output\nlast evidence line`) {
		t.Fatal("full result evidence was truncated")
	}
	screen.ScrollIntoView("id:workflow-attempt-more-history-task")
	screen.Press("id:workflow-attempt-more-history-task")
	screen.WaitFor("id:workflow-attempt-record-"+second.Task.Attempt.ID, 3*time.Second)
	if screen.Exists("id:workflow-attempt-record-"+first.Task.Attempt.ID) || screen.Enabled("id:workflow-attempt-more-history-task") {
		t.Fatal("continuation retained the old page or advertised an extra page")
	}
	screen.Press("id:workflow-attempt-refresh-history-task")
	screen.WaitFor("id:workflow-attempt-record-"+first.Task.Attempt.ID, 3*time.Second)
	if calls.Load() != 3 {
		t.Fatalf("page reads = %d, want 3", calls.Load())
	}
}

func TestWorkflowAttemptHistoryCancelsAndRejectsLateRead(t *testing.T) {
	var calls atomic.Int32
	cancelled, release := make(chan struct{}), make(chan struct{})
	releaseRead := sync.OnceFunc(func() { close(release) })
	defer releaseRead()
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return workflowAttempts(cx, "history-task", func(ctx context.Context, after int64) (delegationAttemptsPage, error) {
			if calls.Add(1) == 1 {
				<-ctx.Done()
				close(cancelled)
				<-release
				return delegationAttemptPage("history-task", after, 10, []orchestration.AttemptRecord{attemptHistoryRecord(1, "stale")})
			}
			return delegationAttemptPage("history-task", after, 10, nil)
		})
	})
	screen.Press("id:workflow-attempts-history-task")
	screen.WaitUntil(3*time.Second, func() bool { return calls.Load() == 1 })
	// Buttons remain responsive while the off-graph read is blocked.
	screen.Press("id:workflow-attempts-history-task")
	select {
	case <-cancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("closing the panel did not cancel its read")
	}
	screen.Press("id:workflow-attempts-history-task")
	screen.WaitFor("text:没有已记录的尝试；旧记录与未派发步骤不会补造执行证据。", 3*time.Second)
	if screen.Enabled("id:workflow-attempt-more-history-task") {
		t.Fatal("empty legacy history offered a continuation")
	}
	// Resource disposal is also what protects a different task/run from this reply.
	// Release before settling so the obsolete fetch has a chance to post.
	releaseRead()
	screen.Settle()
	if screen.Exists("id:workflow-attempt-record-00000000000000000000000000000001") {
		t.Fatal("a disposed history read replaced the new panel")
	}
}

func TestWorkflowAttemptHistoryReadsStoreWithoutStartingSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PIDECK_V2_HOME", home)
	t.Setenv("PIDECK_V2_PI_CONFIG", t.TempDir())
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(`{"version":1,"scanPi":false,"telemetryEnabled":false,"autoModelCatalog":false}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(configWrites.Wait)
	t.Cleanup(sessionDraftWrites.Wait)
	t.Cleanup(acpArchiveWrites.Wait)
	var a *app
	var parent *session
	var ready *core.Signal[bool]
	record := attemptHistoryRecord(1, "stored evidence")
	record.Task.State, record.Task.Stopped = orchestration.Unknown, false
	record.Task.SessionID = "never-start-this-session"
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a = newApp(cx)
		project := t.TempDir()
		a.addWorkspace(project)
		a.trustProject(a.workspaceOf(project))
		parent = a.blankSession(newSessionID(), a.workspaceOf(project), "History parent")
		ready = core.NewSignal(cx, false)
		return core.Scroll{Style: core.Style{FlexGrow: 1}, Children: []core.Node{
			core.Show{When: ready.Get, Then: func(cx *core.Scope) core.Node {
				return a.workflowStep(cx, orchestration.WorkflowNode{ID: "review-1"}, record.Task)
			}},
		}}
	}, nsgotest.Size(1000, 800))
	t.Cleanup(a.closeDiag)
	t.Cleanup(a.orchestration.close)
	_, store, err := a.orchestration.open()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	record.Task.Scope = orchestration.Scope{Owner: parent.ID, Grant: "past-turn", Project: parent.WS, Deadline: time.Now().Add(time.Hour)}
	record.Task.Deadline = record.Task.Scope.Deadline
	record.Task.Configuration.Requested.RequestID = "history-ui"
	if _, _, err := store.Create(ctx, record.Task, 4, 32); err != nil {
		t.Fatal(err)
	}
	before, err := store.Attempts(ctx, parent.ID, record.Task.ID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	sessionCount := len(a.byID)
	screen.Post(func() { ready.Set(true) })
	screen.WaitFor("id:workflow-step-review-1", 3*time.Second)
	screen.Press("id:workflow-attempts-history-task")
	screen.WaitFor("id:workflow-attempt-record-"+record.Task.Attempt.ID, 3*time.Second)
	screen.Press("text:完整执行证据")
	screen.WaitFor("text:/attempt_identity.v1/", 3*time.Second)
	screen.Post(func() {
		if len(a.byID) != sessionCount || a.byID[record.Task.SessionID] != nil || parent.busy() {
			t.Error("reading persisted history started execution")
		}
	})
	screen.Settle()
	after, err := store.Attempts(ctx, parent.ID, record.Task.ID, 0, 10)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("reading history changed stored execution evidence: %v", err)
	}
}

func TestWorkflowAttemptHistoryReadErrorCanRetry(t *testing.T) {
	var calls atomic.Int32
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return workflowAttempts(cx, "history-task", func(context.Context, int64) (delegationAttemptsPage, error) {
			if calls.Add(1) == 1 {
				return delegationAttemptsPage{}, errors.New("history read unavailable")
			}
			return delegationAttemptPage("history-task", 0, 10, nil)
		})
	})
	screen.Press("id:workflow-attempts-history-task")
	screen.WaitFor("text:history read unavailable", 3*time.Second)
	if screen.Enabled("id:workflow-attempt-more-history-task") {
		t.Fatal("failed read offered a continuation")
	}
	screen.Press("id:workflow-attempt-refresh-history-task")
	screen.WaitFor("text:没有已记录的尝试；旧记录与未派发步骤不会补造执行证据。", 3*time.Second)
}
