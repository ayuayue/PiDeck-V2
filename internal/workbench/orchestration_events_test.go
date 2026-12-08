//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"example.com/pideck/internal/orchestration"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestDelegationMCPWorkflowEventsAreOwnedBoundedAndReadOnly(t *testing.T) {
	a, screen, parent, other, untrusted := orchestrationFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	engine, store, err := a.orchestration.open()
	if err != nil {
		t.Fatal(err)
	}
	scope := orchestration.Scope{Owner: parent.ID, Grant: "past-turn", Project: parent.WS, Deadline: time.Now().Add(time.Hour)}
	run := seedRepairPlanHost(t, ctx, store, scope)
	// More than either page-size limit; all events still come from real commits.
	for range 210 {
		run.Revision++
		if err := store.SaveWorkflow(ctx, run); err != nil {
			t.Fatal(err)
		}
	}
	screen.Post(func() {
		parent.turns.Set([]turn{{ID: "past-turn", Start: time.Now().Add(-2 * time.Hour), Status: chat.Completed}})
	})
	screen.Settle()
	read := func(input delegationWorkflowEventsInput) orchestration.WorkflowEventCursorPage {
		t.Helper()
		result := callRepairMCP(t, a, screen, ctx, parent, "orchestration_workflow_events", input)
		if result.IsError {
			t.Fatalf("historical event query rejected: %+v", result.Content)
		}
		raw, err := json.Marshal(result.StructuredContent)
		if err != nil {
			t.Fatal(err)
		}
		var page orchestration.WorkflowEventCursorPage
		if err := json.Unmarshal(raw, &page); err != nil {
			t.Fatal(err)
		}
		if page.SchemaVersion != "workflow_events.v1" || page.RunID != run.ID || len(page.HostID) != 32 || len(page.HistoryGeneration) != 32 || page.ProjectionVersion != 1 || page.NextCursor == "" || len(raw) > 256<<10 || len(page.Events) > 200 || strings.Contains(string(raw), "完整失败证据") || strings.Contains(string(raw), "must-not-start") {
			t.Fatalf("invalid or unbounded audit page: %s", raw)
		}
		return page
	}
	before := repairStageSnapshot(t, ctx, store, scope.Owner, run)
	var sessions int
	screen.Post(func() { sessions = len(a.byID) })
	screen.Settle()
	first := read(delegationWorkflowEventsInput{ID: run.ID})
	if len(first.Events) != 50 || first.Next != 50 || !first.HasMore {
		t.Fatalf("wrong default pagination: %+v", first)
	}
	if repeated := read(delegationWorkflowEventsInput{ID: run.ID}); !reflect.DeepEqual(first, repeated) {
		t.Fatal("passive query changed history or cursor")
	}
	if full := read(delegationWorkflowEventsInput{ID: run.ID, Limit: 200}); len(full.Events) != 200 || full.Next != 200 || !full.HasMore {
		t.Fatal("maximum page does not retain whole events")
	}
	if repairStageSnapshot(t, ctx, store, scope.Owner, run) != before {
		t.Fatal("reading events changed workflow or attempt evidence")
	}
	// A committed append while the client catches up must not lose a sequence.
	run.Revision++
	if err := store.SaveWorkflow(ctx, run); err != nil {
		t.Fatal(err)
	}
	before = repairStageSnapshot(t, ctx, store, scope.Owner, run)
	last := first
	for last.HasMore {
		page := read(delegationWorkflowEventsInput{ID: run.ID, Cursor: last.NextCursor, Limit: 37})
		if page.HostID != first.HostID || page.HistoryGeneration != first.HistoryGeneration || page.Head != first.Head+1 || page.Next != last.Next+int64(len(page.Events)) || len(page.Events) == 0 {
			t.Fatal("continuation changed identity or lost committed events")
		}
		for i, event := range page.Events {
			if event.Seq != last.Next+int64(i)+1 || !json.Valid(event.Data) {
				t.Fatal("audit page skipped or truncated an event")
			}
		}
		last = page
	}
	if last.Next != first.Head+1 {
		t.Fatal("append was lost during pagination")
	}
	if tail := read(delegationWorkflowEventsInput{ID: run.ID, Cursor: last.NextCursor}); len(tail.Events) != 0 || tail.HasMore || tail.NextCursor != last.NextCursor {
		t.Fatal("empty tail advanced the cursor")
	}
	reject := func(caller *session, input any, snapshotRequired bool) {
		t.Helper()
		result := callRepairMCP(t, a, screen, ctx, caller, "orchestration_workflow_events", input)
		raw, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		if !result.IsError || strings.Contains(string(raw), "nextCursor") || snapshotRequired && !strings.Contains(string(raw), orchestration.ErrWorkflowSnapshotRequired.Error()) {
			t.Fatalf("expected rejection without a new cursor (isError=%v): %.512s", result.IsError, raw)
		}
	}
	input := delegationWorkflowEventsInput{ID: run.ID, Cursor: first.NextCursor}
	reject(other, input, false)
	reject(untrusted, input, false)
	screen.Post(func() { parent.orchestrationID = "managed-task" })
	screen.Settle()
	reject(parent, input, false)
	screen.Post(func() { parent.orchestrationID = ""; parent.Target = target{Kind: targetSSH, Host: "example"} })
	screen.Settle()
	reject(parent, input, false)
	screen.Post(func() {
		parent.Target = localTarget
		a.trustProject(a.workspaceOf(untrusted.WS))
		parent.WS = untrusted.WS
	})
	screen.Settle()
	reject(parent, input, false)
	screen.Post(func() { parent.WS = scope.Project })
	screen.Settle()
	for _, in := range []any{
		delegationWorkflowEventsInput{ID: "missing"},
		delegationWorkflowEventsInput{ID: run.ID, Limit: -1},
		delegationWorkflowEventsInput{ID: run.ID, Limit: 201},
		map[string]any{"id": run.ID, "owner": other.ID},
		map[string]any{"id": run.ID, "after": 1},
	} {
		reject(parent, in, false)
	}
	for _, token := range []string{"not-a-cursor", strings.Repeat("x", 2049)} {
		reject(parent, delegationWorkflowEventsInput{ID: run.ID, Cursor: token}, true)
	}
	// A token carries no authority; even syntactically valid foreign history is rejected.
	raw, err := base64.RawURLEncoding.DecodeString(first.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	var token map[string]any
	if err := json.Unmarshal(raw, &token); err != nil {
		t.Fatal(err)
	}
	token["history"] = strings.Repeat("f", 32)
	raw, err = json.Marshal(token)
	if err != nil {
		t.Fatal(err)
	}
	changedCursor := base64.RawURLEncoding.EncodeToString(raw)
	reject(parent, delegationWorkflowEventsInput{ID: run.ID, Cursor: changedCursor}, true)
	if result, err := engine.WorkflowEventsSince(ctx, scope.Owner, scope.Project, run.ID, changedCursor, 50); !errors.Is(err, orchestration.ErrWorkflowSnapshotRequired) || result.NextCursor != "" {
		t.Fatalf("engine lost the typed snapshot requirement: %v", err)
	}
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if result, err := engine.WorkflowEventsSince(cancelled, scope.Owner, scope.Project, run.ID, first.NextCursor, 50); !errors.Is(err, context.Canceled) || result.NextCursor != "" {
		t.Fatalf("cancelled engine query issued a cursor: %v", err)
	}
	current := read(delegationWorkflowEventsInput{ID: run.ID})
	authoritative, err := store.WorkflowEventsSince(ctx, scope.Owner, scope.Project, run.ID, "", 50)
	if err != nil || current.Head != first.Head+1 || !workflowEventPagesEqual(t, current, authoritative) || repairStageSnapshot(t, ctx, store, scope.Owner, run) != before {
		t.Fatalf("rejected reads changed durable evidence or event history: %v", err)
	}
	screen.Post(func() {
		if len(a.byID) != sessions {
			t.Error("event reading started a worker session")
		}
	})
	screen.Settle()
}

// MCP's structured JSON may reorder object keys; event values and every page
// field must still match the authoritative read without truncating raw data.
func workflowEventPagesEqual(t *testing.T, a, b orchestration.WorkflowEventCursorPage) bool {
	t.Helper()
	values := make([]any, 2)
	for i, page := range []orchestration.WorkflowEventCursorPage{a, b} {
		raw, err := json.Marshal(page)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &values[i]); err != nil {
			t.Fatal(err)
		}
	}
	return reflect.DeepEqual(values[0], values[1])
}
