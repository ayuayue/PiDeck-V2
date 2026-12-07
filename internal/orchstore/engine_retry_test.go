//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"example.com/pideck/internal/orchestration"
)

func TestEngineRetryLaunchesOnlyDurableNewAttempt(t *testing.T) {
	for _, cancelRetry := range []bool{false, true} {
		t.Run(map[bool]string{false: "completed", true: "cancelled"}[cancelRetry], func(t *testing.T) {
			ctx := context.Background()
			s := testStore(t)
			started, release := make(chan struct{}), make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			var calls atomic.Int32
			var oldCheckpoint func(orchestration.Preparation) error
			const base = "0123456789abcdef0123456789abcdef01234567"
			e, err := orchestration.New(ctx, s, testExecutor(func(ctx context.Context, task orchestration.Task, checkpoint func(orchestration.Preparation) error) orchestration.Result {
				calls.Add(1)
				history, err := s.Attempts(ctx, "parent", task.ID, 0, 10)
				if err != nil || len(history) != int(task.Attempt.Number) || *history[len(history)-1].Task.Attempt != *task.Attempt {
					t.Errorf("execution started without durable attempt: %+v %v", history, err)
				}
				p := configuredTask(task)
				p.BaseCommit = base
				p.SessionID, p.Workspace = task.Attempt.ID, "tree-"+task.Attempt.ID
				if task.Attempt.Number == 1 {
					oldCheckpoint = checkpoint
					if err := checkpoint(p); err != nil {
						return orchestration.Result{Error: err.Error(), Stopped: true}
					}
					return orchestration.Result{Output: "first output", Error: "first failed", Stopped: true}
				}
				if task.InputCommit != base || task.SessionID != "" || task.Workspace != "" || task.BaseCommit != "" || task.Configuration.Confirmed || task.Configuration.Effective != nil {
					t.Errorf("retry inherited runtime state or lost frozen input: %+v", task)
				}
				wrong := p
				wrong.BaseCommit = "abcdef0123456789abcdef0123456789abcdef0123"
				if err := checkpoint(wrong); err == nil {
					t.Error("retry configured a changed commit")
				}
				if err := oldCheckpoint(p); err == nil {
					t.Error("old execution configured retry")
				}
				if err := checkpoint(p); err != nil {
					return orchestration.Result{Error: err.Error(), Stopped: true}
				}
				close(started)
				select {
				case <-release:
					return orchestration.Result{Output: "second output", Stopped: true}
				case <-ctx.Done():
					return orchestration.Result{Error: ctx.Err().Error(), Stopped: true}
				}
			}))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { unblock(); closeEngine(t, e) })
			first, err := e.Delegate(ctx, testScope(), testRequest("retry-execution"), nil, orchestration.Selection{})
			if err != nil {
				t.Fatal(err)
			}
			first = waitTask(t, e, first.ID)
			if first.State != orchestration.Failed || !first.Stopped {
				t.Fatalf("first did not fail safely: %+v", first)
			}
			request := retryRequest(first)
			if _, err := e.Retry(ctx, orchestration.Scope{Owner: "foreign"}, first.ID, request); !errors.Is(err, orchestration.ErrNotFound) {
				t.Fatalf("cross-owner retry: %v", err)
			}
			second, err := e.Retry(ctx, first.Scope, first.ID, request)
			if err != nil || second.Attempt.Number != 2 || second.Attempt.ID == first.Attempt.ID {
				t.Fatalf("retry not admitted: %+v %v", second, err)
			}
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("retry did not configure")
			}
			activeRequest := retryRequest(second)
			activeRequest.RequestID = "retry-active"
			if _, err := e.Retry(ctx, orchestration.Scope{Owner: "foreign"}, first.ID, activeRequest); !errors.Is(err, orchestration.ErrNotFound) {
				t.Fatalf("active retry leaked another owner's task: %v", err)
			}
			if _, err := e.Retry(ctx, first.Scope, first.ID, activeRequest); !errors.Is(err, orchestration.ErrConflict) {
				t.Fatalf("active execution accepted another retry: %v", err)
			}
			var duplicates sync.WaitGroup
			for range 8 {
				duplicates.Go(func() {
					got, err := e.Retry(ctx, first.Scope, first.ID, request)
					if err != nil || *got.Attempt != *second.Attempt {
						t.Errorf("duplicate changed execution: %+v %v", got, err)
					}
				})
			}
			duplicates.Wait()
			if cancelRetry {
				if _, err := e.Cancel(ctx, "parent", first.ID); err != nil {
					t.Fatal(err)
				}
			} else {
				unblock()
			}
			final := waitTask(t, e, first.ID)
			want := orchestration.Completed
			if cancelRetry {
				want = orchestration.Cancelled
			}
			if final.State != want || calls.Load() != 2 || !final.Stopped || !final.Configuration.Confirmed || final.BaseCommit != base || !reflect.DeepEqual(first.Configuration.Resolved, final.Configuration.Resolved) {
				t.Fatalf("wrong retry result: %+v calls=%d", final, calls.Load())
			}
			if got, err := e.Retry(ctx, first.Scope, first.ID, request); err != nil || got.State != want || calls.Load() != 2 {
				t.Fatalf("terminal retry was replayed: %+v %v", got, err)
			}
			history, err := e.Attempts(ctx, "parent", first.ID, 0, 10)
			if err != nil || len(history) != 2 || !reflect.DeepEqual(history[0].Task, first) || !reflect.DeepEqual(history[1].Task, final) {
				t.Fatalf("retry rewrote attempt history: %+v %v", history, err)
			}
		})
	}
}

