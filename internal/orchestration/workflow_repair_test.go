//go:build !js && !android && !ios

package orchestration

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func repairFixture(t *testing.T) WorkflowStatus {
	t.Helper()
	now := time.Now().UTC()
	scope := Scope{Owner: "owner", Grant: "turn", Project: "repo", Deadline: now.Add(time.Hour)}
	base, commit, tree := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)
	artifact := &CodeArtifact{ID: "writer", TaskID: "writer", InputCommit: base, InputTree: base, Commit: commit, OutputTree: tree, CandidateOnly: true, StopEvidence: CandidateStopEvidence, Paths: []string{"src/main.go"}}
	effective := &Selection{Backend: "pi", Provider: "provider", Model: "frozen"}
	writerID, _ := newAttemptIdentity()
	reviewID, _ := newAttemptIdentity()
	writer := Task{ID: "writer", Revision: 3, Scope: scope, WorkflowID: "run", State: Completed, Role: "implement", Attempt: writerID, InputCommit: base, BaseCommit: base, Deadline: scope.Deadline, Stopped: true, Configuration: Configuration{Confirmed: true, Effective: effective}, CodePaths: []string{"src"}, Artifact: artifact}
	review := Task{ID: "reviewer", Revision: 4, Scope: scope, WorkflowID: "run", State: Failed, Role: "review", Attempt: reviewID, InputCommit: commit, BaseCommit: commit, Deadline: scope.Deadline, Stopped: true, Configuration: writer.Configuration, InputArtifact: artifact, Verification: &Verification{Check: CandidateCheck, DefinitionHash: CandidateCheckHash(), ArtifactID: artifact.ID, Commit: commit, Tree: tree, Passed: true}, Review: &ReviewResult{SchemaVersion: "review.v1", ArtifactID: artifact.ID, Commit: commit, Tree: tree, Summary: "fix required", Verdict: "request_changes", Findings: []ReviewFinding{}}}
	summary := Task{ID: "summary", Revision: 1, Scope: scope, WorkflowID: "run", State: Pending, Role: "summary", Deadline: scope.Deadline}
	return WorkflowStatus{Run: Workflow{ID: "run", Revision: 1, Scope: scope, State: Running, Template: "implement_review", BaseCommit: base, Deadline: scope.Deadline, Nodes: []WorkflowNode{{ID: "implement", TaskID: writer.ID}, {ID: "review-1", TaskID: review.ID, DependsOn: []string{"implement"}}, {ID: "summary", TaskID: summary.ID, DependsOn: []string{"review-1"}, Always: true}}}, Tasks: []Task{writer, review, summary}}
}

func TestWorkflowRepairPlanBindsFullEvidenceAndTransitiveConsumers(t *testing.T) {
	status := repairFixture(t)
	status.Tasks[1].Output = strings.Repeat("evidence", 4000)
	before := status.Tasks[1].Output
	plan, err := PrepareWorkflowRepair(status.Run.Scope, status, "reviewer", time.Now())
	if err != nil || !reflect.DeepEqual(plan.AffectedNodes, []string{"implement", "review-1", "summary"}) || plan.AdditionalAttempts != 2 || plan.Snapshot.Tasks[1].Output != before || status.Tasks[1].Output != before {
		t.Fatalf("lost repair evidence or affected closure: %+v %v", plan, err)
	}
	status.Tasks[1].Review.Verdict = "approve"
	status.Tasks[1].Review.Findings = []ReviewFinding{{Severity: "blocking", Message: "must fix"}}
	if _, err := PrepareWorkflowRepair(status.Run.Scope, status, "reviewer", time.Now()); err != nil {
		t.Fatalf("valid blocking finding rejected: %v", err)
	}
}

func TestWorkflowRepairPlanRequiresCandidateBoundOrdinaryCheckFailure(t *testing.T) {
	status := repairFixture(t)
	check := &status.Tasks[1]
	check.Role, check.Review, check.Workspace = "verify", nil, "check-workspace"
	definition := testProjectCheck()
	check.Check = &definition
	check.CheckApproval = &CheckApproval{EnvHash: strings.Repeat("a", 64), ApprovedAt: time.Now().UTC()}
	check.CheckApproval.BindingHash = CheckApprovalHash(*check, check.Workspace, check.CheckApproval.EnvHash)
	check.CheckResult = &CheckResult{CheckID: definition.ID, DefinitionHash: definition.Hash(), ArtifactID: check.InputArtifact.ID, Commit: check.InputArtifact.Commit, Tree: check.InputArtifact.OutputTree, ApprovalHash: check.CheckApproval.BindingHash, StartedAt: time.Now().UTC().Add(-time.Second), FinishedAt: time.Now().UTC(), ExitCode: 1, Error: "exit status 1"}
	if _, err := PrepareWorkflowRepair(status.Run.Scope, status, check.ID, time.Now()); err != nil {
		t.Fatalf("ordinary failed check rejected: %v", err)
	}
	record, next, err := PrepareWorkflowGeneration(status.Run.Scope, status, WorkflowRepairRequest{RequestID: "repair-check", ExpectedRevision: status.Run.Revision, FailedTaskID: check.ID}, time.Now())
	if err != nil || next.Tasks[1].Check == nil || next.Tasks[1].CheckApproval != nil || next.Tasks[1].CheckResult != nil ||
		record.Plan.Snapshot.Tasks[1].CheckApproval == nil || record.Plan.Snapshot.Tasks[1].CheckResult == nil {
		t.Fatalf("check definition changed or old approval survived invalidation: %+v %v", next, err)
	}
	for _, field := range []string{"timeout", "cancelled", "truncated", "approval", "candidate", "not_started", "passed"} {
		t.Run(field, func(t *testing.T) {
			result := *check.CheckResult
			bad := status
			bad.Tasks = append([]Task(nil), status.Tasks...)
			bad.Tasks[1].CheckResult = &result
			switch field {
			case "timeout":
				result.TimedOut = true
			case "cancelled":
				result.Cancelled = true
			case "truncated":
				result.Truncated = true
			case "approval":
				result.ApprovalHash = "other"
			case "candidate":
				result.Commit = strings.Repeat("d", 40)
			case "not_started":
				result.StartedAt = time.Time{}
			case "passed":
				result.Passed = true
			}
			if _, err := PrepareWorkflowRepair(bad.Run.Scope, bad, check.ID, time.Now()); err == nil {
				t.Fatal("accepted uncertain or mismatched failure")
			}
		})
	}
}

