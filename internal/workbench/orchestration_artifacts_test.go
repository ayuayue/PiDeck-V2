//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"example.com/pideck/internal/orchestration"
)

type candidateFixture struct {
	repo, data, tree, base string
	task                   orchestration.Task
	ctx                    context.Context
	writer                 processContainment
}

// Git unit tests provide the already-stopped execution boundary; the Windows
// process regression exercises that boundary with a live detached descendant.
type candidateExitEvidence struct{ err error }

func (p candidateExitEvidence) prepareStop() error                  { return p.err }
func (p candidateExitEvidence) stop(ctx context.Context) error      { return p.wait(ctx) }
func (p candidateExitEvidence) completed(ctx context.Context) error { return p.wait(ctx) }
func (p candidateExitEvidence) wait(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return p.err
}

func candidateTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}
func candidateWrite(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}
func newCandidateFixture(t *testing.T) candidateFixture {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	f := candidateFixture{repo: t.TempDir(), data: t.TempDir(), writer: candidateExitEvidence{}}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	f.ctx = ctx
	candidateTestGit(t, f.repo, "init")
	candidateTestGit(t, f.repo, "config", "core.autocrlf", "false")
	candidateTestGit(t, f.repo, "config", "user.name", "PiDeck Test")
	candidateTestGit(t, f.repo, "config", "user.email", "test@example.invalid")
	candidateWrite(t, f.repo, "source.txt", "original\n")
	candidateWrite(t, f.repo, "delete.txt", "delete me\n")
	candidateTestGit(t, f.repo, "add", ".")
	candidateTestGit(t, f.repo, "commit", "-m", "base")
	f.task = orchestration.Task{ID: strings.Repeat("1", 32), Scope: orchestration.Scope{Project: f.repo}, Role: "implement", CodePaths: []string{"."}}
	var err error
	f.tree, f.base, err = prepareDelegationWorkspace(ctx, f.data, f.task)
	if err != nil {
		t.Fatal(err)
	}
	f.task.BaseCommit = f.base
	t.Cleanup(func() { _ = exec.Command("git", "-C", f.repo, "worktree", "remove", "--force", f.tree).Run() })
	return f
}
func TestDelegationCandidateRequiresContainedExitEvidence(t *testing.T) {
	for _, mode := range []string{"root_only", "unknown", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			f := newCandidateFixture(t)
			candidateWrite(t, f.tree, "source.txt", "not ready for capture\n")
			ctx := f.ctx
			switch mode {
			case "root_only":
				f.writer = nil
			case "unknown":
				f.writer = candidateExitEvidence{err: errors.New("missing lifetime member evidence")}
			case "cancelled":
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = cancelled
			}
			artifact, err := captureDelegationCandidate(ctx, f.data, f.task, f.tree, f.base, f.writer)
			if err == nil || artifact != nil {
				t.Fatalf("captured without exit evidence: artifact=%+v err=%v", artifact, err)
			}
			if mode == "unknown" && !strings.Contains(err.Error(), "missing lifetime member evidence") {
				t.Fatalf("lost stop failure: %v", err)
			}
			if candidateTestGit(t, f.repo, "for-each-ref", "--format=%(objectname)", "refs/pideck/orchestration/") != "" {
				t.Fatal("unconfirmed execution published a candidate ref")
			}
			entries, err := os.ReadDir(filepath.Dir(f.tree))
			if err != nil || len(entries) != 1 || entries[0].Name() != f.task.ID {
				t.Fatalf("rejected capture created scratch files: %v %v", entries, err)
			}
		})
	}
}

