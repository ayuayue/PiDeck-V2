//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"example.com/pideck/internal/orchestration"
)

func TestWorkflowSnapshotStartsAtCommittedHead(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	e, err := orchestration.New(ctx, s, testExecutor(func(context.Context, orchestration.Task, func(orchestration.Preparation) error) orchestration.Result {
		t.Error("snapshot started an executor")
		return orchestration.Result{Stopped: true}
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer closeEngine(t, e)
	run := eventFixture(t, s, "snapshot-run", "project")
	before := repairBodies(t, s, allRepairBodies+" UNION ALL SELECT body FROM run_events")
	got, err := e.WorkflowSnapshot(ctx, run.Scope.Owner, run.Scope.Project, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.LastSeq != 3 || got.Run.ID != run.ID || got.Run.Revision != run.Revision || len(got.Tasks) != 2 || got.SchemaVersion != "workflow_snapshot.v1" {
		t.Fatalf("incomplete snapshot: %+v", got)
	}
	for i, node := range run.Nodes {
		if got.Tasks[i].ID != node.TaskID || got.Tasks[i].State != orchestration.Pending || got.Tasks[i].Attempt != nil {
			t.Fatalf("snapshot borrowed another node's task or invented an attempt: %+v", got.Tasks[i])
		}
	}
	page := cursorPage(t, s, run, got.NextCursor, 20)
	if page.Next != got.LastSeq || len(page.Events) != 0 || page.HostID != got.HostID || page.HistoryGeneration != got.HistoryGeneration || page.ProjectionVersion != got.ProjectionVersion {
		t.Fatal("snapshot cursor replays the baseline or has another history")
	}
	if repeated, err := e.WorkflowSnapshot(ctx, run.Scope.Owner, run.Scope.Project, run.ID); err != nil || !reflect.DeepEqual(repeated, got) || !reflect.DeepEqual(before, repairBodies(t, s, allRepairBodies+" UNION ALL SELECT body FROM run_events")) {
		t.Fatalf("passive snapshot changed evidence or checkpoint: %v", err)
	}
	run.Revision++
	if err := s.SaveWorkflow(ctx, run); err != nil {
		t.Fatal(err)
	}
	page = cursorPage(t, s, run, got.NextCursor, 20)
	if len(page.Events) != 1 || page.Events[0].Seq != got.LastSeq+1 {
		t.Fatal("snapshot lost the next committed event")
	}
	for _, scope := range []struct{ owner, project, id string }{
		{"foreign", run.Scope.Project, run.ID}, {run.Scope.Owner, "foreign", run.ID}, {run.Scope.Owner, run.Scope.Project, "missing"},
	} {
		if result, err := e.WorkflowSnapshot(ctx, scope.owner, scope.project, scope.id); !errors.Is(err, orchestration.ErrNotFound) || result.NextCursor != "" {
			t.Fatalf("foreign query returned snapshot: %+v %v", result, err)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if result, err := e.WorkflowSnapshot(cancelled, run.Scope.Owner, run.Scope.Project, run.ID); !errors.Is(err, context.Canceled) || result.NextCursor != "" {
		t.Fatalf("cancelled query returned cursor: %+v %v", result, err)
	}
}

func TestWorkflowSnapshotForLegacyRunWithoutEvents(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	run := eventFixture(t, s, "legacy-run", "project")
	// A migrated run has projections but no fabricated pre-upgrade events.
	execResumeFixtureSQL(t, s, "DELETE FROM run_events")
	before := repairBodies(t, s, allRepairBodies)
	got, err := s.WorkflowSnapshot(ctx, run.Scope.Owner, run.Scope.Project, run.ID)
	if err != nil || got.LastSeq != 0 || got.NextCursor == "" || len(got.Tasks) != len(run.Nodes) {
		t.Fatalf("legacy baseline: %+v %v", got, err)
	}
	if eventHead(t, s, run) != 0 || !reflect.DeepEqual(before, repairBodies(t, s, allRepairBodies)) {
		t.Fatal("snapshot fabricated legacy facts")
	}
	run.Revision++
	if err := s.SaveWorkflow(ctx, run); err != nil {
		t.Fatal(err)
	}
	page := cursorPage(t, s, run, got.NextCursor, 20)
	if len(page.Events) != 1 || page.Events[0].Seq != 1 {
		t.Fatal("legacy baseline lost its first real event")
	}
}

func TestWorkflowSnapshotSharesReadTransactionAcrossRepairCommit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "snapshot.sqlite")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	scope, run, _ := seedWorkflowRepair(t, s)
	oldHead := eventHead(t, s, run)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	var revision int64
	// Pin the reader's SQLite snapshot before an independent WAL writer commits
	// all three task projections and the run in one real repair transaction.
	if err := tx.QueryRowContext(ctx, "SELECT revision FROM workflows WHERE id=?", run.ID).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	writerDB, err := sql.Open("sqlite", filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	defer writerDB.Close()
	writer := &Store{db: writerDB}
	if _, created, err := writer.StageWorkflowRepair(ctx, scope, run.ID, repairAdmissionRequest(run), 32); err != nil || !created {
		t.Fatalf("concurrent repair commit: %v", err)
	}
	old, err := workflowSnapshot(ctx, tx, scope.Owner, scope.Project, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if old.Run.Generation != 0 || old.Run.Revision != revision || old.LastSeq != oldHead {
		t.Fatalf("new cursor paired with old projection: %+v", old)
	}
	for _, task := range old.Tasks {
		if task.Generation != 0 {
			t.Fatal("snapshot mixed repair generations")
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	current, err := s.WorkflowSnapshot(ctx, scope.Owner, scope.Project, run.ID)
	if err != nil || current.Run.Generation != 1 || current.Run.Revision != revision+1 || current.LastSeq != oldHead+4 {
		t.Fatalf("new snapshot missed the repair transaction: %+v %v", current, err)
	}
	for _, task := range current.Tasks {
		if task.Generation != 1 || task.Attempt != nil || task.State != orchestration.Pending || task.ConfigurationConfirmed || task.Stopped {
			t.Fatalf("new snapshot retained old execution facts: %+v", task)
		}
	}
	page := cursorPage(t, s, run, old.NextCursor, 20)
	if len(page.Events) != 4 || page.Events[0].Seq != oldHead+1 || page.Next != current.LastSeq {
		t.Fatal("atomic snapshot skipped a concurrent transaction")
	}
}

func TestWorkflowSnapshotOmitsLargePrivateInputsAndRetainsAttemptFacts(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	scope, run, _ := seedWorkflowRepair(t, s)
	var tasks []orchestration.Task
	for _, node := range run.Nodes {
		task, err := s.Get(ctx, scope.Owner, node.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		tasks = append(tasks, task)
	}
	private := strings.Repeat("private-prompt-output-config-value", 40000)
	if _, err := s.db.ExecContext(ctx, `UPDATE tasks SET body=json_set(body,'$.output',?,'$.error',?,'$.configuration.requested.prompt',?,'$.configuration.resolved.model',?) WHERE id='writer'`, private, private, private, private); err != nil {
		t.Fatal(err)
	}
	before := repairBodies(t, s, allRepairBodies+" UNION ALL SELECT body FROM run_events")
	got, err := s.WorkflowSnapshot(ctx, scope.Owner, scope.Project, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(got)
	if err != nil || len(raw) > 256<<10 || strings.Contains(string(raw), "private-") || strings.Contains(string(raw), "request_changes") {
		t.Fatalf("summary leaked inputs or full results: bytes=%d err=%v", len(raw), err)
	}
	for i, task := range tasks {
		projection := got.Tasks[i]
		if projection.ID != task.ID || projection.Revision != task.Revision || projection.State != task.State || !reflect.DeepEqual(projection.Attempt, task.Attempt) || projection.ConfigurationConfirmed != task.Configuration.Confirmed || projection.Stopped != task.Stopped {
			t.Fatalf("summary changed execution facts: %+v, want %+v", projection, task)
		}
	}
	if !reflect.DeepEqual(before, repairBodies(t, s, allRepairBodies+" UNION ALL SELECT body FROM run_events")) {
		t.Fatal("snapshot rewrote historical evidence")
	}
}

func TestWorkflowSnapshotRejectsIncompleteOrOversizedProjection(t *testing.T) {
	for _, scenario := range []string{"missing_task", "foreign_task", "wrong_generation", "duplicate_node", "too_many_nodes", "oversized_node", "oversized_task", "total_bytes", "encoded_bytes"} {
		t.Run(scenario, func(t *testing.T) {
			s := testStore(t)
			run := eventFixture(t, s, "snapshot-run", "project")
			ctx := context.Background()
			switch scenario {
			case "missing_task":
				execResumeFixtureSQL(t, s, "DELETE FROM tasks WHERE id=(SELECT id FROM tasks ORDER BY id LIMIT 1)")
			case "foreign_task":
				execResumeFixtureSQL(t, s, `UPDATE tasks SET body=json_set(body,'$.scope.project','foreign')`)
			case "wrong_generation":
				execResumeFixtureSQL(t, s, `UPDATE tasks SET body=json_set(body,'$.generation',1)`)
			case "duplicate_node":
				run.Nodes[1].ID = run.Nodes[0].ID
			case "too_many_nodes":
				for len(run.Nodes) < 33 {
					run.Nodes = append(run.Nodes, run.Nodes[0])
				}
			case "oversized_node":
				run.Nodes[0].ID = strings.Repeat("界", 90000)
			default:
				role := strings.Repeat("边界\"\\\n", 16000)
				if scenario == "oversized_task" {
					role = strings.Repeat("界", 90000)
				} else if scenario == "encoded_bytes" {
					role = strings.Repeat("<", 25000)
				}
				if _, err := s.db.ExecContext(ctx, `UPDATE tasks SET body=json_set(body,'$.role',?)`, role); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "duplicate_node" || scenario == "too_many_nodes" || scenario == "oversized_node" {
				run.Revision++
				if err := s.SaveWorkflow(ctx, run); err != nil {
					t.Fatal(err)
				}
			}
			before := eventHead(t, s, run)
			got, err := s.WorkflowSnapshot(ctx, run.Scope.Owner, run.Scope.Project, run.ID)
			if err == nil || got.NextCursor != "" || got.Run.ID != "" || eventHead(t, s, run) != before {
				t.Fatalf("invalid projection returned partial synchronized state: %+v %v", got, err)
			}
		})
	}
}
