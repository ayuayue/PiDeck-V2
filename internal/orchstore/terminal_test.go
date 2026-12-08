//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"example.com/pideck/internal/orchestration"
)

func TestStoreTerminalTaskRejectsLateWrites(t *testing.T) {
	for _, state := range []orchestration.State{orchestration.Completed, orchestration.Failed, orchestration.Cancelled, orchestration.Blocked, orchestration.Unknown} {
		t.Run(string(state), func(t *testing.T) {
			s := testStore(t)
			ctx := context.Background()
			scope := testScope()
			config, err := orchestration.Resolve(scope, testRequest("terminal"), nil, orchestration.Selection{})
			if err != nil {
				t.Fatal(err)
			}
			task := orchestration.Task{ID: "terminal", Revision: 1, Scope: scope, Configuration: config, State: state,
				Hash: orchestration.RequestHash(scope, config), Deadline: scope.Deadline, Output: "original evidence", Error: "original reason", Stopped: state != orchestration.Unknown}
			if _, _, err := s.Create(ctx, task, 4, 32); err != nil {
				t.Fatal(err)
			}
			original, err := s.Get(ctx, scope.Owner, task.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, target := range []orchestration.State{state, orchestration.Running, orchestration.Completed} {
				late := original
				late.Revision++ // Fresh revision must not authorize rewriting history.
				late.State, late.Output, late.Error, late.Stopped = target, "late result", "", true
				if err := s.Save(ctx, late); !errors.Is(err, orchestration.ErrConflict) {
					t.Fatalf("terminal %s accepted late write to %s: %v", state, target, err)
				}
				got, err := s.Get(ctx, scope.Owner, task.ID)
				if err != nil || !reflect.DeepEqual(got, original) {
					t.Fatalf("terminal evidence changed: got=%+v want=%+v err=%v", got, original, err)
				}
			}
		})
	}
}

func TestRecoveredTaskIgnoresLateExecutorResult(t *testing.T) {
	for _, stopped := range []bool{true, false} {
		t.Run(map[bool]string{true: "stopped", false: "unconfirmed"}[stopped], func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "state.sqlite")
			s, err := Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { s.Close() })
			started, release, checked := make(chan struct{}), make(chan struct{}), make(chan struct{})
			e, err := orchestration.New(ctx, s, testExecutor(func(ctx context.Context, task orchestration.Task, checkpoint func(orchestration.Preparation) error) orchestration.Result {
				if err := checkpoint(configuredTask(task)); err != nil {
					return orchestration.Result{Error: err.Error(), Stopped: true}
				}
				close(started)
				<-release
				if err := checkpoint(configuredTask(task)); !errors.Is(err, orchestration.ErrConflict) {
					t.Errorf("recovered execution accepted late preparation: %v", err)
				}
				close(checked)
				return orchestration.Result{Output: "late success", Stopped: stopped}
			}))
			if err != nil {
				t.Fatal(err)
			}
			// Always release a failed fixture before waiting for engine shutdown.
			t.Cleanup(func() {
				select {
				case <-release:
				default:
					close(release)
				}
				closeEngine(t, e)
			})
			task, err := e.Delegate(ctx, testScope(), testRequest("recover"), nil, orchestration.Selection{})
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("execution did not reach configuration barrier")
			}
			// Simulate durable invalidation while a stale callback is still queued.
			if err := s.Recover(ctx); err != nil {
				t.Fatal(err)
			}
			recovered, err := s.Get(ctx, "parent", task.ID)
			if err != nil || recovered.State != orchestration.Unknown || recovered.Stopped {
				t.Fatalf("missing recovery fence: %+v %v", recovered, err)
			}
			close(release)
			select {
			case <-checked:
			case <-time.After(3 * time.Second):
				t.Fatal("late configuration callback did not return")
			}
			closeEngine(t, e) // Joins the old writer before checking persisted facts.
			reopened, err := Open(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			got, err := reopened.Get(ctx, "parent", task.ID)
			if err != nil || !reflect.DeepEqual(got, recovered) {
				t.Fatalf("late executor overwrote recovered evidence: got=%+v want=%+v err=%v", got, recovered, err)
			}
			history, err := reopened.Attempts(ctx, "parent", task.ID, 0, 10)
			if err != nil || len(history) != 1 || !reflect.DeepEqual(history[0].Task, recovered) {
				t.Fatalf("late executor changed recovered attempt history: %+v %v", history, err)
			}
		})
	}
}
