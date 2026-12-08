//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"example.com/pideck/internal/orchestration"
)

func TestDelegationGenerationStartsFreshConfiguredSession(t *testing.T) {
	t.Setenv("PIDECK_FAKE_ACP", "1")
	t.Setenv("PIDECK_FAKE_ACP_UI", "1")
	t.Setenv("PIDECK_FAKE_ACP_PERMISSION", "0")
	a, screen, parent, _, _ := orchestrationFixture(t)
	repo := parent.WS
	candidateTestGit(t, repo, "init")
	candidateTestGit(t, repo, "config", "user.name", "PiDeck Test")
	candidateTestGit(t, repo, "config", "user.email", "test@example.invalid")
	candidateWrite(t, repo, "source.txt", "original")
	candidateTestGit(t, repo, "add", "source.txt")
	candidateTestGit(t, repo, "commit", "-m", "base")
	base := candidateTestGit(t, repo, "rev-parse", "HEAD")
	if err := os.MkdirAll(a.acpDir(), 0700); err != nil {
		t.Fatal(err)
	}
	preset, err := json.Marshal(map[string]any{"presets": []acpPreset{{ID: "generation-test", Name: "Generation Test", Command: os.Args[0], Args: []string{"-test.run=^TestFakeACPAgent$"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.acpDir(), "generation-test.json"), preset, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	scope := orchestration.Scope{Owner: parent.ID, Grant: "generation-turn", Project: repo, Deadline: time.Now().Add(time.Minute)}
	config, err := orchestration.Resolve(scope, orchestration.Request{RequestID: "generation", Prompt: "Review source.txt", Selection: orchestration.Selection{Backend: "acp", Instance: "generation-test", Model: "opus"}}, nil, orchestration.Selection{})
	if err != nil {
		t.Fatal(err)
	}
	previous := orchestration.Task{ID: strings.Repeat("1", 32), Scope: scope, Configuration: config, Role: "review"}
	previous.Workspace, previous.BaseCommit, err = prepareDelegationWorkspace(ctx, a.dataDir, previous)
	if err != nil {
		t.Fatal(err)
	}
	previous.SessionID = "delegate-" + previous.ID
	var oldWorker *session
	var before int
	screen.Post(func() {
		oldWorker = a.blankSession(previous.SessionID, a.workspaceOf(repo), "Old execution")
		oldWorker.WS, oldWorker.Parent = previous.Workspace, parent.ID
		before = len(a.byID)
	})
	screen.Settle()
	candidateWrite(t, repo, "source.txt", "new caller commit")
	candidateTestGit(t, repo, "add", "source.txt")
	candidateTestGit(t, repo, "commit", "-m", "later")
	task := repairHostTask(previous, 2)
	task.InputCommit = base
	prepared := make(chan orchestration.Preparation, 4)
	done := make(chan orchestration.Result, 1)
	go func() {
		done <- (delegationExecutor{app: a}).Execute(ctx, task, func(p orchestration.Preparation) error {
			prepared <- p
			return nil
		})
	}()
	var result orchestration.Result
	screen.WaitUntil(20*time.Second, func() bool {
		select {
		case result = <-done:
			return true
		default:
			return false
		}
	})
	if result.Error != "" || !result.Stopped || !strings.Contains(result.Output, "hello") {
		t.Fatalf("generation worker failed: %+v", result)
	}
	if len(prepared) != 2 {
		t.Fatalf("expected workspace and configuration checkpoints, got %d", len(prepared))
	}
	first, confirmed := <-prepared, <-prepared
	executionID, err := delegationExecutionID(task)
	if err != nil {
		t.Fatal(err)
	}
	if first.SessionID != "delegate-"+executionID || first.SessionID == previous.SessionID || first.Workspace == previous.Workspace || first.BaseCommit != base || first.Effective != nil || confirmed.Effective == nil || confirmed.Effective.Model != "opus" {
		t.Fatalf("generation reused execution or skipped confirmation: %+v %+v", first, confirmed)
	}
	confirmed.Effective = nil
	if !reflect.DeepEqual(first, confirmed) || !reflect.DeepEqual(task.Configuration, config) {
		t.Fatal("configuration confirmation changed frozen preparation or request")
	}
	for _, tree := range []string{previous.Workspace, first.Workspace} {
		content, err := os.ReadFile(filepath.Join(tree, "source.txt"))
		if err != nil || string(content) != "original" {
			t.Fatalf("lost frozen input: %q %v", content, err)
		}
	}
	screen.Post(func() {
		worker := a.byID[first.SessionID]
		if a.byID[previous.SessionID] != oldWorker || len(oldWorker.turns.GetUntracked()) != 0 || worker == nil || worker == oldWorker || worker.orchestrationID != task.ID || len(a.byID) != before+1 {
			t.Error("generation replaced old session or launched duplicate worker")
		}
	})
	screen.Settle()
}
