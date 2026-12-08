//go:build windows

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"example.com/pideck/internal/orchestration"
)

func TestDelegationCandidateWaitsForDetachedWriterExit(t *testing.T) {
	for _, natural := range []bool{false, true} {
		name := "forced_stop"
		if natural {
			name = "natural_exit"
		}
		t.Run(name, func(t *testing.T) {
			f := newCandidateFixture(t)
			candidateWrite(t, f.tree, "source.txt", "candidate after execution\n")
			cmd := containedFixture(t, "root")
			cmd.Env = append(cmd.Env, "PINICA_CONTAINMENT_PAUSE=1", "PINICA_CONTAINMENT_CHILD_RELEASE=1")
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
			assertNoCandidate := func() {
				t.Helper()
				if refs := candidateTestGit(t, f.repo, "for-each-ref", "--format=%(objectname)", "refs/pideck/orchestration/"); refs != "" {
					t.Fatal("uncompleted descendant published a candidate ref")
				}
			}
			assertNoCandidate()
			if state, err := windows.WaitForSingleObject(child, 0); err != nil || state != uint32(windows.WAIT_TIMEOUT) {
				t.Fatalf("snapshot wait terminated the active descendant: %d %v", state, err)
			}
			if natural {
				for _, env := range cmd.Env {
					if path, ok := strings.CutPrefix(env, "PINICA_CONTAINMENT_READY="); ok {
						if err := os.WriteFile(path+".child-release", []byte("release"), 0600); err != nil {
							t.Fatal(err)
						}
					}
				}
				if err := process.wait(f.ctx); err != nil {
					t.Fatal(err)
				}
			}
			if err := process.stop(f.ctx); err != nil {
				t.Fatal(err)
			}
			artifact, err = captureDelegationCandidate(f.ctx, f.data, f.task, f.tree, f.base, process)
			if natural {
				if err != nil || artifact == nil || artifact.StopEvidence != orchestration.CandidateStopEvidence {
					t.Fatalf("natural completion did not authorize snapshot: %+v %v", artifact, err)
				}
			} else {
				if artifact != nil || !errors.Is(err, errContainedExecutionInterrupted) {
					t.Fatalf("forced stop authorized a candidate: %+v %v", artifact, err)
				}
				assertNoCandidate()
				// Both a repeated stop and a fresh passive wait must retain the
				// interruption fact after process handles have been released.
				if err := process.stop(f.ctx); err != nil {
					t.Fatal(err)
				}
				if err := process.wait(f.ctx); err != nil {
					t.Fatal(err)
				}
				if err := process.completed(f.ctx); !errors.Is(err, errContainedExecutionInterrupted) {
					t.Fatalf("interruption fact lost after repeated stop/wait: %v", err)
				}
			}
			if state, err := windows.WaitForSingleObject(child, 0); err != nil || state != windows.WAIT_OBJECT_0 {
				t.Fatalf("stop receipt before member exit: %d %v", state, err)
			}
		})
	}
}
