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

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui/chat"

	"example.com/pideck/internal/orchestration"
)

func workflowRepairResumeFixture(t *testing.T) (*app, *nsgotest.App, *session, time.Time) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("PIDECK_V2_HOME", home)
	t.Setenv("PIDECK_V2_PI_CONFIG", t.TempDir())
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(`{"version":1,"scanPi":false,"telemetryEnabled":false,"autoModelCatalog":false}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(configWrites.Wait)
	t.Cleanup(sessionDraftWrites.Wait)
	t.Cleanup(acpArchiveWrites.Wait)
	project := t.TempDir()
	var a *app
	var parent *session
	start := time.Now()
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		a = newApp(cx)
		a.addWorkspace(project)
		a.trustProject(a.workspaceOf(project))
		parent = a.blankSession(newSessionID(), a.workspaceOf(project), "Repair parent")
		parent.turns.Set([]turn{{ID: "original-turn", Start: start, Status: chat.Running}})
		a.workflows.project.Set(project)
		return a.workflowsPane()
	}, nsgotest.Size(1000, 800))
	t.Cleanup(a.closeDiag)
	t.Cleanup(a.orchestration.close)
	return a, screen, parent, start
}

func TestWorkflowRepairDesktopResumeRejectsStaleAuthority(t *testing.T) {
	for _, mode := range []string{"changed_turn", "ended_turn", "untrusted", "revision", "expired_desktop", "cancelled", "restart"} {
		t.Run(mode, func(t *testing.T) {
			a, screen, parent, start := workflowRepairResumeFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			engine, store, err := a.orchestration.open()
			if err != nil {
				t.Fatal(err)
			}
			owner := parent.ID
			if mode == "expired_desktop" {
				owner = desktopWorkflowOwner
			}
			scope := orchestration.Scope{Owner: owner, Project: parent.WS, Grant: "original-turn", Deadline: start.Add(time.Hour)}
			if mode == "expired_desktop" {
				scope.Deadline = time.Now().Add(400 * time.Millisecond)
			}
			run := seedRepairPlanHost(t, ctx, store, scope)
			if _, err := engine.StageWorkflowRepair(ctx, scope, run.ID, orchestration.WorkflowRepairRequest{
				RequestID: "stage-once", ExpectedRevision: run.Revision, FailedTaskID: "reviewer",
			}); err != nil {
				t.Fatal(err)
			}
			screen.Post(func() { a.workflows.run.Set(workflowRef{parent.WS, owner, run.ID}) })
			screen.WaitFor("id:workflow-repair-resume", 3*time.Second)
			if screen.Exists("id:workflow-repair-stage") || screen.Exists("id:workflow-repair-plan-reviewer") {
				t.Fatal("staged repair still offers another admission")
			}
			switch mode {
			case "changed_turn":
				screen.Post(func() { parent.turns.Set([]turn{{ID: "new-turn", Start: start, Status: chat.Running}}) })
			case "ended_turn":
				screen.Post(func() { parent.turns.Set([]turn{{ID: "original-turn", Start: start, Status: chat.Completed}}) })
			case "untrusted":
				screen.Post(func() { a.untrustProject(a.workspaceOf(parent.WS)) })
			case "revision":
				current, err := store.GetWorkflow(ctx, owner, run.ID)
				if err != nil {
					t.Fatal(err)
				}
				current.Revision++
				if err := store.SaveWorkflow(ctx, current); err != nil {
					t.Fatal(err)
				}
			case "expired_desktop":
				screen.WaitUntil(time.Second, func() bool { return !time.Now().Before(scope.Deadline) })
			case "cancelled":
				if _, err := engine.CancelWorkflow(ctx, owner, run.ID); err != nil {
					t.Fatal(err)
				}
			case "restart":
				if err := engine.Close(ctx); err != nil {
					t.Fatal(err)
				}
				a.orchestration.mu.Lock()
				a.orchestration.engine, a.orchestration.store = nil, nil
				a.orchestration.mu.Unlock()
				_, store, err = a.orchestration.open()
				if err != nil {
					t.Fatal(err)
				}
			}
			screen.Settle()
			before := repairStageSnapshot(t, ctx, store, owner, run)
			var sessions int
			screen.Post(func() { sessions = len(a.byID) })
			screen.Settle()
			screen.Press("id:workflow-repair-resume")
			screen.WaitUntil(3*time.Second, func() bool { return !a.workflows.busy.GetUntracked() })
			if repairStageSnapshot(t, ctx, store, owner, run) != before || strings.TrimSpace(screen.Find("id:workflow-repair-resume-error").Text) == "" {
				t.Fatal("rejected resume changed evidence or lost its visible error")
			}
			screen.Post(func() {
				if sessions != len(a.byID) {
					t.Error("rejected resume started a session")
				}
			})
			screen.Settle()
		})
	}
}

func TestWorkflowRepairDesktopResumeRunsOnce(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("candidate natural completion evidence requires Windows")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	for _, mode := range []string{"desktop", "parent", "navigate_away"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("PIDECK_FAKE_ACP", "1")
			t.Setenv("PIDECK_FAKE_ACP_UI", "1")
			t.Setenv("PIDECK_FAKE_ACP_PERMISSION", "0")
			t.Setenv("PIDECK_FAKE_ACP_CODE", "1")
			t.Setenv("PIDECK_FAKE_ACP_REVIEW_REJECT", "1")
			a, screen, parent, _ := workflowRepairResumeFixture(t)
			repo := parent.WS
			candidateTestGit(t, repo, "init")
			candidateTestGit(t, repo, "config", "user.name", "PiDeck Test")
			candidateTestGit(t, repo, "config", "user.email", "test@example.invalid")
			candidateWrite(t, repo, "source.txt", "original")
			candidateTestGit(t, repo, "add", "source.txt")
			candidateTestGit(t, repo, "commit", "-m", "base")
			base := candidateTestGit(t, repo, "rev-parse", "HEAD")
			preset, _ := json.Marshal(map[string]any{"presets": []acpPreset{{ID: "fake-repair", Name: "Test ACP", Command: os.Args[0], Args: []string{"-test.run=^TestFakeACPAgent$"}}}})
			candidateWrite(t, a.acpDir(), "repair-test.json", string(preset))
			ctx, cancel := context.WithTimeout(context.Background(), 65*time.Second)
			defer cancel()
			agent := orchestration.AgentSpec{Selection: orchestration.Selection{Backend: "acp", Instance: "fake-repair", Model: "opus"}}
			request := orchestration.WorkflowRequest{RequestID: "desktop-repair", Template: "implement_review", Prompt: "Update source.txt",
				Implementation: &agent, CodePaths: []string{"source.txt"}, Reviewers: []orchestration.AgentSpec{agent}, Summary: agent, TimeoutSeconds: 60}
			owner := parent.ID
			if mode == "desktop" {
				owner = desktopWorkflowOwner
				screen.Post(func() { a.startDesktopWorkflow(repo, request) })
				screen.WaitUntil(10*time.Second, func() bool { return !a.workflows.busy.GetUntracked() && a.workflows.run.GetUntracked().id != "" })
			} else {
				result := callRepairMCP(t, a, screen, ctx, parent, "orchestration_workflow_start", request)
				if result.IsError {
					t.Fatalf("start failed: %+v", result.Content)
				}
				raw, _ := json.Marshal(result.StructuredContent)
				var status orchestration.WorkflowStatus
				if err := json.Unmarshal(raw, &status); err != nil {
					t.Fatal(err)
				}
				screen.Post(func() { a.workflows.run.Set(workflowRef{repo, owner, status.Run.ID}) })
				screen.Settle()
			}
			ref := a.workflows.run.GetUntracked()
			engine, store, err := a.orchestration.open()
			if err != nil {
				t.Fatal(err)
			}
			var status orchestration.WorkflowStatus
			readStatus := func() {
				t.Helper()
				status, err = engine.WorkflowStatus(ctx, owner, ref.id)
				if err != nil {
					t.Fatal(err)
				}
			}
			screen.WaitUntil(20*time.Second, func() bool {
				readStatus()
				return status.Run.State == orchestration.RepairPending || status.Run.State.Terminal()
			})
			if status.Run.State != orchestration.RepairPending || status.Run.Generation != 0 || screen.Exists("id:workflow-repair-resume") {
				t.Fatalf("original failure did not pause before admission: %+v", status.Run)
			}
			old := status
			oldHistory, err := store.Attempts(ctx, owner, old.Tasks[0].ID, 0, 10)
			if err != nil {
				t.Fatal(err)
			}
			// Polling only refreshes the UI; it must not grant recovery.
			screen.Advance(2 * time.Second)
			screen.WaitFor("id:workflow-repair-plan-"+old.Tasks[1].ID, 3*time.Second)
			screen.Press("id:workflow-repair-plan-" + old.Tasks[1].ID)
			screen.WaitFor("id:workflow-repair-stage", 3*time.Second)
			screen.Press("id:workflow-repair-stage")
			screen.WaitFor("id:workflow-repair-resume", 3*time.Second)
			readStatus()
			if status.Run.State != orchestration.RepairPending || status.Run.Resume != nil {
				t.Fatal("opening the resume control dispatched work")
			}
			t.Setenv("PIDECK_FAKE_ACP_REVIEW_REJECT", "0")
			screen.Press("id:workflow-repair-resume")
			if screen.Enabled("id:workflow-repair-resume") {
				t.Fatal("resume remained clickable while admission was in progress")
			}
			if mode == "navigate_away" {
				screen.Press("id:workflow-back-history")
			}
			screen.WaitUntil(25*time.Second, func() bool { readStatus(); return status.Run.State.Terminal() })
			if status.Run.State != orchestration.Completed || status.Run.Generation != 1 || status.Run.Resume == nil || status.Run.BaseCommit != base {
				t.Fatalf("UI resume did not complete the admitted generation: %+v", status)
			}
			writer := status.Tasks[0]
			history, err := store.Attempts(ctx, owner, writer.ID, 0, 10)
			if err != nil || len(history) != 2 || !reflect.DeepEqual(oldHistory[0], history[0]) || writer.Attempt.Number != 2 ||
				writer.SessionID == old.Tasks[0].SessionID || writer.Workspace == old.Tasks[0].Workspace || writer.BaseCommit != base || !writer.Configuration.Confirmed {
				t.Fatalf("resume repeated execution or lost isolated history: %+v %v", writer, err)
			}
			before := repairStageSnapshot(t, ctx, store, owner, status.Run)
			screen.Post(func() {
				a.workflows.run.Set(workflowRef{})
				a.workflows.run.Set(ref)
				a.workflows.refresh.Update(func(n uint64) uint64 { return n + 1 })
			})
			screen.WaitForGone("id:workflow-repair-resume", 3*time.Second)
			if before != repairStageSnapshot(t, ctx, store, owner, status.Run) {
				t.Fatal("reopening completed details replayed recovery")
			}
			if data, err := os.ReadFile(filepath.Join(repo, "source.txt")); err != nil || string(data) != "original" {
				t.Fatal("UI recovery changed the parent checkout")
			}
		})
	}
}