func TestWorkflowRepairPlanRejectsUnsafeOrStaleInputs(t *testing.T) {
	cases := map[string]func(*WorkflowStatus){
		"terminal":               func(s *WorkflowStatus) { s.Run.State = Failed },
		"stopping":               func(s *WorkflowStatus) { s.Run.State = Stopping },
		"accepted":               func(s *WorkflowStatus) { s.Run.Acceptance = &Acceptance{} },
		"unknown":                func(s *WorkflowStatus) { s.Tasks[1].State = Unknown },
		"unstopped":              func(s *WorkflowStatus) { s.Tasks[1].Stopped = false },
		"active_consumer":        func(s *WorkflowStatus) { s.Tasks[2].State = Running; s.Tasks[2].Attempt, _ = newAttemptIdentity() },
		"cancelled":              func(s *WorkflowStatus) { s.Tasks[1].State = Cancelled },
		"missing_identity":       func(s *WorkflowStatus) { s.Tasks[1].Attempt = nil },
		"duplicate_identity":     func(s *WorkflowStatus) { s.Tasks[1].Attempt = s.Tasks[0].Attempt },
		"foreign_task":           func(s *WorkflowStatus) { s.Tasks[1].Scope.Owner = "foreign" },
		"cycle":                  func(s *WorkflowStatus) { s.Run.Nodes[1].DependsOn = []string{"summary"} },
		"duplicate_node":         func(s *WorkflowStatus) { s.Run.Nodes[2].ID = "review-1" },
		"unrelated_consumer":     func(s *WorkflowStatus) { s.Run.Nodes[2].DependsOn = nil },
		"wrong_base":             func(s *WorkflowStatus) { s.Tasks[0].BaseCommit = strings.Repeat("d", 40) },
		"old_stop_evidence":      func(s *WorkflowStatus) { s.Tasks[0].Artifact.StopEvidence = "root_process_exit" },
		"wrong_candidate":        func(s *WorkflowStatus) { s.Tasks[1].Review.Commit = strings.Repeat("d", 40) },
		"invalid_review":         func(s *WorkflowStatus) { s.Tasks[1].Review.Findings = nil },
		"approved_review":        func(s *WorkflowStatus) { s.Tasks[1].Review.Verdict = "approve" },
		"failed_hard_check":      func(s *WorkflowStatus) { s.Tasks[1].Verification.Passed = false },
		"stale_pending_evidence": func(s *WorkflowStatus) { s.Tasks[2].CheckApproval = &CheckApproval{} },
		"stale_pending_output":   func(s *WorkflowStatus) { s.Tasks[2].Output = "old execution" },
		"stale_pending_base":     func(s *WorkflowStatus) { s.Tasks[2].BaseCommit = strings.Repeat("a", 40) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			status := repairFixture(t)
			mutate(&status)
			if _, err := PrepareWorkflowRepair(status.Run.Scope, status, "reviewer", time.Now()); err == nil {
				t.Fatal("accepted unsafe repair")
			}
		})
	}
	for _, field := range []string{"owner", "grant", "project", "deadline"} {
		t.Run("scope_"+field, func(t *testing.T) {
			status := repairFixture(t)
			scope := status.Run.Scope
			switch field {
			case "owner":
				scope.Owner = "other"
			case "grant":
				scope.Grant = "other"
			case "project":
				scope.Project = "other"
			case "deadline":
				scope.Deadline = scope.Deadline.Add(time.Minute)
			}
			if _, err := PrepareWorkflowRepair(scope, status, "reviewer", time.Now()); err == nil {
				t.Fatal("accepted different authorization")
			}
		})
	}
	status := repairFixture(t)
	status.Tasks[0].Attempt.Number = 2
	if _, err := PrepareWorkflowRepair(status.Run.Scope, status, "reviewer", time.Now()); !errors.Is(err, ErrBudget) {
		t.Fatalf("attempt cap: %v", err)
	}
	status = repairFixture(t)
	if _, err := PrepareWorkflowRepair(status.Run.Scope, status, "reviewer", status.Run.Deadline); err == nil {
		t.Fatal("accepted expired repair")
	}
}
