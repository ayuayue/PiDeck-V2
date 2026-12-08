//go:build !js && !android && !ios

package orchstore

import (
	"bytes"
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"example.com/pideck/internal/orchestration"
)

func TestRetryAdmissionCrashPreservesBothAttemptsWithoutReplay(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.sqlite")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	previous := failedRetryTask(t, s)
	request := retryRequest(previous)
	admitted, created, err := s.RetryTask(ctx, "parent", previous.ID, request, 4, 32)
	if err != nil || !created {
		t.Fatalf("admission failed: %v %v", created, err)
	}
	// Simulate loss of the host between durable admission and executor launch.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	history, err := s.Attempts(ctx, "parent", previous.ID, 0, 10)
	if err != nil || len(history) != 2 || !reflect.DeepEqual(history[0].Task, previous) || history[1].Task.State != orchestration.Unknown || history[1].Task.Stopped || *history[1].Task.Attempt != *admitted.Attempt {
		t.Fatalf("recovery rewrote old evidence or lost new uncertainty: %+v %v", history, err)
	}
	duplicate, created, err := s.RetryTask(ctx, "parent", previous.ID, request, 4, 32)
	if err != nil || created || !reflect.DeepEqual(duplicate, history[1].Task) {
		t.Fatalf("retry request replayed after recovery: %+v %v %v", duplicate, created, err)
	}
	newRequest := retryRequest(history[1].Task)
	newRequest.RequestID = "retry-after-restart"
	if _, created, err := s.RetryTask(ctx, "parent", previous.ID, newRequest, 4, 32); err == nil || created {
		t.Fatalf("unknown execution retried: %v %v", created, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	after, err := s.Attempts(ctx, "parent", previous.ID, 0, 10)
	if err != nil || !reflect.DeepEqual(history, after) {
		t.Fatalf("restart lost durable evidence: %+v %v", after, err)
	}
}

func TestRetryMigrationPreservesVersionFiveEvidence(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.sqlite")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	task := failedRetryTask(t, s)
	var before []byte
	if err := s.db.QueryRow("SELECT body FROM tasks WHERE id=?", task.ID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	before = append([]byte(`{"unknownEvidence":{"keep":true}, `), before[1:]...)
	for _, table := range []string{"tasks", "task_attempts"} {
		if _, err := s.db.Exec("UPDATE "+table+" SET body=?", before); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec("DROP INDEX task_attempts_retry_request"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("DROP TABLE workflow_repairs"); err != nil {
		t.Fatal(err)
	}
	removeWorkflowEventFixture(t, s)
	if _, err := s.db.Exec("PRAGMA user_version=5"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 10 {
		t.Fatalf("retry compatibility gate was not installed: %d %v", version, err)
	}
	for _, table := range []string{"tasks", "task_attempts"} {
		var after []byte
		if err := s.db.QueryRow("SELECT body FROM " + table).Scan(&after); err != nil || !bytes.Equal(before, after) {
			t.Fatalf("migration rewrote %s: %s %v", table, after, err)
		}
	}
	if history, err := s.Attempts(ctx, "parent", task.ID, 0, 10); err != nil || len(history) != 1 || history[0].Task.Retry != nil {
		t.Fatalf("migration invented retry evidence: %+v %v", history, err)
	}
}

func TestRetryMigrationFailureRollsBackAndOpenRefusesDamagedHistory(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.sqlite")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	failedRetryTask(t, s)
	for _, statement := range []string{
		"DROP INDEX task_attempts_retry_request",
		"DROP TABLE workflow_repairs",
		"PRAGMA user_version=5",
		`UPDATE task_attempts SET body='{damaged evidence'`,
	} {
		if _, err := s.db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrateWorkflows(ctx, s.db); err == nil {
		t.Fatal("migration accepted damaged history")
	}
	var version, indexes int
	var raw []byte
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 5 {
		t.Fatalf("failed migration advanced version: %d %v", version, err)
	}
	if err := s.db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name='task_attempts_retry_request'").Scan(&indexes); err != nil || indexes != 0 {
		t.Fatalf("failed migration left partial index: %d %v", indexes, err)
	}
	if err := s.db.QueryRow("SELECT body FROM task_attempts").Scan(&raw); err != nil || string(raw) != "{damaged evidence" {
		t.Fatalf("failed migration discarded damaged evidence: %s %v", raw, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if reopened, err := Open(ctx, path); err == nil {
		reopened.Close()
		t.Fatal("open ignored failed migration")
	}
}
