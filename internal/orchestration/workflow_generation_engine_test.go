//go:build !js && !android && !ios

package orchestration

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

type workflowRepairEngineStore struct {
	Store
	WorkflowStore
	status  WorkflowStatus
	record  WorkflowRepairRecord
	calls   int
	failure error
	entered chan struct{}
	release chan struct{}
}

func (s *workflowRepairEngineStore) GetWorkflow(_ context.Context, owner, id string) (Workflow, error) {
	if owner != s.status.Run.Scope.Owner || id != s.status.Run.ID {
		return Workflow{}, ErrNotFound
	}
	return s.status.Run, nil
}
func (s *workflowRepairEngineStore) Get(_ context.Context, owner, id string) (Task, error) {
	for _, task := range s.status.Tasks {
		if task.ID == id && task.Scope.Owner == owner {
			return task, nil
		}
	}
	return Task{}, ErrNotFound
}
func (s *workflowRepairEngineStore) SaveWorkflow(_ context.Context, run Workflow) error {
	s.status.Run = run
	return nil
}
func (s *workflowRepairEngineStore) StageWorkflowRepair(ctx context.Context, scope Scope, id string, request WorkflowRepairRequest, maxTasks int) (WorkflowRepairRecord, bool, error) {
	s.calls++
	if maxTasks != 32 {
		return WorkflowRepairRecord{}, false, ErrBudget
	}
	if s.entered != nil {
		close(s.entered)
		select {
		case <-s.release:
		case <-ctx.Done():
			return WorkflowRepairRecord{}, false, ctx.Err()
		}
	}
	if s.failure != nil {
		return WorkflowRepairRecord{}, false, s.failure
	}
	if s.record.RunID != "" {
		return s.record, false, nil
	}
	record, next, err := PrepareWorkflowGeneration(scope, s.status, request, time.Now())
	if err == nil {
		s.record, s.status = record, next
	}
	return record, err == nil, err
}

func repairEngine(t *testing.T) (*Engine, *workflowRepairEngineStore, WorkflowRepairRequest) {
	t.Helper()
	s := &workflowRepairEngineStore{status: repairFixture(t)}
	life, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	e := &Engine{store: s, lifetime: life, cancel: cancel, running: map[string]execution{}, changed: make(chan struct{})}
	request := WorkflowRepairRequest{RequestID: "repair", ExpectedRevision: s.status.Run.Revision, FailedTaskID: "reviewer"}
	return e, s, request
}

func TestEngineStageWorkflowRepairSerializesWithCancellation(t *testing.T) {
	e, s, request := repairEngine(t)
	s.entered, s.release = make(chan struct{}), make(chan struct{})
	scope, id := s.status.Run.Scope, s.status.Run.ID
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	staged := make(chan error, 1)
	go func() {
		_, err := e.StageWorkflowRepair(ctx, scope, id, request)
		staged <- err
	}()
	select {
	case <-s.entered:
	case <-ctx.Done():
		t.Fatal("repair never reached admission")
	}
	if e.mu.TryLock() {
		e.mu.Unlock()
		t.Fatal("admission released the engine transition lock")
	}
	cancelled := make(chan WorkflowStatus, 1)
	cancelError := make(chan error, 1)
	go func() {
		status, err := e.CancelWorkflow(ctx, scope.Owner, id)
		cancelled <- status
		cancelError <- err
	}()
	close(s.release)
	select {
	case err := <-staged:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("admission did not finish")
	}
	select {
	case status := <-cancelled:
		if err := <-cancelError; err != nil || status.Run.State != Stopping || status.Run.Generation != 1 {
			t.Fatalf("cancellation missed committed generation: %+v %v", status.Run, err)
		}
	case <-ctx.Done():
		t.Fatal("cancellation did not finish")
	}
	if e.fault != nil || len(e.running) != 0 || s.calls != 1 {
		t.Fatalf("stage dispatched work or poisoned the engine: %v %d %d", e.fault, len(e.running), s.calls)
	}
}

func TestEngineStageWorkflowRepairNotifiesOnlyNewAdmission(t *testing.T) {
	e, s, request := repairEngine(t)
	scope, id := s.status.Run.Scope, s.status.Run.ID
	changed := e.changed
	record, err := e.StageWorkflowRepair(context.Background(), scope, id, request)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	default:
		t.Fatal("new admission did not wake observers")
	}
	changed = e.changed
	replayed, err := e.StageWorkflowRepair(context.Background(), scope, id, request)
	if err != nil || !reflect.DeepEqual(record, replayed) || e.changed != changed {
		t.Fatalf("duplicate admission changed receipt or woke observers: %v", err)
	}
	// A scheduler seeing the notification must leave the staged generation alone.
	progress, done, err := e.advanceWorkflow(context.Background(), context.Background(), scope.Owner, id)
	if err != nil || progress || done || e.fault != nil || len(e.running) != 0 {
		t.Fatalf("staged generation advanced: %v %v %v", progress, done, err)
	}
}

func TestEngineStageWorkflowRepairRejectsOwnedOrUnavailableExecution(t *testing.T) {
	for _, mode := range []string{"running", "old_identity", "foreign", "closed", "cancelled_lifetime", "fault", "unavailable_store", "admission_failure"} {
		t.Run(mode, func(t *testing.T) {
			e, s, request := repairEngine(t)
			scope, id := s.status.Run.Scope, s.status.Run.ID
			want := ErrConflict
			sentinel := errors.New("persistence failure")
			switch mode {
			case "running", "old_identity", "foreign":
				identity := attemptIdentity(s.status.Tasks[0])
				if mode == "old_identity" {
					identity.Fence++
				}
				e.running[s.status.Tasks[0].ID] = execution{attempt: identity}
				if mode == "foreign" {
					scope.Owner, want = "foreign", ErrNotFound
				}
			case "closed":
				e.closed, want = true, nil
			case "cancelled_lifetime":
				e.cancel()
				want = nil
			case "fault":
				e.fault, want = sentinel, sentinel
			case "unavailable_store":
				e.store, want = pausedGenerationStore{status: s.status}, nil
			case "admission_failure":
				s.failure, want = sentinel, sentinel
			}
			before, changed, fault := s.status, e.changed, e.fault
			if _, err := e.StageWorkflowRepair(context.Background(), scope, id, request); err == nil || (want != nil && !errors.Is(err, want)) {
				t.Fatalf("%s accepted or misclassified: %v", mode, err)
			}
			calls := 0
			if mode == "admission_failure" {
				calls = 1
			}
			if !reflect.DeepEqual(before, s.status) || e.changed != changed || e.fault != fault || s.calls != calls {
				t.Fatal("rejected repair changed state, fault or observers")
			}
		})
	}
}
