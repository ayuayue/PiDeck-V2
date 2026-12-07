//go:build windows

package workbench

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"example.com/pideck/internal/orchestration"
)

func TestDelegationCandidateWaitsForDetachedWriterExit(t *testing.T) {
	f := newCandidateFixture(t)
	candidateWrite(t, f.tree, "source.txt", "candidate after execution\n")
	cmd := containedFixture(t, "root")
	cmd.Env = append(cmd.Env, "PINICA_CONTAINMENT_PAUSE=1")
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	process, err := startContainedProcess(cmd)
	if err != nil {
		t.Fatal(err)
	}
	stopContainedFixture(t, process)
	releaseContainedFixture(t, cmd, process)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("root exit: %v; %s", err, output.String())
	}
	pid, err := strconv.ParseUint(strings.TrimSpace(output.String()), 10, 32)
	if err != nil {
		t.Fatal(err)
	}
	child, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(child)
	ctx, cancel := context.WithTimeout(f.ctx, 50*time.Millisecond)
	defer cancel()
	artifact, err := captureDelegationCandidate(ctx, f.data, f.task, f.tree, f.base, process)
	if artifact != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("root exit authorized a candidate: %+v %v", artifact, err)
	}
	if refs := candidateTestGit(t, f.repo, "for-each-ref", "--format=%(objectname)", "refs/pideck/orchestration/"); refs != "" {
		t.Fatal("active descendant published a candidate ref")
	}
	if state, err := windows.WaitForSingleObject(child, 0); err != nil || state != uint32(windows.WAIT_TIMEOUT) {
		t.Fatalf("snapshot wait terminated the active descendant: %d %v", state, err)
	}
	if err := process.stop(f.ctx); err != nil {
		t.Fatal(err)
	}
	artifact, err = captureDelegationCandidate(f.ctx, f.data, f.task, f.tree, f.base, process)
	if err != nil || artifact == nil || artifact.StopEvidence != orchestration.CandidateStopEvidence {
		t.Fatalf("complete exit evidence did not authorize snapshot: %+v %v", artifact, err)
	}
	if state, err := windows.WaitForSingleObject(child, 0); err != nil || state != windows.WAIT_OBJECT_0 {
		t.Fatalf("published candidate before member exit: %d %v", state, err)
	}
}
