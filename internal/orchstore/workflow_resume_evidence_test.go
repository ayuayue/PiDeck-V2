//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"example.com/pideck/internal/orchestration"
)

func TestWorkflowResumeActivationRejectsUnboundEvidence(t *testing.T) {
	for _, scenario := range []string{"scope", "input", "configuration", "paths", "old_id", "counters", "reports", "approval", "run_input", "receipt", "expired", "pending_dependency", "dependency_history", "old_candidate", "forged_report", "changed_projection", "extra_history"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			s := testStore(t)
			scope, run, request := stagedResumeFixture(t, s)
			if _, _, err := s.ResumeWorkflowRepair(ctx, scope, run.ID, request); err != nil {
				t.Fatal(err)
			}
			task := nextGenerationTask(t, s, scope, "writer", 1)
			switch scenario {
			case "scope":
				task.Scope.Grant = "other"
			case "input":
				task.InputCommit = strings.Repeat("f", 40)
			case "configuration":
				task.Configuration.Resolved.Model = "other"
			case "paths":
				task.CodePaths = []string{"."}
			case "old_id":
				task.Attempt.ID = "00000000000000000000000000000001"
			case "counters":
				task.Attempt.Number = 2
			case "reports":
				task.Reports = []orchestration.TaskReport{{TaskID: "old", Output: "forged"}}
			case "approval":
				task.CheckApproval = &orchestration.CheckApproval{}
			case "run_input":
				execResumeFixtureSQL(t, s, `UPDATE workflows SET body=json_set(body,'$.baseCommit',?)`, strings.Repeat("f", 40))
			case "receipt":
				execResumeFixtureSQL(t, s, `UPDATE workflows SET body=json_set(body,'$.resume.request.expectedRevision',999)`)
			case "expired":
				execResumeFixtureSQL(t, s, `UPDATE workflows SET body=json_set(body,'$.deadline','2000-01-01T00:00:00Z')`)
			case "changed_projection":
				execResumeFixtureSQL(t, s, `UPDATE tasks SET body=json_set(body,'$.output','unadmitted result') WHERE id='writer'`)
			case "extra_history":
				// Pending summary originally had no admitted execution. Resume and
				// activation must not adopt a forged extra history row.
				execResumeFixtureSQL(t, s, `INSERT INTO task_attempts SELECT 'extra',task_id,owner,2,2,revision,state,admitted_at,body FROM task_attempts WHERE task_id='writer'`)
			default:
				task = nextGenerationTask(t, s, scope, "reviewer", 2)
				if scenario == "pending_dependency" {
					break
				}
				writer := nextGenerationTask(t, s, scope, "writer", 1)
				writer, err := s.ActivateTask(ctx, writer, 4)
				if err != nil {
					t.Fatal(err)
				}
				writer.State, writer.Stopped, writer.Revision = orchestration.Completed, true, writer.Revision+1
				writer.BaseCommit = run.BaseCommit
				writer.Configuration.Confirmed, writer.Configuration.Effective = true, &writer.Configuration.Resolved
				writer.Artifact = &orchestration.CodeArtifact{ID: "writer", TaskID: "writer", InputCommit: workflowBase, InputTree: workflowBase, Commit: strings.Repeat("d", 40), OutputTree: strings.Repeat("e", 40), Paths: []string{"src/main.go"}, CandidateOnly: true, StopEvidence: orchestration.CandidateStopEvidence}
				if err := s.Save(ctx, writer); err != nil {
					t.Fatal(err)
				}
				task.InputArtifact, task.InputCommit = writer.Artifact, writer.Artifact.Commit
				task.Reports = []orchestration.TaskReport{{TaskID: writer.ID, Revision: writer.Revision, State: writer.State, Output: writer.Output, OutputBytes: len(writer.Output), Truncated: len(writer.Output) > 16<<10}}
				switch scenario {
				case "dependency_history":
					execResumeFixtureSQL(t, s, `UPDATE task_attempts SET body=json_set(body,'$.output','changed history') WHERE number=2`)
				case "old_candidate":
					task.InputArtifact.Commit = strings.Repeat("b", 40)
					task.InputCommit = task.InputArtifact.Commit
				case "forged_report":
					task.Reports[0].Output = "uncommitted report"
				}
			}
			before := repairBodies(t, s, allRepairBodies)
			if _, err := s.ActivateTask(ctx, task, 4); !errors.Is(err, orchestration.ErrConflict) {
				t.Fatalf("unsafe activation accepted: %v", err)
			}
			if !reflect.DeepEqual(before, repairBodies(t, s, allRepairBodies)) {
				t.Fatal("rejected activation wrote partial evidence")
			}
		})
	}
}

func execResumeFixtureSQL(t *testing.T, s *Store, statement string, args ...any) {
	t.Helper()
	if _, err := s.db.Exec(statement, args...); err != nil {
		t.Fatal(err)
	}
}

func TestWorkflowResumeVersionSevenMigrationKeepsPausedEvidence(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.sqlite")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	_, staged, _ := stagedResumeFixture(t, s)
	for _, table := range []string{"tasks", "task_attempts", "workflows", "workflow_repairs"} {
		execResumeFixtureSQL(t, s, "UPDATE "+table+` SET body=CAST('{"unknownEvidence":true, ' || substr(CAST(body AS TEXT),2) AS BLOB)`)
	}
	before := repairBodies(t, s, allRepairBodies)
	removeWorkflowEventFixture(t, s)
	execResumeFixtureSQL(t, s, "PRAGMA user_version=7")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 10 {
		t.Fatalf("compatibility version=%d: %v", version, err)
	}
	if !reflect.DeepEqual(before, repairBodies(t, s, allRepairBodies)) {
		t.Fatal("version gate rewrote staged history or invented permission")
	}
	var raw []byte
	if err := s.db.QueryRow("SELECT body FROM workflows WHERE id=?", staged.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var run orchestration.Workflow
	if err := json.Unmarshal(raw, &run); err != nil || run.Resume != nil || run.State != orchestration.RepairPending {
		t.Fatalf("migration resumed a paused generation: %+v %v", run, err)
	}
}