func TestEngineRetryRequiresOriginalGrant(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	previous := failedRetryTask(t, s)
	var calls atomic.Int32
	e, err := orchestration.New(ctx, s, testExecutor(func(context.Context, orchestration.Task, func(orchestration.Preparation) error) orchestration.Result {
		calls.Add(1)
		return orchestration.Result{Stopped: true}
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer closeEngine(t, e)
	for _, mutate := range []func(*orchestration.Scope){
		func(scope *orchestration.Scope) { scope.Grant = "" },
		func(scope *orchestration.Scope) { scope.Grant = "later-turn" },
		func(scope *orchestration.Scope) { scope.Project = "other-project" },
		func(scope *orchestration.Scope) { scope.Deadline = scope.Deadline.Add(time.Minute) },
	} {
		scope := previous.Scope
		mutate(&scope)
		if _, err := e.Retry(ctx, scope, previous.ID, retryRequest(previous)); !errors.Is(err, orchestration.ErrConflict) {
			t.Fatalf("changed authorization admitted: %+v %v", scope, err)
		}
	}
	if got, err := s.Get(ctx, "parent", previous.ID); err != nil || !reflect.DeepEqual(got, previous) || calls.Load() != 0 {
		t.Fatalf("authorization failure changed task: %+v %v calls=%d", got, err, calls.Load())
	}
	// Seed an expired but internally consistent historical grant without
	// sleeping or requiring admission to accept an already-expired deadline.
	previous.Scope.Deadline = time.Now().UTC().Add(-time.Hour)
	previous.Deadline = previous.Scope.Deadline
	raw, err := json.Marshal(previous)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"tasks", "task_attempts"} {
		if _, err := s.db.Exec("UPDATE "+table+" SET body=?", raw); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.Retry(ctx, previous.Scope, previous.ID, retryRequest(previous)); !errors.Is(err, orchestration.ErrConflict) || calls.Load() != 0 {
		t.Fatalf("expired matching grant admitted: %v calls=%d", err, calls.Load())
	}
	if got, err := s.Get(ctx, "parent", previous.ID); err != nil || !reflect.DeepEqual(got, previous) {
		t.Fatalf("expired grant changed task: %+v %v", got, err)
	}
}

func TestEngineRetryDoesNotLaunchRejectedOrRecoveredAdmission(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	previous := failedRetryTask(t, s)
	request := retryRequest(previous)
	var calls atomic.Int32
	e, err := orchestration.New(ctx, s, testExecutor(func(context.Context, orchestration.Task, func(orchestration.Preparation) error) orchestration.Result {
		calls.Add(1)
		return orchestration.Result{Stopped: true}
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer closeEngine(t, e)
	if _, err := s.db.Exec(`CREATE TRIGGER reject_engine_retry BEFORE INSERT ON task_attempts BEGIN SELECT RAISE(ABORT,'retry failed'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Retry(ctx, previous.Scope, previous.ID, request); err == nil || calls.Load() != 0 {
		t.Fatalf("rejected transaction launched executor: %v calls=%d", err, calls.Load())
	}
	if _, err := s.db.Exec("DROP TRIGGER reject_engine_retry"); err != nil {
		t.Fatal(err)
	}
	// Admit without dispatch, then invalidate it as a lost host would. Engine
	// duplicate handling must preserve uncertainty rather than replay the work.
	if _, created, err := s.RetryTask(ctx, "parent", previous.ID, request, 4, 32); err != nil || !created {
		t.Fatalf("admission failed: %v %v", created, err)
	}
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if got, err := e.Retry(ctx, previous.Scope, previous.ID, request); err != nil || got.State != orchestration.Unknown || got.Stopped || calls.Load() != 0 {
		t.Fatalf("recovered retry dispatched: %+v %v calls=%d", got, err, calls.Load())
	}
}
