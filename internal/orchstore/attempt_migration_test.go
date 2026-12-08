//go:build !js && !android && !ios

package orchstore

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"example.com/pideck/internal/orchestration"
)

func TestAttemptHistoryUpgradePreservesLegacyEvidence(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.sqlite")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	bodies := map[string][]byte{}
	for _, state := range []orchestration.State{orchestration.Completed, orchestration.Unknown, orchestration.Queued} {
		scope := testScope()
		config, err := orchestration.Resolve(scope, testRequest(string(state)), nil, orchestration.Selection{})
		if err != nil {
			t.Fatal(err)
		}
		task := orchestration.Task{ID: string(state), Scope: scope, Revision: 1, State: state, Configuration: config,
			Hash: orchestration.RequestHash(scope, config), Deadline: scope.Deadline, Output: "legacy evidence", Stopped: state == orchestration.Completed}
		if _, _, err := s.Create(ctx, task, 4, 32); err != nil {
			t.Fatal(err)
		}
		var raw []byte
		if err := s.db.QueryRow("SELECT body FROM tasks WHERE id=?", task.ID).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		bodies[task.ID] = raw
	}
	if _, err := s.db.Exec("DROP TABLE task_attempts"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("DROP TABLE workflow_repairs"); err != nil {
		t.Fatal(err)
	}
	removeWorkflowEventFixture(t, s)
	if _, err := s.db.Exec("PRAGMA user_version=3"); err != nil {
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
		t.Fatalf("version=%d err=%v", version, err)
	}
	for id, before := range bodies {
		var after []byte
		if err := s.db.QueryRow("SELECT body FROM tasks WHERE id=?", id).Scan(&after); err != nil || !bytes.Equal(before, after) {
			t.Fatalf("upgrade rewrote legacy evidence for %s: %v", id, err)
		}
	}
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	for id := range bodies {
		task, err := s.Get(ctx, "parent", id)
		if err != nil || task.Attempt != nil || (id == "queued" && (task.State != orchestration.Unknown || task.Stopped)) {
			t.Fatalf("legacy execution identity was fabricated or replayed: %+v %v", task, err)
		}
		history, err := s.Attempts(ctx, "parent", id, 0, 10)
		if err != nil || len(history) != 0 {
			t.Fatalf("legacy task acquired a fabricated attempt: %+v %v", history, err)
		}
	}
}

func TestAttemptMigrationRejectsCorruptDatabaseWithoutReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.sqlite")
	original := []byte("invalid orchestration database")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if s, err := Open(context.Background(), path); err == nil {
		s.Close()
		t.Fatal("corrupt database was accepted")
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, original) {
		t.Fatalf("corrupt database was replaced: %q %v", got, err)
	}
}
