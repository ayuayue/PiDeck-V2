//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"example.com/pideck/internal/orchestration"
)

func TestWorkflowHistoryIdentityIsPersisted(t *testing.T) {
	s := testStore(t)
	var host, history string
	if err := s.db.QueryRowContext(context.Background(), "SELECT host_id,history_generation FROM workflow_history WHERE singleton=1").Scan(&host, &history); err != nil {
		t.Fatal(err)
	}
	if len(host) != 32 || len(history) != 32 || host == history {
		t.Fatalf("invalid history identity: host=%q history=%q", host, history)
	}
}

func cursorPage(t *testing.T, s *Store, run orchestration.Workflow, cursor string, limit int) WorkflowEventCursorPage {
	t.Helper()
	page, err := s.WorkflowEventsSince(context.Background(), run.Scope.Owner, run.Scope.Project, run.ID, cursor, limit)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func TestWorkflowEventCursorSurvivesRestartAndConcurrentAppend(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "cursor.sqlite")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	run := eventFixture(t, s, "cursor-run", "project")
	before := repairBodies(t, s, allRepairBodies)
	first := cursorPage(t, s, run, "", 1)
	if first.SchemaVersion != "workflow_events.v1" || first.ProjectionVersion != 1 || first.Next != 1 || first.Head != 3 || !first.HasMore || len(first.Events) != 1 {
		t.Fatalf("invalid first page: %+v", first)
	}
	if repeated := cursorPage(t, s, run, "", 1); !reflect.DeepEqual(first, repeated) || !reflect.DeepEqual(before, repairBodies(t, s, allRepairBodies)) || eventHead(t, s, run) != 3 {
		t.Fatal("passive query rewrote evidence or cursor")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if reopened := cursorPage(t, s, run, "", 1); !reflect.DeepEqual(first, reopened) {
		t.Fatal("ordinary reopen rotated history or changed the page")
	}
	// New commits may advance authoritative head while a reader catches up.
	run.Revision++
	if err := s.SaveWorkflow(ctx, run); err != nil {
		t.Fatal(err)
	}
	last := first
	for seq := int64(2); seq <= 4; seq++ {
		last = cursorPage(t, s, run, last.NextCursor, 1)
		if last.Next != seq || last.Events[0].Seq != seq || last.Head != 4 || last.HostID != first.HostID || last.HistoryGeneration != first.HistoryGeneration || last.HasMore != (seq < 4) {
			t.Fatalf("lost continuous continuation: %+v", last)
		}
	}
	empty := cursorPage(t, s, run, last.NextCursor, 1)
	if len(empty.Events) != 0 || empty.NextCursor != last.NextCursor || empty.HasMore {
		t.Fatalf("empty tail advanced cursor: %+v", empty)
	}
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	recovered := cursorPage(t, s, run, last.NextCursor, 200)
	if len(recovered.Events) == 0 || recovered.HostID != first.HostID || recovered.HistoryGeneration != first.HistoryGeneration || recovered.Events[0].Seq != 5 {
		t.Fatal("ordinary recovery invalidated the old stream")
	}
	// A migrated run may have no pre-upgrade journal. Its zero checkpoint can
	// continue from the first actual new commit without inventing old events.
	run = eventFixture(t, s, "legacy-zero-run", "project")
	if _, err := s.db.Exec("DELETE FROM run_events WHERE owner=? AND run_id=?", run.Scope.Owner, run.ID); err != nil {
		t.Fatal(err)
	}
	zero := cursorPage(t, s, run, "", 20)
	if zero.Head != 0 || zero.Next != 0 || len(zero.Events) != 0 || zero.HasMore {
		t.Fatalf("empty legacy stream invented history: %+v", zero)
	}
	run.Revision++
	if err := s.SaveWorkflow(ctx, run); err != nil {
		t.Fatal(err)
	}
	continued := cursorPage(t, s, run, zero.NextCursor, 20)
	if continued.Head != 1 || continued.Next != 1 || len(continued.Events) != 1 || continued.Events[0].Seq != 1 {
		t.Fatalf("zero checkpoint lost the first commit: %+v", continued)
	}
}

func TestWorkflowEventCursorRejectsForeignOrInvalidContinuation(t *testing.T) {
	s := testStore(t)
	run := eventFixture(t, s, "cursor-run", "project")
	page := cursorPage(t, s, run, "", 1)
	other := eventFixture(t, s, "other-run", "project")
	for _, read := range []struct{ owner, project, id string }{
		{"foreign", run.Scope.Project, run.ID}, {run.Scope.Owner, "foreign", run.ID}, {run.Scope.Owner, run.Scope.Project, other.ID},
	} {
		if _, err := s.WorkflowEventsSince(context.Background(), read.owner, read.project, read.id, page.NextCursor, 20); err == nil {
			t.Fatalf("foreign cursor accepted: %+v", read)
		}
	}
	var original workflowEventCursor
	if err := decodeWorkflowEventCursor(page.NextCursor, &original); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*workflowEventCursor){
		"version":    func(c *workflowEventCursor) { c.Version++ },
		"host":       func(c *workflowEventCursor) { c.Host = strings.Repeat("0", 32) },
		"history":    func(c *workflowEventCursor) { c.History = strings.Repeat("0", 32) },
		"projection": func(c *workflowEventCursor) { c.Projection++ },
		"scope":      func(c *workflowEventCursor) { c.Scope = "foreign" },
		"negative":   func(c *workflowEventCursor) { c.After = -1 },
		"ahead":      func(c *workflowEventCursor) { c.After, c.Head = 100, 100 },
		"anchor":     func(c *workflowEventCursor) { c.Anchor = strings.Repeat("0", 64) },
	} {
		t.Run(name, func(t *testing.T) {
			changed := original
			change(&changed)
			raw, _ := json.Marshal(changed)
			_, err := s.WorkflowEventsSince(context.Background(), run.Scope.Owner, run.Scope.Project, run.ID, base64.RawURLEncoding.EncodeToString(raw), 20)
			if !errors.Is(err, ErrWorkflowSnapshotRequired) {
				t.Fatalf("invalid continuation did not require snapshot: %v", err)
			}
		})
	}
	for _, token := range []string{"%", strings.Repeat("x", 2049), base64.RawURLEncoding.EncodeToString([]byte(`{"version":1,"unknown":true}`)), base64.RawURLEncoding.EncodeToString([]byte(`{} {}`))} {
		if _, err := s.WorkflowEventsSince(context.Background(), run.Scope.Owner, run.Scope.Project, run.ID, token, 20); !errors.Is(err, ErrWorkflowSnapshotRequired) {
			t.Fatalf("malformed token accepted: %v", err)
		}
	}
	for _, limit := range []int{0, 201} {
		if _, err := s.WorkflowEventsSince(context.Background(), run.Scope.Owner, run.Scope.Project, run.ID, "", limit); err == nil {
			t.Fatal("invalid page size accepted")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if result, err := s.WorkflowEventsSince(ctx, run.Scope.Owner, run.Scope.Project, run.ID, page.NextCursor, 20); !errors.Is(err, context.Canceled) || result.NextCursor != "" {
		t.Fatalf("cancelled query published cursor: %+v %v", result, err)
	}
}

func TestWorkflowEventCursorDetectsHistoryReplacement(t *testing.T) {
	for _, scenario := range []string{"shorter_head", "changed_checkpoint", "rotated_history", "gap", "other_host"} {
		t.Run(scenario, func(t *testing.T) {
			s := testStore(t)
			run := eventFixture(t, s, "cursor-run", "project")
			page := cursorPage(t, s, run, "", 1)
			switch scenario {
			case "shorter_head":
				execResumeFixtureSQL(t, s, "DELETE FROM run_events WHERE seq=3")
			case "changed_checkpoint":
				execResumeFixtureSQL(t, s, `UPDATE run_events SET body=json_set(body,'$.revision',999) WHERE seq=3`)
			case "rotated_history":
				execResumeFixtureSQL(t, s, `UPDATE workflow_history SET history_generation='00000000000000000000000000000000'`)
			case "gap":
				execResumeFixtureSQL(t, s, "DELETE FROM run_events WHERE seq=2")
			case "other_host":
				s = testStore(t)
				run = eventFixture(t, s, "cursor-run", "project")
			}
			if result, err := s.WorkflowEventsSince(context.Background(), run.Scope.Owner, run.Scope.Project, run.ID, page.NextCursor, 20); !errors.Is(err, ErrWorkflowSnapshotRequired) || result.NextCursor != "" {
				t.Fatalf("replaced history looked synchronized: %+v %v", result, err)
			}
		})
	}
}

func TestWorkflowEventCursorBoundsTheWholeEncodedPage(t *testing.T) {
	s := testStore(t)
	run := eventFixture(t, s, "bounded-cursor", strings.Repeat("界\"\\", 1300))
	for i := 0; i < 40; i++ {
		run.Revision++
		if err := s.SaveWorkflow(context.Background(), run); err != nil {
			t.Fatal(err)
		}
	}
	page := cursorPage(t, s, run, "", 200)
	raw, err := json.Marshal(page)
	if err != nil || len(raw) > 256<<10 || !page.HasMore || len(page.Events) == 0 || len(page.NextCursor) > 2048 {
		t.Fatalf("unbounded page: count=%d bytes=%d err=%v", len(page.Events), len(raw), err)
	}
	next := cursorPage(t, s, run, page.NextCursor, 200)
	if next.Events[0].Seq != page.Next+1 {
		t.Fatal("byte bound skipped a complete event")
	}
}
