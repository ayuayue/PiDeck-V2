//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"
)

func TestWorkflowHistoryVersionNineMigrationKeepsAllEvidence(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "history.sqlite")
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
	// Legacy JSON and the journal are opaque evidence during this migration.
	for _, table := range []string{"tasks", "task_attempts", "workflows", "workflow_repairs", "run_events"} {
		for _, raw := range repairBodies(t, s, "SELECT body FROM "+table) {
			unknown := append([]byte(`{"unknownHistoryEvidence":{"keep":true},`), raw[1:]...)
			if _, err := s.db.Exec("UPDATE "+table+" SET body=? WHERE body=?", unknown, raw); err != nil {
				t.Fatal(err)
			}
		}
	}
	before := repairBodies(t, s, allRepairBodies)
	events := eventPage(t, s, run, 0, 200)
	execResumeFixtureSQL(t, s, "DROP TABLE workflow_history")
	execResumeFixtureSQL(t, s, "PRAGMA user_version=9")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 10 {
		t.Fatalf("migration version=%d err=%v", version, err)
	}
	if !reflect.DeepEqual(before, repairBodies(t, s, allRepairBodies)) || !reflect.DeepEqual(events, eventPage(t, s, run, 0, 200)) {
		t.Fatal("history migration rewrote legacy JSON or events")
	}
	first := cursorPage(t, s, run, "", 200)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, cursorPage(t, s, run, "", 200)) {
		t.Fatal("reopen changed the persisted history identity")
	}
}

func TestWorkflowHistoryMigrationFailurePreservesVersionNine(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "failed-history.sqlite")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	run := eventFixture(t, s, "failed-history", "project")
	before := repairBodies(t, s, allRepairBodies)
	events := eventPage(t, s, run, 0, 200)
	execResumeFixtureSQL(t, s, "DROP TABLE workflow_history")
	execResumeFixtureSQL(t, s, "PRAGMA user_version=9")
	// A conflicting legacy object must not be silently adopted or replaced.
	execResumeFixtureSQL(t, s, "CREATE VIEW workflow_history AS SELECT 'untrusted' AS host_id")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if opened, err := Open(ctx, path); err == nil {
		opened.Close()
		t.Fatal("conflicting history schema was adopted")
	}
	db, err := sql.Open("sqlite", filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 9 {
		t.Fatalf("failed migration advanced version: %d %v", version, err)
	}
	legacy := &Store{db: db}
	if !reflect.DeepEqual(before, repairBodies(t, legacy, allRepairBodies)) || !reflect.DeepEqual(events, eventPage(t, legacy, run, 0, 200)) {
		t.Fatal("failed migration changed evidence")
	}
}

func TestWorkflowHistoryCorruptionNeverRegeneratesIdentity(t *testing.T) {
	for _, scenario := range []string{"missing_row", "missing_table", "invalid_hex"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "corrupt-history.sqlite")
			s, err := Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			run := eventFixture(t, s, "corrupt-history", "project")
			before := repairBodies(t, s, allRepairBodies)
			events := eventPage(t, s, run, 0, 20)
			switch scenario {
			case "missing_row":
				execResumeFixtureSQL(t, s, "DELETE FROM workflow_history")
			case "missing_table":
				execResumeFixtureSQL(t, s, "DROP TABLE workflow_history")
			case "invalid_hex":
				execResumeFixtureSQL(t, s, "UPDATE workflow_history SET host_id='zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz'")
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			if opened, err := Open(ctx, path); err == nil {
				opened.Close()
				t.Fatal("corrupt history was regenerated on ordinary open")
			}
			db, err := sql.Open("sqlite", filepath.ToSlash(path))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			legacy := &Store{db: db}
			if !reflect.DeepEqual(before, repairBodies(t, legacy, allRepairBodies)) || !reflect.DeepEqual(events, eventPage(t, legacy, run, 0, 20)) {
				t.Fatal("failed reopen changed evidence")
			}
		})
	}
}
