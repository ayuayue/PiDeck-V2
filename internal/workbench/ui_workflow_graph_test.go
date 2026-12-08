//go:build !js && !android && !ios

package workbench

import (
	"context"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/orchestration"
)

func TestWorkflowGraphKeepsIdentityCameraAndCurrentFacts(t *testing.T) {
	nodes := []orchestration.WorkflowNode{
		{ID: "implement", TaskID: "writer"},
		{ID: "verify-1", TaskID: "check", DependsOn: []string{"implement"}},
		{ID: "review-1", TaskID: "first", DependsOn: []string{"verify-1"}},
		{ID: "review-2", TaskID: "second", DependsOn: []string{"verify-1"}},
		{ID: "summary", TaskID: "summary", DependsOn: []string{"review-1", "review-2"}},
	}
	initial := orchestration.WorkflowStatus{Run: orchestration.Workflow{ID: "graph-run", Nodes: nodes}, Tasks: []orchestration.Task{
		{ID: "second", State: orchestration.Pending}, {ID: "writer", State: orchestration.Completed},
		{ID: "summary", State: orchestration.Pending}, {ID: "first", State: orchestration.Running},
	}}
	var value *core.Signal[orchestration.WorkflowStatus]
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		value = core.NewSignalFunc(cx, initial, nil)
		a := &app{byID: make(map[string]*session)}
		return core.Scroll{Style: core.Style{Height: core.Pct(100)}, Children: []core.Node{core.Func(func(cx *core.Scope) core.Node {
			return a.workflowTaskGraph(cx, value.Get)
		})}}
	}, nsgotest.Size(1000, 650), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
	state := func(id string, want string) {
		t.Helper()
		if got := screen.Find("id:workflow-graph-state-" + id).Text; got != want {
			t.Fatalf("%s state = %q, want %q", id, got, want)
		}
	}
	state("verify-1", apptext.T("正在读取…"))
	state("implement", workflowStateLabel(orchestration.Completed))
	state("review-1", workflowStateLabel(orchestration.Running))
	if screen.Exists("id:workflow-step-verify-1") {
		t.Fatal("missing task borrowed another task's details")
	}
	label := func(id string) string { return "label:" + workflowStepLabel(id) }
	box := func(id string) core.Bounds { return screen.Find(label(id)).WindowFrame() }
	writer, check, first, second, summary := box("implement"), box("verify-1"), box("review-1"), box("review-2"), box("summary")
	if !(writer.Origin.Y < check.Origin.Y && check.Origin.Y < first.Origin.Y && first.Origin.Y == second.Origin.Y && second.Origin.Y < summary.Origin.Y) {
		t.Fatal("dependency ranks do not match the graph")
	}
	screen.Focus(label("review-2"))
	screen.Key("enter")
	if !screen.Find(label("review-2")).Props.Selected {
		t.Fatal("keyboard activation did not select the step")
	}
	screen.Press("id:workflow-graph-zoom-in")
	before := box("review-2")
	nodeID := screen.Find(label("review-2")).ID
	screen.Post(func() {
		next := initial
		next.Tasks = []orchestration.Task{{ID: "check", State: orchestration.Failed}, {ID: "second", State: orchestration.Unknown},
			{ID: "first", State: orchestration.Completed}, {ID: "summary", State: orchestration.Blocked}, {ID: "writer", State: orchestration.Completed}}
		next.Run.Revision++
		value.Set(next)
	})
	screen.Settle()
	state("verify-1", workflowStateLabel(orchestration.Failed))
	state("review-2", workflowStateLabel(orchestration.Unknown))
	if screen.Find(label("review-2")).ID != nodeID || !screen.Find(label("review-2")).Props.Selected || box("review-2") != before {
		t.Fatal("status refresh reset the node, selection, layout, or camera")
	}
	if !screen.Exists("id:workflow-step-verify-1") {
		t.Fatal("new task facts were not added to the details")
	}
	screen.Press("id:workflow-graph-open")
	if frame := screen.Find("id:workflow-task-detail-review-2").WindowFrame(); frame.Origin.Y < 0 || frame.Origin.Y >= 650 {
		t.Fatal("opening the selected step did not reveal its details")
	}
	screen.Resize(500, 650)
	if screen.Exists("id:workflow-graph") || !screen.Exists("id:workflow-step-review-2") {
		t.Fatal("narrow view did not retain the readable step list")
	}
	screen.Resize(1000, 650)
	screen.ScrollIntoView("id:workflow-graph")
	if !screen.Find(label("review-2")).Props.Selected || box("review-2").Size != before.Size {
		t.Fatal("resizing lost selection or zoom")
	}
	// Dependency edits rebuild the topology; ordinary task refreshes above do not.
	screen.Post(func() {
		next := value.Get()
		next.Run.Nodes = append(append([]orchestration.WorkflowNode(nil), next.Run.Nodes...), orchestration.WorkflowNode{ID: "review-3", TaskID: "third", DependsOn: []string{"summary"}})
		next.Tasks = append(next.Tasks, orchestration.Task{ID: "third", State: orchestration.Pending})
		value.Set(next)
	})
	screen.Settle()
	if !screen.Exists("id:workflow-graph-state-review-3") || !(box("review-3").Origin.Y > box("summary").Origin.Y) {
		t.Fatal("changed topology was not laid out")
	}
}

func TestWorkflowGraphHistoryInteractionsAreReadOnly(t *testing.T) {
	a, screen, parent, _ := workflowRepairResumeFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, store, err := a.orchestration.open()
	if err != nil {
		t.Fatal(err)
	}
	scope := orchestration.Scope{Owner: parent.ID, Project: parent.WS, Grant: "graph-view", Deadline: time.Now().Add(time.Hour)}
	run := seedRepairPlanHost(t, ctx, store, scope)
	before := repairStageSnapshot(t, ctx, store, parent.ID, run)
	history, err := store.Attempts(ctx, parent.ID, "reviewer", 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	screen.Post(func() {
		count = len(a.byID)
		a.workflows.project.Set(parent.WS)
		a.workflows.run.Set(workflowRef{parent.WS, parent.ID, run.ID})
	})
	screen.WaitFor("id:workflow-run-detail", 3*time.Second)
	screen.Resize(1300, 900)
	screen.WaitFor("id:workflow-graph", 3*time.Second)
	screen.Press("label:" + workflowStepLabel("review-1"))
	nodeID := screen.Find("label:" + workflowStepLabel("review-1")).ID
	// A real polled status refresh must keep the graph mounted outside details.
	screen.Post(func() { a.workflows.refresh.Update(func(n uint64) uint64 { return n + 1 }) })
	screen.Settle()
	screen.Press("id:workflow-graph-open")
	screen.Press("id:workflow-attempts-reviewer")
	screen.WaitFor("id:workflow-attempt-panel-reviewer", 3*time.Second)
	screen.WaitFor("id:workflow-attempt-record-"+history[0].Task.Attempt.ID, 3*time.Second)
	if after := repairStageSnapshot(t, ctx, store, parent.ID, run); after != before || len(a.byID) != count {
		t.Fatal("viewing graph or attempt history changed execution evidence or sessions")
	}
	if screen.Find("label:"+workflowStepLabel("review-1")).ID != nodeID {
		t.Fatal("polled status replaced the graph")
	}
}
