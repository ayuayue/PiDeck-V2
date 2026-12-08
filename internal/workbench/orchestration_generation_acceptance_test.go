//go:build !js && !android && !ios

package workbench

import (
	"os/exec"
	"strings"
	"testing"
)

func TestAcceptanceGenerationUsesCurrentCandidateRef(t *testing.T) {
	for _, mode := range []string{"publish", "missing_ref", "changed_ref", "wrong_attempt", "old_review_generation"} {
		t.Run(mode, func(t *testing.T) {
			f, status := acceptanceGitFixture(t)
			oldCommit := status.Tasks[0].Artifact.Commit
			writer := repairHostTask(status.Tasks[0], 2)
			writer.InputCommit = f.base
			tree, base, err := prepareDelegationWorkspace(f.ctx, f.data, writer)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = exec.Command("git", "-C", f.repo, "worktree", "remove", "--force", tree).Run() })
			candidateWrite(t, tree, "source.txt", "repaired and reviewed candidate\n")
			artifact, err := captureDelegationCandidate(f.ctx, f.data, writer, tree, base, f.writer)
			if err != nil {
				t.Fatal(err)
			}
			writer.Artifact = artifact
			status.Run.Generation = 1
			status.Tasks[0] = writer
			for i := 1; i < len(status.Tasks); i++ {
				task := &status.Tasks[i]
				task.Generation = 1
				task.InputArtifact, task.InputCommit = artifact, artifact.Commit
				task.Verification.Commit, task.Verification.Tree = artifact.Commit, artifact.OutputTree
				if task.Review != nil {
					task.Review.Commit, task.Review.Tree = artifact.Commit, artifact.OutputTree
				}
			}
			proposal, diff, err := prepareAcceptance(f.ctx, status)
			if err != nil || !strings.Contains(diff, "repaired and reviewed candidate") {
				t.Fatalf("current generation not reviewable: %v", err)
			}
			intent := testAcceptanceIntent(status, proposal)
			ref := "refs/pideck/orchestration/" + writer.ID + "-" + writer.Attempt.ID
			switch mode {
			case "missing_ref":
				candidateTestGit(t, f.repo, "update-ref", "-d", ref)
			case "changed_ref":
				candidateTestGit(t, f.repo, "update-ref", ref, oldCommit)
			case "wrong_attempt":
				status.Tasks[0].Attempt.ID = strings.Repeat("c", 32)
			case "old_review_generation":
				status.Tasks[1].Generation = 0
			}
			err = publishAcceptance(f.ctx, status, intent)
			if mode == "publish" {
				if err != nil || candidateTestGit(t, f.repo, "rev-parse", proposal.TargetRef) != artifact.Commit {
					t.Fatalf("current generation was not published: %v", err)
				}
			} else {
				if err == nil {
					t.Fatal("changed generation evidence authorized publication")
				}
				if candidateTestGit(t, f.repo, "for-each-ref", "--format=%(refname)", proposal.TargetRef) != "" {
					t.Fatal("rejected generation created an acceptance branch")
				}
			}
			if candidateTestGit(t, f.repo, "rev-parse", "refs/pideck/orchestration/"+f.task.ID) != oldCommit ||
				candidateTestGit(t, f.repo, "rev-parse", "HEAD") != f.base || candidateTestGit(t, f.repo, "status", "--porcelain") != "" {
				t.Fatal("acceptance changed old evidence or caller checkout")
			}
		})
	}
}
