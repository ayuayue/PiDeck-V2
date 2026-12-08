//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"example.com/pideck/internal/orchestration"
)

func historyTask(t *testing.T, state orchestration.State) orchestration.Task {
	t.Helper()
	scope := testScope()
	scope.Deadline = scope.Deadline.UTC()
	config, err := orchestration.Resolve(scope, testRequest("history"), nil, orchestration.Selection{})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	return orchestration.Task{ID: "history", Scope: scope, Revision: 1, State: state, Configuration: config,
		Hash: orchestration.RequestHash(scope, config), Deadline: scope.Deadline, CreatedAt: now, UpdatedAt: now,
		Attempt: &orchestration.AttemptIdentity{SchemaVersion: "attempt_identity.v1", ID: "0123456789abcdef0123456789abcdef", Number: 1, Fence: 1}}
}

func TestAttemptHistoryIsDurableBeforeExecutionAndTracksEvidence(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	var admitted *time.Time
	e, err := orchestration.New(ctx, s, testExecutor(func(ctx context.Context, task orchestration.Task, checkpoint func(orchestration.Preparation) error) orchestration.Result {
		history, err := s.Attempts(ctx, task.Scope.Owner, task.ID, 0, 10)
		if err != nil || len(history) != 1 || history[0].Task.State != orchestration.Configuring || history[0].AdmittedAt == nil || *history[0].Task.Attempt != *task.Attempt {
			t.Errorf("attempt was not durable before execution: %+v %v", history, err)
			return orchestration.Result{Error: "missing durable history", Stopped: true}
		}
		admitted = history[0].AdmittedAt
		if err := checkpoint(configuredTask(task)); err != nil {
			return orchestration.Result{Error: err.Error(), Stopped: true}
		}
		running, err := s.Get(ctx, task.Scope.Owner, task.ID)
		if err != nil {
			t.Error(err)
		}
		history, err = s.Attempts(ctx, task.Scope.Owner, task.ID, 0, 10)
		if err != nil || len(history) != 1 || !reflect.DeepEqual(history[0].Task, running) || running.State != orchestration.Running {
			t.Errorf("attempt lost configuration/workspace evidence: %+v %v", history, err)
		}
		return orchestration.Result{Output: "persisted report", Stopped: true}
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer closeEngine(t, e)
	task, err := e.Delegate(ctx, testScope(), testRequest("history"), nil, orchestration.Selection{})
	if err != nil {
		t.Fatal(err)
	}
	final := waitTask(t, e, task.ID)
	history, err := e.Attempts(ctx, "parent", task.ID, 0, 10)
	if err != nil || len(history) != 1 || !reflect.DeepEqual(history[0].Task, final) || !reflect.DeepEqual(history[0].AdmittedAt, admitted) || final.Output != "persisted report" || final.State != orchestration.Completed {
		t.Fatalf("attempt did not retain final evidence: %+v %v", history, err)
	}
	if _, err := e.Delegate(ctx, testScope(), testRequest("history"), nil, orchestration.Selection{}); err != nil {
		t.Fatal(err)
	}
	// Returned history is a decoded snapshot, never a mutable execution handle.
	history[0].Task.Attempt.Fence++
	history, err = e.Attempts(ctx, "parent", task.ID, 0, 10)
	if err != nil || len(history) != 1 || !reflect.DeepEqual(history[0].Task, final) {
		t.Fatalf("idempotency or query mutated history: %+v %v", history, err)
	}
	if got, err := e.Attempts(ctx, "foreign", task.ID, 0, 10); !errors.Is(err, orchestration.ErrNotFound) || len(got) != 0 {
		t.Fatalf("cross-owner history read: %+v %v", got, err)
	}
	if got, err := e.Attempts(ctx, "parent", task.ID, 1, 10); err != nil || len(got) != 0 {
		t.Fatalf("attempt cursor repeated an entry: %+v %v", got, err)
	}
	for _, query := range []struct {
		after int64
		limit int
	}{{-1, 1}, {0, 0}, {0, 101}} {
		if _, err := e.Attempts(ctx, "parent", task.ID, query.after, query.limit); err == nil {
			t.Fatalf("accepted unbounded/invalid query: %+v", query)
		}
	}
}

func TestAttemptHistoryPaginationKeepsPriorAttempts(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	task := historyTask(t, orchestration.Completed)
	task.Stopped = true
	task.Attempt.ID, task.Attempt.Number, task.Attempt.Fence = fmt.Sprintf("%032x", 3), 3, 3
	if _, _, err := s.Create(ctx, task, 4, 32); err != nil {
		t.Fatal(err)
	}
	// Seed prior terminal attempts; this does not expose a retry command.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for number := int64(1); number < 3; number++ {
		prior := task
		identity := *task.Attempt
		identity.ID, identity.Number, identity.Fence = fmt.Sprintf("%032x", number), number, number
		prior.Attempt = &identity
		prior.Output = fmt.Sprintf("attempt %d evidence", number)
		raw, err := json.Marshal(prior)
		if err != nil {
			t.Fatal(err)
		}
		if err := insertAttempt(ctx, tx, prior, raw, prior.UpdatedAt); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	page, err := s.Attempts(ctx, "parent", task.ID, 0, 2)
	if err != nil || len(page) != 2 || page[0].Task.Attempt.Number != 1 || page[1].Task.Attempt.Number != 2 || page[0].Task.Output != "attempt 1 evidence" {
		t.Fatalf("first history page lost ordering/evidence: %+v %v", page, err)
	}
	page, err = s.Attempts(ctx, "parent", task.ID, 2, 2)
	if err != nil || len(page) != 1 || page[0].Task.Attempt.Number != 3 {
		t.Fatalf("second history page repeated/lost attempts: %+v %v", page, err)
	}
}

func TestAttemptHistoryFailureRollsBackTaskAdmissionAndActivation(t *testing.T) {
	for _, activation := range []bool{false, true} {
		t.Run(map[bool]string{false: "create", true: "activate"}[activation], func(t *testing.T) {
			ctx := context.Background()
			s := testStore(t)
			task := historyTask(t, orchestration.Configuring)
			var pending orchestration.Task
			if activation {
				pending = task
				pending.State, pending.Attempt = orchestration.Pending, nil
				if _, _, err := s.Create(ctx, pending, 4, 32); err != nil {
					t.Fatal(err)
				}
				saved, err := s.Get(ctx, "parent", task.ID)
				if err != nil {
					t.Fatal(err)
				}
				pending = saved
			}
			if _, err := s.db.Exec(`CREATE TRIGGER reject_attempt BEFORE INSERT ON task_attempts
				BEGIN SELECT RAISE(ABORT,'fixture attempt insert failure'); END`); err != nil {
				t.Fatal(err)
			}
			if activation {
				if _, err := s.ActivateTask(ctx, task, 4); err == nil {
					t.Fatal("activation succeeded without a durable attempt")
				}
				got, err := s.Get(ctx, "parent", task.ID)
				if err != nil || !reflect.DeepEqual(got, pending) {
					t.Fatalf("failed attempt insertion changed pending task: %+v %v", got, err)
				}
			} else if _, _, err := s.Create(ctx, task, 4, 32); err == nil {
				t.Fatal("admission succeeded without a durable attempt")
			} else if _, err := s.Get(ctx, "parent", task.ID); !errors.Is(err, orchestration.ErrNotFound) {
				t.Fatalf("failed admission retained an orphan task: %v", err)
			}
			if _, err := s.db.Exec("DROP TRIGGER reject_attempt"); err != nil {
				t.Fatal(err)
			}
			if activation {
				if _, err := s.ActivateTask(ctx, task, 4); err != nil {
					t.Fatal(err)
				}
			} else if _, _, err := s.Create(ctx, task, 4, 32); err != nil {
				t.Fatal(err)
			}
			history, err := s.Attempts(ctx, "parent", task.ID, 0, 10)
			if err != nil || len(history) != 1 {
				t.Fatalf("retry after rollback lost/duplicated attempt: %+v %v", history, err)
			}
		})
	}
}

func TestAttemptHistoryFailureRollsBackSaveAndRecovery(t *testing.T) {
	for _, recovery := range []bool{false, true} {
		t.Run(map[bool]string{false: "save", true: "recover"}[recovery], func(t *testing.T) {
			ctx := context.Background()
			s := testStore(t)
			task := historyTask(t, orchestration.Running)
			if _, _, err := s.Create(ctx, task, 4, 32); err != nil {
				t.Fatal(err)
			}
			before, err := s.Attempts(ctx, "parent", task.ID, 0, 10)
			if err != nil || len(before) != 1 {
				t.Fatalf("missing initial history: %+v %v", before, err)
			}
			task = before[0].Task
			if _, err := s.db.Exec(`CREATE TRIGGER reject_attempt BEFORE UPDATE ON task_attempts
				BEGIN SELECT RAISE(ABORT,'fixture attempt update failure'); END`); err != nil {
				t.Fatal(err)
			}
			if recovery {
				err = s.Recover(ctx)
			} else {
				next := task
				next.State, next.Output, next.Revision = orchestration.Completed, "lost evidence", task.Revision+1
				err = s.Save(ctx, next)
			}
			if err == nil {
				t.Fatal("task changed without recording the same attempt facts")
			}
			got, err := s.Get(ctx, "parent", task.ID)
			if err != nil || !reflect.DeepEqual(got, task) {
				t.Fatalf("failed history update changed current task: %+v %v", got, err)
			}
			after, err := s.Attempts(ctx, "parent", task.ID, 0, 10)
			if err != nil || !reflect.DeepEqual(after, before) {
				t.Fatalf("failed history update changed attempt evidence: %+v %v", after, err)
			}
		})
	}
}

func TestAttemptHistoryMissingOrTerminalRecordRejectsFreshTaskRevision(t *testing.T) {
	for _, missing := range []bool{false, true} {
		t.Run(map[bool]string{false: "terminal", true: "missing"}[missing], func(t *testing.T) {
			ctx := context.Background()
			s := testStore(t)
			task := historyTask(t, orchestration.Running)
			if _, _, err := s.Create(ctx, task, 4, 32); err != nil {
				t.Fatal(err)
			}
			original, err := s.Get(ctx, "parent", task.ID)
			if err != nil {
				t.Fatal(err)
			}
			// Simulate an inconsistent store; ordinary saves must not repair or
			// overwrite history using only the current task's revision.
			query := "UPDATE task_attempts SET state='completed' WHERE task_id=?"
			if missing {
				query = "DELETE FROM task_attempts WHERE task_id=?"
			}
			if _, err := s.db.Exec(query, task.ID); err != nil {
				t.Fatal(err)
			}
			next := task
			next.Revision++
			next.State, next.Output = orchestration.Completed, "unauthorized history"
			if err := s.Save(ctx, next); !errors.Is(err, orchestration.ErrConflict) {
				t.Fatalf("fresh task revision changed invalid attempt history: %v", err)
			}
			got, err := s.Get(ctx, "parent", task.ID)
			if err != nil || !reflect.DeepEqual(got, original) {
				t.Fatalf("history rejection did not roll back task: %+v %v", got, err)
			}
		})
	}
}
