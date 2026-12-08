//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"example.com/pideck/internal/orchestration"
)

func failedRetryTask(t *testing.T, s *Store) orchestration.Task {
	t.Helper()
	task := historyTask(t, orchestration.Failed)
	task.Stopped, task.Output, task.Error = true, "old output", "old failure"
	task.SessionID, task.Workspace, task.BaseCommit = "old-session", "old-worktree", "0123456789abcdef0123456789abcdef01234567"
	effective := task.Configuration.Resolved
	task.Configuration.Effective, task.Configuration.Confirmed = &effective, true
	if _, _, err := s.Create(context.Background(), task, 4, 32); err != nil {
		t.Fatal(err)
	}
	task, err := s.Get(context.Background(), task.Scope.Owner, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func retryRequest(task orchestration.Task) orchestration.RetryRequest {
	return orchestration.RetryRequest{RequestID: "retry-1", Expected: *task.Attempt}
}

func TestRetryAdmissionPreservesOldEvidenceAndFrozenConfiguration(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	before := failedRetryTask(t, s)
	request := retryRequest(before)
	after, created, err := s.RetryTask(ctx, "parent", before.ID, request, 4, 32)
	if err != nil || !created {
		t.Fatalf("retry not admitted: %+v %v %v", after, created, err)
	}
	if after.Attempt.ID == before.Attempt.ID || after.Attempt.Number != 2 || after.Attempt.Fence != before.Attempt.Fence+1 || after.State != orchestration.Queued || after.Stopped || after.Revision != before.Revision+1 {
		t.Fatalf("retry did not create a new fenced execution: %+v", after)
	}
	want := before
	want.Configuration.Effective, want.Configuration.Confirmed = nil, false
	want.Attempt, want.Retry, want.Revision, want.UpdatedAt, want.State = after.Attempt, &request, after.Revision, after.UpdatedAt, orchestration.Queued
	want.InputCommit = before.BaseCommit
	want.SessionID, want.Workspace, want.BaseCommit, want.Output, want.Error, want.Stopped = "", "", "", "", "", false
	if !reflect.DeepEqual(want, after) {
		t.Fatalf("retry changed frozen input or inherited old execution evidence: %+v", after)
	}
	history, err := s.Attempts(ctx, "parent", before.ID, 0, 10)
	if err != nil || len(history) != 2 || !reflect.DeepEqual(before, history[0].Task) || !reflect.DeepEqual(after, history[1].Task) || history[1].AdmittedAt == nil {
		t.Fatalf("admission was not atomic with immutable history: %+v %v", history, err)
	}
	stale := before
	stale.Revision, stale.State, stale.Stopped = after.Revision+1, orchestration.Completed, true
	if err := s.Save(ctx, stale); !errors.Is(err, orchestration.ErrConflict) {
		t.Fatalf("old attempt overwrote fresh execution: %v", err)
	}
	forged := after
	forged.Retry = &orchestration.RetryRequest{RequestID: "forged", Expected: request.Expected}
	forged.Revision++
	if err := s.Save(ctx, forged); !errors.Is(err, orchestration.ErrConflict) {
		t.Fatalf("ordinary save replaced retry idempotency evidence: %v", err)
	}
	after.State, after.Stopped, after.Revision = orchestration.Failed, true, after.Revision+1
	after.BaseCommit = before.BaseCommit
	if err := s.Save(ctx, after); err != nil {
		t.Fatal(err)
	}
	if _, created, err := s.RetryTask(ctx, "parent", after.ID, retryRequest(after), 4, 32); !errors.Is(err, orchestration.ErrConflict) || created {
		t.Fatalf("same request ID rebound to a new source: %v %v", created, err)
	}
	nextRequest := retryRequest(after)
	nextRequest.RequestID = "retry-2"
	if _, created, err := s.RetryTask(ctx, "parent", after.ID, nextRequest, 4, 32); !errors.Is(err, orchestration.ErrBudget) || created {
		t.Fatalf("third attempt admitted: %v %v", created, err)
	}
	duplicate, created, err := s.RetryTask(ctx, "parent", after.ID, request, 0, 0)
	if err != nil || created || !reflect.DeepEqual(duplicate, after) {
		t.Fatalf("duplicate did not return original execution without admission: %+v %v %v", duplicate, created, err)
	}
}

func TestRetryAdmissionRejectsUnsafeSources(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*orchestration.Task)
	}{
		{"unknown", func(task *orchestration.Task) { task.State = orchestration.Unknown }},
		{"unstopped", func(task *orchestration.Task) { task.Stopped = false }},
		{"completed", func(task *orchestration.Task) { task.State = orchestration.Completed }},
		{"cancelled", func(task *orchestration.Task) { task.State = orchestration.Cancelled }},
		{"active", func(task *orchestration.Task) { task.State = orchestration.Running }},
		{"workflow", func(task *orchestration.Task) { task.WorkflowID = "run" }},
		{"writer", func(task *orchestration.Task) { task.Role = "implementation" }},
		{"artifact", func(task *orchestration.Task) { task.Artifact = &orchestration.CodeArtifact{} }},
		{"legacy", func(task *orchestration.Task) { task.Attempt = nil }},
		{"missing_base", func(task *orchestration.Task) { task.BaseCommit = "" }},
		{"invalid_base", func(task *orchestration.Task) { task.BaseCommit = "not-a-commit" }},
		{"changed_input", func(task *orchestration.Task) { task.InputCommit = "abcdef0123456789abcdef0123456789abcdef0123" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			s := testStore(t)
			task := historyTask(t, orchestration.Failed)
			task.Stopped = true
			task.BaseCommit = "0123456789abcdef0123456789abcdef01234567"
			request := retryRequest(task)
			test.mutate(&task)
			if _, _, err := s.Create(ctx, task, 4, 32); err != nil {
				t.Fatal(err)
			}
			before, _ := s.Get(ctx, "parent", task.ID)
			historyBefore, _ := s.Attempts(ctx, "parent", task.ID, 0, 10)
			if _, created, err := s.RetryTask(ctx, "parent", task.ID, request, 4, 32); !errors.Is(err, orchestration.ErrConflict) || created {
				t.Fatalf("unsafe source retried: %v %v", created, err)
			}
			after, _ := s.Get(ctx, "parent", task.ID)
			historyAfter, _ := s.Attempts(ctx, "parent", task.ID, 0, 10)
			if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(historyBefore, historyAfter) {
				t.Fatal("rejection changed history")
			}
		})
	}
}

