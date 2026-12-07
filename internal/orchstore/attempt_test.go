//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"example.com/pideck/internal/orchestration"
)

func TestDelegationAttemptIdentityIsDurableAndIdempotent(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	e, err := orchestration.New(ctx, s, testExecutor(func(ctx context.Context, task orchestration.Task, checkpoint func(orchestration.Preparation) error) orchestration.Result {
		saved, err := s.Get(ctx, task.Scope.Owner, task.ID)
		if err != nil || task.Attempt == nil || !task.Attempt.Valid() || !reflect.DeepEqual(task.Attempt, saved.Attempt) {
			t.Errorf("execution identity was not durable before launch: task=%+v saved=%+v err=%v", task.Attempt, saved.Attempt, err)
		}
		if err := checkpoint(configuredTask(task)); err != nil {
			return orchestration.Result{Error: err.Error(), Stopped: true}
		}
		return orchestration.Result{Stopped: true}
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer closeEngine(t, e)
	first, err := e.Delegate(ctx, testScope(), testRequest("first"), nil, orchestration.Selection{})
	if err != nil {
		t.Fatal(err)
	}
	final := waitTask(t, e, first.ID)
	again, err := e.Delegate(ctx, testScope(), testRequest("first"), nil, orchestration.Selection{})
	if err != nil || !reflect.DeepEqual(first.Attempt, again.Attempt) || !reflect.DeepEqual(first.Attempt, final.Attempt) || final.State != orchestration.Completed {
		t.Fatalf("duplicate request changed execution identity: first=%+v again=%+v final=%+v err=%v", first, again, final, err)
	}
	second, err := e.Delegate(ctx, testScope(), testRequest("second"), nil, orchestration.Selection{})
	if err != nil || second.Attempt == nil || second.Attempt.ID == first.Attempt.ID || second.Attempt.Number != 1 || second.Attempt.Fence != 1 {
		t.Fatalf("independent execution reused identity: %+v %v", second, err)
	}
	waitTask(t, e, second.ID)
}

func TestStoreAttemptIdentityRejectsFreshRevisionReplacement(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	scope := testScope()
	config, err := orchestration.Resolve(scope, testRequest("identity"), nil, orchestration.Selection{})
	if err != nil {
		t.Fatal(err)
	}
	task := orchestration.Task{ID: "identity", Scope: scope, Revision: 1, State: orchestration.Configuring, Configuration: config,
		Hash: orchestration.RequestHash(scope, config), Deadline: scope.Deadline, Attempt: &orchestration.AttemptIdentity{SchemaVersion: "attempt_identity.v1", ID: "0123456789abcdef0123456789abcdef", Number: 1, Fence: 1}}
	if _, _, err = s.Create(ctx, task, 4, 32); err != nil {
		t.Fatal(err)
	}
	original, err := s.Get(ctx, scope.Owner, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"missing", "id", "number", "fence", "schema"} {
		t.Run(field, func(t *testing.T) {
			late, identity := original, *original.Attempt
			late.Attempt = &identity
			late.Revision++
			late.State, late.Output = orchestration.Running, "unauthorized evidence"
			switch field {
			case "missing":
				late.Attempt = nil
			case "id":
				identity.ID = "fedcba9876543210fedcba9876543210"
			case "number":
				identity.Number++
			case "fence":
				identity.Fence++
			case "schema":
				identity.SchemaVersion = "attempt_identity.v2"
			}
			if err := s.Save(ctx, late); !errors.Is(err, orchestration.ErrConflict) {
				t.Fatalf("fresh revision replaced %s: %v", field, err)
			}
			got, err := s.Get(ctx, scope.Owner, task.ID)
			if err != nil || !reflect.DeepEqual(got, original) {
				t.Fatalf("rejected replacement changed evidence: %+v %v", got, err)
			}
		})
	}
	original.Revision++
	original.State = orchestration.Running
	if err = s.Save(ctx, original); err != nil {
		t.Fatalf("same execution could not advance: %v", err)
	}
}

func TestLateExecutorCannotWriteDifferentAttempt(t *testing.T) {
	for _, field := range []string{"id", "fence"} {
		t.Run(field, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "state.sqlite")
			s, err := Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { s.Close() })
			started, release, checked := make(chan struct{}), make(chan struct{}), make(chan struct{})
			e, err := orchestration.New(ctx, s, testExecutor(func(ctx context.Context, task orchestration.Task, checkpoint func(orchestration.Preparation) error) orchestration.Result {
				close(started)
				<-release
				newest, err := s.Get(ctx, task.Scope.Owner, task.ID)
				if err != nil {
					t.Error(err)
				} else {
					// An executor cannot retarget its callback by mutating its task copy.
					*task.Attempt = *newest.Attempt
				}
				if err := checkpoint(configuredTask(task)); !errors.Is(err, orchestration.ErrConflict) {
					t.Errorf("stale execution configured another attempt: %v", err)
				}
				close(checked)
				return orchestration.Result{Output: "stale output", Stopped: true}
			}))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				select {
				case <-release:
				default:
					close(release)
				}
				closeEngine(t, e)
			})
			task, err := e.Delegate(ctx, testScope(), testRequest("fenced"), nil, orchestration.Selection{})
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("executor did not reach launch barrier")
			}
			replacement, err := s.Get(ctx, "parent", task.ID)
			if err != nil {
				t.Fatal(err)
			}
			if field == "id" {
				replacement.Attempt.ID = "fedcba9876543210fedcba9876543210"
			} else {
				replacement.Attempt.Fence++
			}
			replacement.Revision++
			replacement.Output = "new attempt evidence"
			// Fault injection bypasses Save: normal writes cannot replace an attempt.
			raw, err := json.Marshal(replacement)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.db.ExecContext(ctx, "UPDATE tasks SET body=?,revision=? WHERE id=?", raw, replacement.Revision, task.ID); err != nil {
				t.Fatal(err)
			}
			close(release)
			select {
			case <-checked:
			case <-time.After(3 * time.Second):
				t.Fatal("stale callback did not return")
			}
			closeEngine(t, e)
			reopened, err := Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			got, err := reopened.Get(ctx, "parent", task.ID)
			if err != nil || !reflect.DeepEqual(got, replacement) {
				t.Fatalf("stale completion overwrote another execution: got=%+v want=%+v err=%v", got, replacement, err)
			}
		})
	}
}
