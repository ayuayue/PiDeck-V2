//go:build !js && !android && !ios

package workbench

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui/chat"

	"example.com/pideck/internal/orchestration"
)

func TestWorkflowRepairDesktopPreflightAndStage(t *testing.T) {
	for _, mode := range []string{"desktop", "parent", "changed_turn", "untrusted", "changed_revision", "ended_preflight", "navigate_away"} {
		t.Run(mode, func(t *testing.T) {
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
				return a.workflowsPane()
			}, nsgotest.Size(1000, 800))
			t.Cleanup(a.closeDiag)
			t.Cleanup(a.orchestration.close)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			_, store, err := a.orchestration.open()
			if err != nil {
				t.Fatal(err)
			}
			owner := parent.ID
			if mode == "desktop" {
				owner = desktopWorkflowOwner
			}
			scope := orchestration.Scope{Owner: owner, Project: project, Grant: "original-turn", Deadline: start.Add(time.Hour)}
			run := seedRepairPlanHost(t, ctx, store, scope)
			before := repairStageSnapshot(t, ctx, store, owner, run)
			oldHistory, err := store.Attempts(ctx, owner, "reviewer", 0, 10)
			if err != nil {
				t.Fatal(err)
			}
			var sessions int
			screen.Post(func() {
				sessions = len(a.byID)
				a.workflows.project.Set(project)
				a.workflows.run.Set(workflowRef{project, owner, run.ID})
			})
			screen.WaitFor("id:workflow-repair-plan-reviewer", 3*time.Second)
			if mode == "ended_preflight" {
				screen.Post(func() { parent.turns.Set([]turn{{ID: "original-turn", Start: start, Status: chat.Completed}}) })
				screen.Settle()
			}
			screen.Press("id:workflow-repair-plan-reviewer")
			if mode == "ended_preflight" {
				screen.WaitUntil(3*time.Second, func() bool { return !a.workflows.busy.GetUntracked() })
				if screen.Exists("id:workflow-repair-stage") || screen.Find("id:workflow-repair-error").Text == "" ||
					before != repairStageSnapshot(t, ctx, store, owner, run) {
					t.Fatal("ended parent turn authorized preflight or lost its error")
				}
				return
			}
			screen.WaitFor("id:workflow-repair-stage", 3*time.Second)
			if !screen.Exists("text:额外尝试：2") || before != repairStageSnapshot(t, ctx, store, owner, run) {
				t.Fatal("preflight did not show the bounded plan or changed durable evidence")
			}
			switch mode {
			case "changed_turn":
				screen.Post(func() { parent.turns.Set([]turn{{ID: "new-turn", Start: start, Status: chat.Running}}) })
			case "untrusted":
				screen.Post(func() { a.untrustProject(a.workspaceOf(project)) })
			case "changed_revision":
				run.Revision++
				if err := store.SaveWorkflow(ctx, run); err != nil {
					t.Fatal(err)
				}
			}
			screen.Settle()
			beforeStage := repairStageSnapshot(t, ctx, store, owner, run)
			screen.Press("id:workflow-repair-stage")
			if mode == "navigate_away" {
				screen.Press("id:workflow-back-history")
			}
			screen.WaitUntil(3*time.Second, func() bool { return !a.workflows.busy.GetUntracked() })
			current, err := store.GetWorkflow(ctx, owner, run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "desktop" || mode == "parent" || mode == "navigate_away" {
				if current.Generation != 1 || current.State != orchestration.RepairPending || current.Resume != nil {
					t.Fatalf("staging unexpectedly executed or failed: %+v", current)
				}
				screen.WaitForGone("id:workflow-repair-controls", 3*time.Second)
				for _, node := range current.Nodes {
					task, err := store.Get(ctx, owner, node.TaskID)
					if err != nil || task.Attempt != nil || task.SessionID != "" || task.State != orchestration.Pending {
						t.Fatalf("staging started a task: %+v, %v", task, err)
					}
				}
			} else {
				if beforeStage != repairStageSnapshot(t, ctx, store, owner, run) {
					t.Fatal("rejected save changed durable evidence")
				}
				if strings.TrimSpace(screen.Find("id:workflow-repair-error").Text) == "" {
					t.Fatal("rejected save has no visible error")
				}
			}
			afterHistory, err := store.Attempts(ctx, owner, "reviewer", 0, 10)
			if err != nil || !reflect.DeepEqual(afterHistory, oldHistory) {
				t.Fatal("UI staging changed old attempt evidence")
			}
			screen.Post(func() {
				if len(a.byID) != sessions {
					t.Error("preflight or staging started a session")
				}
			})
			screen.Settle()
		})
	}
}
