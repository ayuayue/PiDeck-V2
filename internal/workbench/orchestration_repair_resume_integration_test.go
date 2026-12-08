//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/orchestration"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestDelegationMCPRepairResumeRunsFreshGenerationAndReapprovesCheck(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("candidate natural completion evidence requires Windows")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	t.Setenv("PIDECK_V2_PI_CONFIG", t.TempDir())
	t.Setenv("PIDECK_FAKE_ACP", "1")
	t.Setenv("PIDECK_FAKE_ACP_UI", "1")
	t.Setenv("PIDECK_FAKE_ACP_PERMISSION", "0")
	t.Setenv("PIDECK_FAKE_ACP_CODE", "1")
	t.Setenv("PIDECK_FAKE_ACP_REVIEW_REJECT", "1")
	a, screen, parent, _, _ := orchestrationFixture(t)
	repo := parent.WS
	candidateTestGit(t, repo, "init")
	candidateTestGit(t, repo, "config", "user.name", "PiDeck Test")
	candidateTestGit(t, repo, "config", "user.email", "test@example.invalid")
	candidateWrite(t, repo, "source.txt", "original")
	candidateTestGit(t, repo, "add", "source.txt")
	candidateTestGit(t, repo, "commit", "-m", "base")
	base := candidateTestGit(t, repo, "rev-parse", "HEAD")
	preset, err := json.Marshal(map[string]any{"presets": []acpPreset{{ID: "fake-repair", Name: "Test ACP", Command: os.Args[0], Args: []string{"-test.run=^TestFakeACPAgent$"}}}})
	if err != nil {
		t.Fatal(err)
	}
	candidateWrite(t, a.acpDir(), "repair-test.json", string(preset))
	check := orchestration.ProjectCheck{ID: "unit", Target: "local", Argv: []string{os.Args[0], "-test.run=^TestProjectCheckProcess$", "--", "pass"}, Scope: []string{"source.txt"}, TimeoutSeconds: 10, OutputLimit: 8192}
	registry, _ := json.Marshal(orchestration.CheckRegistry{SchemaVersion: "project_checks.v1", Projects: []orchestration.ProjectChecks{{Project: repo, Checks: []orchestration.ProjectCheck{check}}}})
	candidateWrite(t, a.dataDir, "orchestration/checks.json", string(registry))
	screen.Post(func() { parent.turns.Set([]turn{{ID: "repair-turn", Status: chat.Running, Start: time.Now()}}) })
	screen.Settle()
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Second)
	defer cancel()
	agent := orchestration.AgentSpec{Selection: orchestration.Selection{Backend: "acp", Instance: "fake-repair", Model: "opus"}}
	request := orchestration.WorkflowRequest{RequestID: "repair-code", Template: "implement_review", Prompt: "Update source.txt", Implementation: &agent,
		CodePaths: []string{"source.txt"}, Reviewers: []orchestration.AgentSpec{agent}, Summary: agent, CheckIDs: []string{"unit"}, TimeoutSeconds: 60}
	result := callRepairMCP(t, a, screen, ctx, parent, "orchestration_workflow_start", request)
	if result.IsError {
		t.Fatalf("start failed: %+v", result.Content)
	}
	raw, _ := json.Marshal(result.StructuredContent)
	var status orchestration.WorkflowStatus
	if err := json.Unmarshal(raw, &status); err != nil || len(status.Tasks) != 4 {
		t.Fatalf("start result: %s %v", raw, err)
	}
	engine, store, err := a.orchestration.open()
	if err != nil {
		t.Fatal(err)
	}
	readStatus := func() {
		t.Helper()
		var err error
		status, err = engine.WorkflowStatus(ctx, parent.ID, status.Run.ID)
		if err != nil {
			t.Fatal(err)
		}
	}
	approvals := 0
	approve := func() {
		screen.Post(func() {
			if ask := parent.showingAsk(); ask != nil && strings.HasPrefix(ask.ID, "project-check-") {
				if !strings.Contains(ask.Message, check.Hash()) {
					t.Error("approval omitted the frozen check definition")
				}
				approvals++
				a.chooseAskOption(parent, ask, askOption{Value: apptext.T("运行这次检查")})
			}
		})
		screen.Settle()
	}
	screen.WaitUntil(25*time.Second, func() bool {
		approve()
		readStatus()
		return status.Run.State == orchestration.RepairPending || status.Run.State.Terminal()
	})
	if status.Run.State != orchestration.RepairPending || status.Run.Generation != 0 || approvals != 1 || status.Tasks[2].Review == nil || status.Tasks[2].Review.Verdict != "request_changes" {
		t.Fatalf("initial generation did not pause on review: %+v", status)
	}
	old := status
	oldHistory := make([][]orchestration.AttemptRecord, len(old.Tasks))
	for i, task := range old.Tasks {
		oldHistory[i], err = store.Attempts(ctx, parent.ID, task.ID, 0, 10)
		if err != nil {
			t.Fatal(err)
		}
	}
	stage := delegationRepairStageInput{ID: old.Run.ID, RequestID: "stage-repair", ExpectedRevision: old.Run.Revision, FailedTaskID: old.Tasks[2].ID}
	staged := callRepairMCP(t, a, screen, ctx, parent, "orchestration_workflow_repair_stage", stage)
	if staged.IsError {
		t.Fatalf("stage failed: %+v", staged.Content)
	}
	// A changed parent HEAD cannot replace the frozen input of the repair.
	candidateWrite(t, repo, "later.txt", "after original admission")
	candidateTestGit(t, repo, "add", "later.txt")
	candidateTestGit(t, repo, "commit", "-m", "later parent change")
	t.Setenv("PIDECK_FAKE_ACP_REVIEW_REJECT", "0")
	input := delegationRepairResumeInput{ID: old.Run.ID, RequestID: "resume-repair", RepairRequestID: stage.RequestID, Generation: 1, ExpectedRevision: old.Run.Revision + 1}
	resumed := callRepairMCP(t, a, screen, ctx, parent, "orchestration_workflow_repair_resume", input)
	if resumed.IsError {
		t.Fatalf("resume failed: %+v", resumed.Content)
	}
	wantReceipt, _ := json.Marshal(resumed.StructuredContent)
	var receipt delegationRepairResumeReceipt
	if err := json.Unmarshal(wantReceipt, &receipt); err != nil || receipt.SchemaVersion != "workflow_repair_resume.v1" || receipt.Request.Generation != 1 || receipt.ResumedAt.IsZero() {
		t.Fatalf("invalid resume receipt: %s %v", wantReceipt, err)
	}
	var waiting bool
	screen.WaitUntil(20*time.Second, func() bool {
		screen.Post(func() {
			waiting = parent.showingAsk() != nil && strings.HasPrefix(parent.showingAsk().ID, "project-check-")
		})
		screen.Settle()
		readStatus()
		return waiting || status.Run.State.Terminal()
	})
	if !waiting || approvals != 1 || status.Tasks[1].CheckApproval != nil || status.Tasks[1].CheckResult != nil || status.Tasks[2].Attempt != nil {
		t.Fatalf("new check reused old approval or ran consumers: %+v", status)
	}
	writer, err := store.Get(ctx, parent.ID, old.Tasks[0].ID)
	if err != nil || writer.Generation != 1 || writer.BaseCommit != base || writer.SessionID == old.Tasks[0].SessionID || writer.Workspace == old.Tasks[0].Workspace ||
		writer.Attempt.Number != 2 || writer.Attempt.ID == old.Tasks[0].Attempt.ID || !writer.Configuration.Confirmed || len(writer.Reports) != 1 ||
		!strings.Contains(orchestration.ExecutionPrompt(writer), "Candidate needs correction") {
		t.Fatalf("repair writer lost isolated input or failure context: %+v %v", writer, err)
	}
	for i := 0; i < 2; i++ {
		duplicate := callRepairMCP(t, a, screen, ctx, parent, "orchestration_workflow_repair_resume", input)
		got, _ := json.Marshal(duplicate.StructuredContent)
		if duplicate.IsError || string(got) != string(wantReceipt) {
			t.Fatalf("active resume receipt changed: %s", got)
		}
	}
	screen.WaitUntil(25*time.Second, func() bool {
		approve()
		readStatus()
		return status.Run.State.Terminal()
	})
	if status.Run.State != orchestration.Completed || status.Run.Generation != 1 || approvals != 2 || status.Run.BaseCommit != base ||
		status.Tasks[1].CheckApproval == nil || status.Tasks[1].CheckApproval.BindingHash == old.Tasks[1].CheckApproval.BindingHash ||
		!status.Tasks[1].CheckApproval.ApprovedAt.After(old.Tasks[1].CheckApproval.ApprovedAt) || status.Tasks[1].Workspace == old.Tasks[1].Workspace ||
		orchestration.ValidateCheckResult(status.Tasks[1], status.Tasks[1].CheckResult) != nil || status.Tasks[2].Review.Verdict != "approve" {
		t.Fatalf("repair did not complete with fresh approval and review: %+v", status)
	}
	beforeReplay := repairStageSnapshot(t, ctx, store, parent.ID, status.Run)
	duplicate := callRepairMCP(t, a, screen, ctx, parent, "orchestration_workflow_repair_resume", input)
	gotReceipt, _ := json.Marshal(duplicate.StructuredContent)
	if duplicate.IsError || string(gotReceipt) != string(wantReceipt) || repairStageSnapshot(t, ctx, store, parent.ID, status.Run) != beforeReplay {
		t.Fatal("completed resume replay changed receipts, state or history")
	}
	for i, task := range status.Tasks {
		history, err := store.Attempts(ctx, parent.ID, task.ID, 0, 10)
		if err != nil || len(history) != len(oldHistory[i])+1 || (len(oldHistory[i]) != 0 && !reflect.DeepEqual(history[0], oldHistory[i][0])) ||
			task.SessionID == "" || task.Generation != 1 || !task.Stopped {
			t.Fatalf("repair changed old attempts or repeated execution for %s: %v", task.Role, err)
		}
	}
	if original, err := os.ReadFile(filepath.Join(repo, "source.txt")); err != nil || string(original) != "original" {
		t.Fatal("repair changed the parent checkout")
	}
}