func TestDelegationCandidateSnapshotAndMaterialization(t *testing.T) {
	f := newCandidateFixture(t)
	candidateWrite(t, f.tree, "source.txt", "staged\n")
	candidateTestGit(t, f.tree, "add", "source.txt")
	indexBefore := candidateTestGit(t, f.tree, "diff", "--cached", "--binary")
	candidateWrite(t, f.tree, "source.txt", "actual candidate\n")
	candidateWrite(t, f.tree, "nested/new.txt", "new\n")
	if err := os.Remove(filepath.Join(f.tree, "delete.txt")); err != nil {
		t.Fatal(err)
	}
	artifact, err := captureDelegationCandidate(f.ctx, f.data, f.task, f.tree, f.base, f.writer)
	if err != nil {
		t.Fatal(err)
	}
	if err = orchestration.ValidateArtifact(f.task, artifact); err != nil {
		t.Fatal(err)
	}
	if len(artifact.Paths) != 3 || candidateTestGit(t, f.repo, "rev-parse", "HEAD") != f.base || candidateTestGit(t, f.repo, "status", "--porcelain") != "" {
		t.Fatal("candidate touched the main checkout or lost changed paths")
	}
	if candidateTestGit(t, f.tree, "diff", "--cached", "--binary") != indexBefore {
		t.Fatal("candidate snapshot mutated the worker's index")
	}
	candidateWrite(t, f.tree, "source.txt", "later mutable writer edit\n")
	consumer := f.task
	consumer.ID = strings.Repeat("2", 32)
	consumer.Role = "review"
	consumer.InputCommit = artifact.Commit
	consumer.InputArtifact = artifact
	tree, base, err := prepareDelegationWorkspace(f.ctx, f.data, consumer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = exec.Command("git", "-C", f.repo, "worktree", "remove", "--force", tree).Run() })
	content, err := os.ReadFile(filepath.Join(tree, "source.txt"))
	if err != nil || string(content) != "actual candidate\n" || base != artifact.Commit {
		t.Fatalf("consumer did not materialize the candidate: content=%q readErr=%v base=%s expected=%s", content, err, base, artifact.Commit)
	}
	if _, err = os.Stat(filepath.Join(tree, "delete.txt")); !os.IsNotExist(err) {
		t.Fatal("deleted file reappeared")
	}
	check, err := verifyDelegationCandidate(f.ctx, consumer, tree)
	if err != nil {
		t.Fatal(err)
	}
	if err = orchestration.ValidateVerification(artifact, check); err != nil {
		t.Fatal(err)
	}
	check.Tree = f.base
	if orchestration.ValidateVerification(artifact, check) == nil {
		t.Fatal("verification accepted a different tree")
	}
	// A second publication may not rewrite the create-only artifact ref.
	if _, err = captureDelegationCandidate(f.ctx, f.data, f.task, f.tree, f.base, f.writer); err == nil {
		t.Fatal("published candidate ref was overwritten")
	}
}
func TestDelegationCandidateRejectsScopeAndBadVerification(t *testing.T) {
	t.Run("scope", func(t *testing.T) {
		f := newCandidateFixture(t)
		f.task.CodePaths = []string{"source.txt"}
		candidateWrite(t, f.tree, "outside.txt", "unauthorized\n")
		if _, err := captureDelegationCandidate(f.ctx, f.data, f.task, f.tree, f.base, f.writer); err == nil {
			t.Fatal("out-of-scope code was published")
		}
		if candidateTestGit(t, f.repo, "status", "--porcelain") != "" {
			t.Fatal("scope failure changed the caller")
		}
	})
	t.Run("whitespace", func(t *testing.T) {
		f := newCandidateFixture(t)
		candidateWrite(t, f.tree, "source.txt", "bad whitespace \n")
		artifact, err := captureDelegationCandidate(f.ctx, f.data, f.task, f.tree, f.base, f.writer)
		if err != nil {
			t.Fatal(err)
		}
		task := f.task
		task.InputCommit = artifact.Commit
		task.InputArtifact = artifact
		check, err := verifyDelegationCandidate(f.ctx, task, f.tree)
		if err == nil || check == nil || check.Passed || !strings.Contains(check.Output, "whitespace") {
			t.Fatalf("bad whitespace passed or lost diagnostic: %+v %v", check, err)
		}
	})
	t.Run("file_limit", func(t *testing.T) {
		f := newCandidateFixture(t)
		if err := os.Truncate(filepath.Join(f.tree, "source.txt"), (16<<20)+1); err != nil {
			t.Fatal(err)
		}
		if _, err := captureDelegationCandidate(f.ctx, f.data, f.task, f.tree, f.base, f.writer); err == nil || !strings.Contains(err.Error(), "16 MiB") {
			t.Fatalf("oversized source was not rejected: %v", err)
		}
	})
	t.Run("directory_symlink", func(t *testing.T) {
		f := newCandidateFixture(t)
		if err := os.Symlink(t.TempDir(), filepath.Join(f.tree, "escape")); err != nil {
			t.Skipf("directory symlink unavailable: %v", err)
		}
		if _, err := captureDelegationCandidate(f.ctx, f.data, f.task, f.tree, f.base, f.writer); err == nil {
			t.Fatal("escaping directory symlink was published")
		}
	})
	t.Run("cancel", func(t *testing.T) {
		f := newCandidateFixture(t)
		ctx, cancel := context.WithCancel(f.ctx)
		cancel()
		if _, err := captureDelegationCandidate(ctx, f.data, f.task, f.tree, f.base, f.writer); err == nil {
			t.Fatal("cancelled snapshot published code")
		}
	})
}
