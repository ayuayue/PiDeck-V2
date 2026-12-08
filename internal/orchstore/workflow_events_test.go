//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"example.com/pideck/internal/orchestration"
)

func eventHead(t *testing.T, s *Store, run orchestration.Workflow) int64 {
	t.Helper()
	var head int64
	if err := s.db.QueryRow("SELECT COALESCE(MAX(seq),0) FROM run_events WHERE owner=? AND run_id=?", run.Scope.Owner, run.ID).Scan(&head); err != nil {
		t.Fatal(err)
	}
	return head
}

func eventPage(t *testing.T, s *Store, run orchestration.Workflow, after int64, limit int) WorkflowEventPage {
	t.Helper()
	page, err := s.WorkflowEvents(context.Background(), run.Scope.Owner, run.Scope.Project, run.ID, after, limit)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func eventFixture(t *testing.T, s *Store, id, project string) orchestration.Workflow {
	t.Helper()
	scope := testScope()
	scope.Project = project
	now := time.Now().UTC()
	run := orchestration.Workflow{ID: id, Revision: 1, Scope: scope, RequestID: id, Hash: id, State: orchestration.Running, CreatedAt: now, UpdatedAt: now, Deadline: scope.Deadline}
	var tasks []orchestration.Task
	for _, node := range []string{"first", "second"} {
		taskID := id + "-" + node
		run.Nodes = append(run.Nodes, orchestration.WorkflowNode{ID: node, TaskID: taskID})
		tasks = append(tasks, orchestration.Task{ID: taskID, Revision: 1, Scope: scope, WorkflowID: id, State: orchestration.Pending, Deadline: scope.Deadline, Configuration: orchestration.Configuration{Requested: orchestration.Request{RequestID: taskID}}})
	}
	if _, _, err := s.CreateWorkflow(context.Background(), run, tasks, 32); err != nil {
		t.Fatal(err)
	}
	return run
}

func TestWorkflowEventsAreCommittedWithRepairAdmission(t *testing.T) {
	s := testStore(t)
	scope, run, _ := seedWorkflowRepair(t, s)
	head := eventHead(t, s, run)
	if head == 0 {
		t.Fatal("workflow writes have no committed events")
	}
	writer, err := s.Get(context.Background(), scope.Owner, "writer")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range eventPage(t, s, run, 0, 200).Events {
		var data struct {
			Type                   string              `json:"type"`
			EntityID               string              `json:"entityId"`
			Revision               int64               `json:"revision"`
			State                  orchestration.State `json:"state"`
			AttemptID              string              `json:"attemptId"`
			AttemptNumber          int64               `json:"attemptNumber"`
			Fence                  int64               `json:"fence"`
			ConfigurationConfirmed bool                `json:"configurationConfirmed"`
			ProcessStopped         bool                `json:"processStopped"`
			RecordedAt             time.Time           `json:"recordedAt"`
		}
		if err := json.Unmarshal(event.Data, &data); err != nil {
			t.Fatal(err)
		}
		if data.Type == "task.update" && data.EntityID == writer.ID && data.State == writer.State {
			found = true
			if data.Revision != writer.Revision || data.AttemptID != writer.Attempt.ID || data.AttemptNumber != writer.Attempt.Number || data.Fence != writer.Attempt.Fence || !data.ConfigurationConfirmed || !data.ProcessStopped || data.RecordedAt.IsZero() {
				t.Fatalf("event lost committed identity or configuration/stop facts: %s", event.Data)
			}
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(event.Data, &fields); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"output", "prompt", "configuration", "sessionId", "workspace", "error"} {
			if _, ok := fields[key]; ok {
				t.Fatalf("event copied private task field %s", key)
			}
		}
	}
	if !found {
		t.Fatal("completed writer has no committed event")
	}
	record, created, err := s.StageWorkflowRepair(context.Background(), scope, run.ID, repairAdmissionRequest(run), 32)
	if err != nil || !created {
		t.Fatalf("stage: %v %v", created, err)
	}
	page := eventPage(t, s, run, 0, 200)
	if int64(len(page.Events)) != page.Head || page.Head != head+4 {
		t.Fatalf("repair must record three tasks and one workflow atomically: %+v head=%d", page, head)
	}
	for _, event := range page.Events[len(page.Events)-4:] {
		var data struct {
			SchemaVersion string `json:"schemaVersion"`
			Generation    int64  `json:"generation"`
		}
		if err := json.Unmarshal(event.Data, &data); err != nil || data.SchemaVersion != "run_event.v1" || data.Generation != 1 || strings.Contains(string(event.Data), "complete failure evidence") {
			t.Fatalf("invalid or unbounded repair facts: %s %v", event.Data, err)
		}
	}
	if _, created, err := s.StageWorkflowRepair(context.Background(), scope, run.ID, record.Request, 32); err != nil || created || eventHead(t, s, run) != page.Head {
		t.Fatalf("duplicate staging created events: %v %v", created, err)
	}
	request := orchestration.WorkflowResumeRequest{RequestID: "resume-event", RepairRequestID: record.Request.RequestID, Generation: 1, ExpectedRevision: run.Revision + 1}
	if _, created, err := s.ResumeWorkflowRepair(context.Background(), scope, run.ID, request); err != nil || !created {
		t.Fatalf("resume: %v %v", created, err)
	}
	resumed := eventPage(t, s, run, page.Head, 200)
	if len(resumed.Events) != 1 || !strings.Contains(string(resumed.Events[0].Data), `"requestId":"resume-event"`) {
		t.Fatalf("resume intent is not correlated: %+v", resumed)
	}
	if _, created, err := s.ResumeWorkflowRepair(context.Background(), scope, run.ID, request); err != nil || created || eventHead(t, s, run) != resumed.Head {
		t.Fatalf("duplicate resume created events: %v %v", created, err)
	}
}

func TestWorkflowEventFailureRollsBackFactsAttemptsAndSequence(t *testing.T) {
	s := testStore(t)
	scope, run, _ := seedWorkflowRepair(t, s)
	head := eventHead(t, s, run)
	before := repairBodies(t, s, allRepairBodies)
	// Fail after projection writes have already fired their event triggers.
	execResumeFixtureSQL(t, s, `CREATE TRIGGER fail_repair_receipt BEFORE INSERT ON workflow_repairs BEGIN SELECT RAISE(ABORT,'receipt fault'); END`)
	if _, created, err := s.StageWorkflowRepair(context.Background(), scope, run.ID, repairAdmissionRequest(run), 32); err == nil || created {
		t.Fatal("receipt fault did not fail admission")
	}
	if eventHead(t, s, run) != head || !reflect.DeepEqual(before, repairBodies(t, s, allRepairBodies)) {
		t.Fatal("failed transaction left events or partial facts")
	}
	execResumeFixtureSQL(t, s, "DROP TRIGGER fail_repair_receipt")
	// A journal fault must also abort an otherwise valid autocommit save.
	execResumeFixtureSQL(t, s, `CREATE TRIGGER fail_event BEFORE INSERT ON run_events BEGIN SELECT RAISE(ABORT,'event fault'); END`)
	run.State, run.Revision = orchestration.Stopping, run.Revision+1
	if err := s.SaveWorkflow(context.Background(), run); err == nil {
		t.Fatal("event failure allowed a projection commit")
	}
	if eventHead(t, s, run) != head || !reflect.DeepEqual(before, repairBodies(t, s, allRepairBodies)) {
		t.Fatal("event failure changed facts")
	}
	execResumeFixtureSQL(t, s, "DROP TRIGGER fail_event")
	if err := s.SaveWorkflow(context.Background(), run); err != nil {
		t.Fatal(err)
	}
	page := eventPage(t, s, run, head, 10)
	if len(page.Events) != 1 || page.Events[0].Seq != head+1 {
		t.Fatalf("rollback consumed sequence: %+v", page)
	}
	if err := s.SaveWorkflow(context.Background(), run); err == nil || eventHead(t, s, run) != head+1 {
		t.Fatal("stale callback created an event")
	}
}

func TestWorkflowEventsPaginationIsolationAndRecovery(t *testing.T) {
	s := testStore(t)
	_, run, _ := seedWorkflowRepair(t, s)
	other := eventFixture(t, s, "other-run", run.Scope.Project)
	if page := eventPage(t, s, other, 0, 10); len(page.Events) != 3 || page.Events[0].Seq != 1 {
		t.Fatalf("streams share a global sequence: %+v", page)
	}
	ctx := context.Background()
	for _, query := range []struct {
		owner, project string
		after          int64
		limit          int
	}{
		{"foreign", run.Scope.Project, 0, 10}, {run.Scope.Owner, "foreign", 0, 10},
		{run.Scope.Owner, run.Scope.Project, -1, 10}, {run.Scope.Owner, run.Scope.Project, 1 << 40, 10},
		{run.Scope.Owner, run.Scope.Project, 0, 0}, {run.Scope.Owner, run.Scope.Project, 0, 201},
	} {
		if _, err := s.WorkflowEvents(ctx, query.owner, query.project, run.ID, query.after, query.limit); err == nil {
			t.Fatalf("invalid read accepted: %+v", query)
		}
	}
	var after int64
	for {
		page := eventPage(t, s, run, after, 2)
		for _, event := range page.Events {
			if event.Seq != after+1 {
				t.Fatal("pagination skipped an event")
			}
			after = event.Seq
		}
		if page.Next != after || (!page.HasMore && page.Head != after) {
			t.Fatalf("invalid page boundary: %+v", page)
		}
		if !page.HasMore {
			break
		}
	}
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	recovered := eventPage(t, s, run, after, 20)
	if len(recovered.Events) != 2 || !strings.Contains(string(recovered.Events[1].Data), `"state":"outcome_unknown"`) {
		t.Fatalf("recovery did not record pending task and run: %+v", recovered)
	}
	if err := s.Recover(ctx); err != nil || eventHead(t, s, run) != recovered.Head {
		t.Fatalf("repeated recovery created fictitious changes: %v", err)
	}
	if _, err := s.WorkflowEvents(ctx, "foreign", run.Scope.Project, run.ID, 0, 10); !errors.Is(err, orchestration.ErrNotFound) {
		t.Fatalf("foreign read: %v", err)
	}
}

func TestWorkflowEventsBoundEncodedBytesAndRejectGaps(t *testing.T) {
	s := testStore(t)
	run := eventFixture(t, s, "bounded", strings.Repeat("界\"\\", 1300))
	for i := 0; i < 40; i++ {
		run.Revision++
		if err := s.SaveWorkflow(context.Background(), run); err != nil {
			t.Fatal(err)
		}
	}
	page := eventPage(t, s, run, 0, 200)
	encoded, err := json.Marshal(page)
	if err != nil || len(encoded) > 256<<10 || !page.HasMore || len(page.Events) == 0 || len(page.Events) >= 43 {
		t.Fatalf("encoded page not bounded: count=%d bytes=%d more=%v err=%v", len(page.Events), len(encoded), page.HasMore, err)
	}
	next := eventPage(t, s, run, page.Next, 200)
	if next.Events[0].Seq != page.Next+1 {
		t.Fatal("byte bound skipped the next full event")
	}
	execResumeFixtureSQL(t, s, "DELETE FROM run_events WHERE run_id='bounded' AND seq=2")
	if _, err := s.WorkflowEvents(context.Background(), run.Scope.Owner, run.Scope.Project, run.ID, 0, 200); err == nil || !strings.Contains(err.Error(), "discontinuous") {
		t.Fatalf("history gap was hidden: %v", err)
	}
}

func TestWorkflowEventsConcurrentStreamsStayContinuous(t *testing.T) {
	s := testStore(t)
	runs := []orchestration.Workflow{eventFixture(t, s, "first-stream", "project"), eventFixture(t, s, "second-stream", "project")}
	var wg sync.WaitGroup
	for _, run := range runs {
		wg.Add(1)
		go func(run orchestration.Workflow) {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				run.Revision++
				if err := s.SaveWorkflow(context.Background(), run); err != nil {
					t.Error(fmt.Errorf("save %s: %w", run.ID, err))
					return
				}
			}
		}(run)
	}
	wg.Wait()
	for _, run := range runs {
		page := eventPage(t, s, run, 0, 200)
		if len(page.Events) != 13 || page.Head != 13 || page.Next != 13 {
			t.Fatalf("concurrent stream lost continuity: %+v", page)
		}
	}
}
