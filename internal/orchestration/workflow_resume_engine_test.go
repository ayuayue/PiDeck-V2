//go:build !js && !android && !ios

package orchestration

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

type workflowResumeEngineStore struct {
	*workflowRepairEngineStore
	resumeCalls int
	failure     error
	entered     chan struct{}
	release     chan struct{}
}

func (s *workflowResumeEngineStore) ResumeWorkflowRepair(ctx context.Context, _ Scope, _ string, request WorkflowResumeRequest) (Workflow, bool, error) {
	s.resumeCalls++
	if s.entered != nil {
		close(s.entered)
		select {
		case <-s.release:
		case <-ctx.Done():
			return Workflow{}, false, ctx.Err()
		}
	}
	if s.failure != nil {
		return Workflow{}, false, s.failure
	}
	run := s.status.Run
	if run.Resume == nil || run.Resume.Request != request {
		return run, false, ErrConflict
	}
	return run, false, nil
}

func resumeEngine(t *testing.T) (*Engine, *workflowResumeEngineStore, Scope, WorkflowResumeRequest) {
	t.Helper()
	e, base, repair := repairEngine(t)
	store := &workflowResumeEngineStore{workflowRepairEngineStore: base}
	e.store = store
	scope := base.status.Run.Scope
	if _, err := e.StageWorkflowRepair(context.Background(), scope, base.status.Run.ID, repair); err != nil {
		t.Fatal(err)
	}
	run := base.status.Run
	return e, store, scope, WorkflowResumeRequest{RequestID: "resume", RepairRequestID: run.RepairRequestID, Generation: run.Generation, ExpectedRevision: run.Revision}
}

type workflowResumeCountingStore struct {
	*workflowResumeEngineStore
	workflowReads atomic.Int32
}

func (s *workflowResumeCountingStore) GetWorkflow(ctx context.Context, owner, id string) (Workflow, error) {
	s.workflowReads.Add(1)
	return s.workflowResumeEngineStore.GetWorkflow(ctx, owner, id)
}

func TestEngineWorkflowSchedulerAdmissionIsExactlyOnce(t *testing.T) {
	e, base, _ := repairEngine(t)
	store := &workflowResumeCountingStore{workflowResumeEngineStore: &workflowResumeEngineStore{workflowRepairEngineStore: base}}
	e.store = store
	if _, err := e.StageWorkflowRepair(context.Background(), base.status.Run.Scope, base.status.Run.ID, WorkflowRepairRequest{
		RequestID: "repair", ExpectedRevision: base.status.Run.Revision, FailedTaskID: "reviewer",
	}); err != nil {
		t.Fatal(err)
	}
	store.status.Run.State = Completed
	store.workflowReads.Store(0)
	run := store.status.Run
	e.mu.Lock()
	e.startWorkflow(run)
	e.startWorkflow(run)
	e.startWorkflow(run)
	e.mu.Unlock()
	e.wg.Wait()
	e.mu.Lock()
	defer e.mu.Unlock()
	if got := store.workflowReads.Load(); got != 1 {
		t.Fatalf("scheduler admission read workflow %d times", got)
	}
	if len(e.workflows) != 0 {
		t.Fatalf("finished scheduler remained registered: %v", e.workflows)
	}
}
func TestEngineResumeWorkflowRepairRejectsOwnedOrUnavailableExecution(t *testing.T) {
	for _, mode := range []string{"running", "old_identity", "closed", "cancelled_lifetime", "fault", "unavailable_store", "admission_failure"} {
		t.Run(mode, func(t *testing.T) {
			e, s, scope, request := resumeEngine(t)
			want := ErrConflict
			sentinel := errors.New("persistence failure")
			switch mode {
			case "running", "old_identity":
				identity, _ := newAttemptIdentity()
				e.running["writer"] = execution{attempt: *identity}
				if mode == "old_identity" {
					e.running["writer"] = execution{attempt: *s.record.Plan.Snapshot.Tasks[0].Attempt}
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
			_, err := e.ResumeWorkflowRepair(context.Background(), scope, "run", request)
			if err == nil || (want != nil && !errors.Is(err, want)) {
				t.Fatalf("unsafe resume %s: %v", mode, err)
			}
			calls := 0
			if mode == "admission_failure" {
				calls = 1
			}
			if s.resumeCalls != calls || !reflect.DeepEqual(before, s.status) || e.changed != changed || e.fault != fault || len(e.workflows) != 0 {
				t.Fatal("rejected resume changed evidence, notified observers or started scheduling")
			}
		})
	}
}

func TestEngineResumeWorkflowRepairDuplicateOnlyObservesReceipt(t *testing.T) {
	for _, state := range []State{Running, Completed, Unknown} {
		t.Run(string(state), func(t *testing.T) {
			e, s, scope, request := resumeEngine(t)
			s.status.Run.State = state
			s.status.Run.Resume = &WorkflowResumeReceipt{SchemaVersion: "workflow_resume.v1", Request: request, ResumedAt: time.Now().UTC()}
			identity, _ := newAttemptIdentity()
			e.running["writer"] = execution{attempt: *identity}
			changed := e.changed
			before := s.status
			status, err := e.ResumeWorkflowRepair(context.Background(), scope, "run", request)
			if err != nil || !reflect.DeepEqual(status, before) || !reflect.DeepEqual(s.status, before) || s.resumeCalls != 1 || e.changed != changed || len(e.workflows) != 0 {
				t.Fatalf("duplicate replayed or lost durable receipt: %+v %v", status, err)
			}
		})
	}
}

func TestEngineResumeWorkflowRepairSerializesAdmissionWithCancellation(t *testing.T) {
	e, s, scope, request := resumeEngine(t)
	s.entered, s.release = make(chan struct{}), make(chan struct{})
	sentinel := errors.New("admission rolled back")
	s.failure = sentinel
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	resumed := make(chan error, 1)
	go func() {
		_, err := e.ResumeWorkflowRepair(ctx, scope, "run", request)
		resumed <- err
	}()
	select {
	case <-s.entered:
	case <-ctx.Done():
		t.Fatal("resume never reached storage")
	}
	if e.mu.TryLock() {
		e.mu.Unlock()
		t.Fatal("resume released the engine transition lock before admission finished")
	}
	cancelled := make(chan error, 1)
	go func() {
		_, err := e.CancelWorkflow(ctx, scope.Owner, "run")
		cancelled <- err
	}()
	close(s.release)
	if err := <-resumed; !errors.Is(err, sentinel) {
		t.Fatalf("lost admission failure: %v", err)
	}
	if err := <-cancelled; err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if s.status.Run.State != Stopping || s.status.Run.Resume != nil || e.fault != nil || len(e.workflows) != 0 {
		t.Fatal("failed admission dispatched work, poisoned engine or hid cancellation")
	}
}