func TestRetryAdmissionChecksOwnershipIdentityAndHistory(t *testing.T) {
	for _, test := range []string{"foreign", "wrong_fence", "missing_history", "mismatched_history"} {
		t.Run(test, func(t *testing.T) {
			ctx := context.Background()
			s := testStore(t)
			task := failedRetryTask(t, s)
			request, owner := retryRequest(task), "parent"
			wantErr := orchestration.ErrConflict
			switch test {
			case "foreign":
				owner, wantErr = "foreign", orchestration.ErrNotFound
			case "wrong_fence":
				request.Expected.Fence++
			case "missing_history":
				if _, err := s.db.Exec("DELETE FROM task_attempts"); err != nil {
					t.Fatal(err)
				}
			case "mismatched_history":
				if _, err := s.db.Exec(`UPDATE task_attempts SET body=json_set(body,'$.error','different')`); err != nil {
					t.Fatal(err)
				}
			}
			if _, created, err := s.RetryTask(ctx, owner, task.ID, request, 4, 32); !errors.Is(err, wantErr) || created {
				t.Fatalf("invalid request admitted: %v %v", created, err)
			}
			if after, _ := s.Get(ctx, "parent", task.ID); !reflect.DeepEqual(task, after) {
				t.Fatal("invalid admission changed current task")
			}
		})
	}
}

func TestRetryAdmissionBudgetCapacityDeadlineAndRollback(t *testing.T) {
	for _, test := range []string{"budget", "capacity", "deadline", "history_insert_failure"} {
		t.Run(test, func(t *testing.T) {
			ctx := context.Background()
			s := testStore(t)
			task := failedRetryTask(t, s)
			maxActive, maxTasks := 4, 32
			switch test {
			case "budget":
				maxTasks = 1
			case "capacity":
				blocker := historyTask(t, orchestration.Unknown)
				blocker.ID, blocker.Scope.Grant, blocker.Attempt.ID = "blocker", "other-grant", fmt.Sprintf("%032x", 2)
				if _, _, err := s.Create(ctx, blocker, 4, 32); err != nil {
					t.Fatal(err)
				}
				maxActive = 1
			case "deadline":
				task.Deadline = time.Now().Add(-time.Minute).UTC()
				raw, _ := json.Marshal(task)
				for _, table := range []string{"tasks", "task_attempts"} {
					if _, err := s.db.Exec("UPDATE "+table+" SET body=?", raw); err != nil {
						t.Fatal(err)
					}
				}
			case "history_insert_failure":
				if _, err := s.db.Exec(`CREATE TRIGGER reject_retry BEFORE INSERT ON task_attempts BEGIN SELECT RAISE(ABORT,'history unavailable'); END`); err != nil {
					t.Fatal(err)
				}
			}
			historyBefore, _ := s.Attempts(ctx, "parent", task.ID, 0, 10)
			if _, created, err := s.RetryTask(ctx, "parent", task.ID, retryRequest(task), maxActive, maxTasks); err == nil || created {
				t.Fatalf("failed admission accepted: %v %v", created, err)
			}
			after, _ := s.Get(ctx, "parent", task.ID)
			historyAfter, _ := s.Attempts(ctx, "parent", task.ID, 0, 10)
			if !reflect.DeepEqual(task, after) || !reflect.DeepEqual(historyBefore, historyAfter) {
				t.Fatal("failed admission partially committed")
			}
		})
	}
}

func TestRetryAdmissionIsIdempotentAndConsumesSharedGrantBudget(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	task := failedRetryTask(t, s)
	var wg sync.WaitGroup
	var mu sync.Mutex
	createdCount := 0
	ids := make(map[string]bool)
	for range 8 {
		wg.Go(func() {
			admitted, created, err := s.RetryTask(ctx, "parent", task.ID, retryRequest(task), 4, 2)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Error(err)
				return
			}
			ids[admitted.Attempt.ID] = true
			if created {
				createdCount++
			}
		})
	}
	wg.Wait()
	if createdCount != 1 || len(ids) != 1 {
		t.Fatalf("duplicate admissions: %d %+v", createdCount, ids)
	}
	// Mark the new execution stopped: the next rejection must be the consumed
	// caller-turn budget, not its execution slot.
	current, _ := s.Get(ctx, "parent", task.ID)
	current.State, current.Stopped, current.Revision = orchestration.Failed, true, current.Revision+1
	if err := s.Save(ctx, current); err != nil {
		t.Fatal(err)
	}
	other := historyTask(t, orchestration.Queued)
	other.ID, other.Attempt.ID, other.Configuration.Requested.RequestID = "other", fmt.Sprintf("%032x", 3), "other"
	if _, created, err := s.Create(ctx, other, 4, 2); !errors.Is(err, orchestration.ErrBudget) || created {
		t.Fatalf("retry did not consume shared budget: %v %v", created, err)
	}
}
