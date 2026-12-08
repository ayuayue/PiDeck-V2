//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"example.com/pideck/internal/orchestration"
)

// Legacy fixtures must remove the newer journal and its write hooks before
// pretending to be an older database. Production migration never drops them.
func removeWorkflowEventFixture(t *testing.T, s *Store) {
	t.Helper()
	for _, table := range []string{"tasks", "workflows"} {
		for _, op := range []string{"INSERT", "UPDATE"} {
			execResumeFixtureSQL(t, s, "DROP TRIGGER run_events_"+table+"_"+op)
		}
	}
	execResumeFixtureSQL(t, s, "DROP TABLE run_events")
	execResumeFixtureSQL(t, s, "DROP TABLE workflow_history")
}

func TestWorkflowEventsVersionEightMigrationKeepsOriginalEvidence(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "events.sqlite")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if s != nil {
			s.Close()
		}
	}()
	scope, run, _ := seedWorkflowRepair(t, s)
	if _, _, err := s.StageWorkflowRepair(ctx, scope, run.ID, repairAdmissionRequest(run), 32); err != nil {
		t.Fatal(err)
	}
	removeWorkflowEventFixture(t, s)
	for _, table := range []string{"tasks", "task_attempts", "workflows", "workflow_repairs"} {
		rows := repairBodies(t, s, "SELECT body FROM "+table)
		for _, raw := range rows {
			unknown := append([]byte(`{"unknownEventEvidence":{"keep":true},`), raw[1:]...)
			if _, err := s.db.Exec("UPDATE "+table+" SET body=? WHERE body=?", unknown, raw); err != nil {
				t.Fatal(err)
			}
		}
	}
	before := repairBodies(t, s, allRepairBodies)
	execResumeFixtureSQL(t, s, "PRAGMA user_version=8")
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
	if !reflect.DeepEqual(before, repairBodies(t, s, allRepairBodies)) {
		t.Fatal("migration rewrote old raw evidence")
	}
	page := eventPage(t, s, run, 0, 20)
	if page.Head != 0 || page.Next != 0 || len(page.Events) != 0 || page.HasMore {
		t.Fatalf("migration invented historical events: %+v", page)
	}
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	page = eventPage(t, s, run, 0, 20)
	if page.Head != 4 || len(page.Events) != 4 {
		t.Fatalf("first post-migration recovery must start at one: %+v", page)
	}
	for _, event := range page.Events {
		var data struct {
			Type  string              `json:"type"`
			State orchestration.State `json:"state"`
		}
		if err := json.Unmarshal(event.Data, &data); err != nil || (data.State != orchestration.Cancelled && data.State != orchestration.Unknown) {
			t.Fatalf("recovery event did not describe the new fact: %s %v", event.Data, err)
		}
	}
	beforeClose := repairBodies(t, s, allRepairBodies)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(beforeClose, repairBodies(t, s, allRepairBodies)) || !reflect.DeepEqual(page, eventPage(t, s, run, 0, 20)) {
		t.Fatal("reopening replayed or rewrote evidence")
	}
}

func TestWorkflowEventsMigrationFailureDoesNotAdvanceVersion(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "failed-events.sqlite")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	_, _, _ = seedWorkflowRepair(t, s)
	before := repairBodies(t, s, allRepairBodies)
	removeWorkflowEventFixture(t, s)
	execResumeFixtureSQL(t, s, "PRAGMA user_version=8")
	// Fail after the event table is created, during trigger installation.
	execResumeFixtureSQL(t, s, `CREATE TRIGGER run_events_tasks_INSERT AFTER INSERT ON tasks BEGIN SELECT 1; END`)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if opened, err := Open(ctx, path); err == nil {
		opened.Close()
		t.Fatal("conflicting event hook did not fail migration")
	}
	db, err := sql.Open("sqlite", filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var version, tables int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 8 {
		t.Fatalf("failed migration advanced version: %d %v", version, err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='run_events'").Scan(&tables); err != nil || tables != 0 {
		t.Fatalf("failed migration left partial schema: %d %v", tables, err)
	}
	if !reflect.DeepEqual(before, repairBodies(t, &Store{db: db}, allRepairBodies)) {
		t.Fatal("failed migration rewrote old evidence")
	}
}
