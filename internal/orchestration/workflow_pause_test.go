//go:build !js && !android && !ios

package orchestration

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type workflowPauseEvidenceStore struct {
	*workflowRepairEngineStore
	missing  bool
	mismatch bool
	failure  error
}

func (s *workflowPauseEvidenceStore) Attempts(_ context.Context, _, id string, _ int64, _ int) ([]AttemptRecord, error) {
	if s.failure != nil {
		return nil, s.failure
	}
	for _, task := range s.status.Tasks {
		if task.ID != id || task.Attempt == nil {
			continue
		}
		if s.missing {
			return nil, nil
		}
		if s.mismatch {
			task.Output = "different durable evidence"
		}
		return []AttemptRecord{{Task: task}}, nil
	}
	return nil, nil
}

func TestWorkflowRepairPauseRequiresCompleteQuiescentEvidence(t *testing.T) {
	for _, scenario := range []string{"valid", "unknown", "unstopped", "cancelled", "active_peer", "old_registration", "missing_history", "mismatched_history", "history_error", "provider_error", "wrong_candidate", "generation_one", "terminal"} {
		t.Run(scenario, func(t *testing.T) {
			e, base, _ := repairEngine(t)
			s := &workflowPauseEvidenceStore{workflowRepairEngineStore: base}
			e.store = s
			sentinel := errors.New("history read failed")
			switch scenario {
			case "unknown":
				s.status.Tasks[1].State = Unknown
			case "unstopped":
				s.status.Tasks[1].Stopped = false
			case "cancelled":
				s.status.Tasks[1].State = Cancelled
			case "active_peer":
				s.status.Tasks[2].State = Running
				s.status.Tasks[2].Attempt, _ = newAttemptIdentity()
			case "old_registration":
				identity := attemptIdentity(s.status.Tasks[0])
				identity.Fence++
				e.running[s.status.Tasks[0].ID] = execution{attempt: identity}
			case "missing_history":
				s.missing = true
			case "mismatched_history":
				s.mismatch = true
			case "history_error":
				s.failure = sentinel
			case "provider_error":
				s.status.Tasks[1].Review = nil
			case "wrong_candidate":
				s.status.Tasks[1].Review.Commit = strings.Repeat("d", 40)
			case "generation_one":
				s.status.Run.Generation = 1
			case "terminal":
				s.status.Run.State = Failed
			}
			before, changed := s.status, e.changed
			paused, err := e.pauseWorkflowForRepair(context.Background(), s.status)
			if scenario == "valid" {
				if err != nil || !paused || s.status.Run.State != RepairPending || s.status.Run.Generation != 0 || s.status.Run.Revision != before.Run.Revision+1 || e.changed == changed {
					t.Fatalf("valid failure did not durably pause: %+v %v", s.status.Run, err)
				}
				if !reflect.DeepEqual(before.Tasks, s.status.Tasks) || len(e.running) != 0 {
					t.Fatal("pause changed task evidence or launched execution")
				}
				progress, done, err := e.advanceWorkflow(context.Background(), context.Background(), before.Run.Scope.Owner, before.Run.ID)
				if err != nil || progress || done {
					t.Fatalf("paused original generation advanced: %v %v %v", progress, done, err)
				}
			} else {
				if paused || !reflect.DeepEqual(before, s.status) || e.changed != changed || (scenario == "history_error" && !errors.Is(err, sentinel)) || (scenario != "history_error" && err != nil) {
					t.Fatalf("uncertain failure authorized pause or hid storage failure: %v %v", paused, err)
				}
			}
		})
	}
}
