//go:build !js && !android && !ios

package orchstore

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"example.com/pideck/internal/orchestration"
)

func TestAttemptHistoryMigrationCopiesExistingIdentityWithoutRewritingEvidence(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.sqlite")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	bodies := map[string][]byte{}
	// Cross the migration page boundary without loading all history at once.
	for i := 0; i < 105; i++ {
		task := historyTask(t, orchestration.Completed)
		task.ID, task.Scope.Grant = fmt.Sprintf("task-%03d", i), fmt.Sprintf("grant-%03d", i)
		task.Attempt.ID = fmt.Sprintf("%032x", i+1)
		task.Hash = orchestration.RequestHash(task.Scope, task.Configuration)
		task.Stopped, task.Output = true, "historical report"
		if i == 104 {
			task.State, task.Stopped = orchestration.Running, false
		}
		raw, err := json.Marshal(task)
		if err != nil {
			t.Fatal(err)
		}
		raw = append([]byte("{\"unknownEvidence\":{\"preserve\":true}, "), raw[1:]...)
		_, err = s.db.Exec(`INSERT INTO tasks(id,owner,grant_id,request_id,hash,revision,state,body) VALUES(?,?,?,?,?,?,?,?)`,
			task.ID, task.Scope.Owner, task.Scope.Grant, task.Configuration.Requested.RequestID, task.Hash, task.Revision, task.State, raw)
		if err != nil {
			t.Fatal(err)
		}
		bodies[task.ID] = raw
	}
	if _, err = s.db.Exec("DROP TABLE task_attempts"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec("DROP TABLE workflow_repairs"); err != nil {
		t.Fatal(err)
	}
	removeWorkflowEventFixture(t, s)
	if _, err = s.db.Exec("PRAGMA user_version=4"); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	for id, before := range bodies {
		var taskRaw, attemptRaw []byte
		if err := s.db.QueryRow("SELECT body FROM tasks WHERE id=?", id).Scan(&taskRaw); err != nil {
			t.Fatal(err)
		}
		if err := s.db.QueryRow("SELECT body FROM task_attempts WHERE task_id=?", id).Scan(&attemptRaw); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before, taskRaw) || !bytes.Equal(before, attemptRaw) {
			t.Fatalf("migration rewrote task/attempt evidence: %s", id)
		}
		history, err := s.Attempts(ctx, "parent", id, 0, 1)
		if err != nil || len(history) != 1 || history[0].AdmittedAt != nil {
			t.Fatalf("migration fabricated attempt admission time: %+v %v", history, err)
		}
	}
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	history, err := s.Attempts(ctx, "parent", "task-104", 0, 1)
	if err != nil || len(history) != 1 || history[0].Task.State != orchestration.Unknown || history[0].Task.Stopped || history[0].AdmittedAt != nil {
		t.Fatalf("migrated active attempt lost recovery evidence: %+v %v", history, err)
	}
	// Opening version 5 again must neither backfill nor rewrite history.
	if _, err := s.db.Exec("DELETE FROM task_attempts WHERE task_id='task-000'"); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if history, err := s.Attempts(ctx, "parent", "task-000", 0, 1); err != nil || len(history) != 0 {
		t.Fatalf("ordinary reopen silently recreated missing history: %+v %v", history, err)
	}
}

func TestAttemptHistoryMigrationFailurePreservesVersionAndOriginalRows(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.sqlite")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	task := historyTask(t, orchestration.Unknown)
	if _, _, err := s.Create(ctx, task, 4, 32); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE tasks SET body=json_set(body,'$.attempt.fence',0) WHERE id=?`, task.ID); err != nil {
		t.Fatal(err)
	}
	var before []byte
	if err := s.db.QueryRow("SELECT body FROM tasks WHERE id=?", task.ID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("DROP TABLE task_attempts"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("DROP TABLE workflow_repairs"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("PRAGMA user_version=4"); err != nil {
		t.Fatal(err)
	}
	if err := migrateWorkflows(ctx, s.db); err == nil {
		t.Fatal("migration accepted invalid historical execution identity")
	}
	var version, tables int
	var after []byte
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 4 {
		t.Fatalf("failed migration advanced schema: %d %v", version, err)
	}
	if err := s.db.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='task_attempts'").Scan(&tables); err != nil || tables != 0 {
		t.Fatalf("failed migration retained partial history: %d %v", tables, err)
	}
	if err := s.db.QueryRow("SELECT body FROM tasks WHERE id=?", task.ID).Scan(&after); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("failed migration changed original evidence: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if reopened, err := Open(ctx, path); err == nil {
		reopened.Close()
		t.Fatal("open ignored failed attempt migration")
	}
}
