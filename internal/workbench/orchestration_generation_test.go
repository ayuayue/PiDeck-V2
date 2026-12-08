//go:build !js && !android && !ios

package workbench

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"example.com/pideck/internal/orchestration"
)

func repairHostTask(task orchestration.Task, number int64) orchestration.Task {
	task.Generation = 1
	task.WorkflowID = strings.Repeat("a", 32)
	task.Attempt = &orchestration.AttemptIdentity{SchemaVersion: "attempt_identity.v1", ID: strings.Repeat("b", 32), Number: number, Fence: number}
	return task
}

func TestDelegationGenerationIdentityRejectsMalformedInputs(t *testing.T) {
	valid := repairHostTask(orchestration.Task{ID: strings.Repeat("1", 32), InputCommit: strings.Repeat("c", 40)}, 2)
	for _, number := range []int64{1, 2} {
		task := repairHostTask(valid, number)
		if number == 2 {
			task.Attempt.Fence = 7 // A resumed execution may inherit a higher fence.
		}
		want := task.ID + "-" + task.Attempt.ID
		if got, err := delegationExecutionID(task); err != nil || got != want || delegationTaskID("delegate-"+got) != task.ID {
			t.Fatalf("generation identity lost ownership: %s %v", got, err)
		}
	}
	for name, change := range map[string]func(*orchestration.Task){
		"missing_attempt":     func(t *orchestration.Task) { t.Attempt = nil },
		"attempt_schema":      func(t *orchestration.Task) { t.Attempt.SchemaVersion = "unknown" },
		"attempt_path":        func(t *orchestration.Task) { t.Attempt.ID = "../../outside" },
		"number":              func(t *orchestration.Task) { t.Attempt.Number = 3; t.Attempt.Fence = 3 },
		"fence":               func(t *orchestration.Task) { t.Attempt.Fence = 1 },
		"generation":          func(t *orchestration.Task) { t.Generation = 2 },
		"negative_generation": func(t *orchestration.Task) { t.Generation = -1 },
		"workflow":            func(t *orchestration.Task) { t.WorkflowID = "" },
		"workflow_path":       func(t *orchestration.Task) { t.WorkflowID = "../../outside" },
		"task":                func(t *orchestration.Task) { t.ID = "" },
		"task_path":           func(t *orchestration.Task) { t.ID = "../../outside" },
		"input":               func(t *orchestration.Task) { t.InputCommit = "HEAD" },
		"retry":               func(t *orchestration.Task) { t.Retry = &orchestration.RetryRequest{} },
	} {
		t.Run(name, func(t *testing.T) {
			task := repairHostTask(valid, 2)
			change(&task)
			if _, _, err := prepareDelegationWorkspace(context.Background(), t.TempDir(), task); err == nil || !strings.Contains(err.Error(), "invalid repair execution identity or frozen input") {
				t.Fatalf("invalid identity reached Git preparation: %v", err)
			}
		})
	}
}

func TestDelegationGenerationRetainsOldCandidateAndFrozenInput(t *testing.T) {
	f := newCandidateFixture(t)
	candidateWrite(t, f.tree, "source.txt", "old candidate\n")
	old, err := captureDelegationCandidate(f.ctx, f.data, f.task, f.tree, f.base, f.writer)
	if err != nil {
		t.Fatal(err)
	}
	candidateWrite(t, f.repo, "source.txt", "later caller commit\n")
	candidateTestGit(t, f.repo, "add", "source.txt")
	candidateTestGit(t, f.repo, "commit", "-m", "later")
	head := candidateTestGit(t, f.repo, "rev-parse", "HEAD")
	task := repairHostTask(f.task, 2)
	task.InputCommit = f.base
	tree, base, err := prepareDelegationWorkspace(f.ctx, f.data, task)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = exec.Command("git", "-C", f.repo, "worktree", "remove", "--force", tree).Run() })
	if tree == f.tree || filepath.Base(tree) != task.ID+"-"+task.Attempt.ID || base != f.base {
		t.Fatalf("generation reused old workspace or changed base: %s %s", tree, base)
	}
	if content, err := os.ReadFile(filepath.Join(tree, "source.txt")); err != nil || string(content) != "original\n" {
		t.Fatalf("generation did not materialize original input: %q %v", content, err)
	}
	if _, _, err := prepareDelegationWorkspace(f.ctx, f.data, task); err == nil {
		t.Fatal("existing execution workspace was reused")
	}
	if _, err := captureDelegationCandidate(f.ctx, f.data, task, f.tree, base, f.writer); err == nil {
		t.Fatal("repair captured the previous execution workspace")
	}
	if _, err := captureDelegationCandidate(f.ctx, f.data, task, tree, head, f.writer); err == nil {
		t.Fatal("repair captured a changed input base")
	}
	candidateWrite(t, tree, "source.txt", "repaired candidate\n")
	artifact, err := captureDelegationCandidate(f.ctx, f.data, task, tree, base, f.writer)
	if err != nil || orchestration.ValidateArtifact(task, artifact) != nil {
		t.Fatalf("repair candidate rejected: %v", err)
	}
	ref := "refs/pideck/orchestration/" + task.ID + "-" + task.Attempt.ID
	if artifact.ID != old.ID || artifact.TaskID != old.TaskID || artifact.Commit == old.Commit || artifact.InputCommit != f.base ||
		candidateTestGit(t, f.repo, "rev-parse", ref) != artifact.Commit || candidateTestGit(t, f.repo, "rev-parse", "refs/pideck/orchestration/"+f.task.ID) != old.Commit ||
		candidateTestGit(t, f.repo, "rev-parse", "HEAD") != head || candidateTestGit(t, f.repo, "status", "--porcelain") != "" {
		t.Fatal("repair replaced old evidence or changed caller checkout")
	}
	if content, err := os.ReadFile(filepath.Join(f.tree, "source.txt")); err != nil || string(content) != "old candidate\n" {
		t.Fatalf("old worktree changed: %q %v", content, err)
	}
	candidateWrite(t, tree, "source.txt", "later writer edit\n")
	if _, err := captureDelegationCandidate(f.ctx, f.data, task, tree, base, f.writer); err == nil {
		t.Fatal("repair candidate ref was overwritten")
	}
	consumer := repairHostTask(f.task, 1)
	consumer.ID, consumer.Role, consumer.InputCommit, consumer.InputArtifact = strings.Repeat("2", 32), "summary", artifact.Commit, artifact
	consumerTree, consumerBase, err := prepareDelegationWorkspace(f.ctx, f.data, consumer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = exec.Command("git", "-C", f.repo, "worktree", "remove", "--force", consumerTree).Run() })
	if filepath.Base(consumerTree) != consumer.ID+"-"+consumer.Attempt.ID || consumerBase != artifact.Commit {
		t.Fatal("newly reached step lost generation identity")
	}
	if content, err := os.ReadFile(filepath.Join(consumerTree, "source.txt")); err != nil || string(content) != "repaired candidate\n" {
		t.Fatalf("consumer read mutable writer output: %q %v", content, err)
	}
	if evidence, err := verifyDelegationCandidate(f.ctx, consumer, consumerTree); err != nil || !evidence.Passed {
		t.Fatalf("generation consumer verification failed: %v", err)
	}
}
