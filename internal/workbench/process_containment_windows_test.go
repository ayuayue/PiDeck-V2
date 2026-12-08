//go:build windows

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func stopContainedFixture(t *testing.T, process *containedProcess) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := process.stop(ctx); err != nil {
			// Cleanup must still close the kill-on-close job if observation failed.
			process.mu.Lock()
			_ = windows.CloseHandle(process.job)
			process.closeMembers()
			process.mu.Unlock()
			t.Errorf("clean up process job: %v", err)
		}
	})
}

func TestContainedProcessRootExitRetainsDescendants(t *testing.T) {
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
		t.Fatalf("descendant PID: %v; %s", err, output.String())
	}
	child, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(child)
	if state, err := windows.WaitForSingleObject(child, 0); err != nil || state != uint32(windows.WAIT_TIMEOUT) {
		t.Fatalf("fixture must retain a live detached descendant: state=%d, err=%v", state, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := process.wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("root exit must not certify quiescence: %v", err)
	}
	if process.stopped || process.job == 0 {
		t.Fatal("unknown quiescence released ownership")
	}
	if state, err := windows.WaitForSingleObject(child, 0); err != nil || state != uint32(windows.WAIT_TIMEOUT) {
		t.Fatalf("passive wait terminated active work: state=%d, err=%v", state, err)
	}
	cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	if err := process.stop(cleanup); err != nil {
		t.Fatal(err)
	}
	if state, err := windows.WaitForSingleObject(child, 0); err != nil || state != windows.WAIT_OBJECT_0 {
		t.Fatalf("descendant survived stop receipt: state=%d, err=%v", state, err)
	}
	if !process.stopped || process.job != 0 {
		t.Fatal("empty job did not publish stopped ownership")
	}
	// A repeated stop observes the original proof, even after its deadline.
	cancel()
	if err := process.stop(ctx); err != nil {
		t.Fatalf("idempotent stop: %v", err)
	}
}

func TestContainedProcessDisallowsBreakawayBeforeRootCode(t *testing.T) {
	cmd := containedFixture(t, "breakaway")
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
		t.Fatalf("breakaway fixture: %v; %s", err, output.String())
	}
	if output.String() != "breakaway denied\n" {
		t.Fatalf("root ran before non-breakaway containment: %q", output.String())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := process.wait(ctx); err != nil {
		t.Fatalf("natural quiescence: %v", err)
	}
}

func TestContainedProcessConcurrentStop(t *testing.T) {
	cmd := containedFixture(t, "child")
	process, err := startContainedProcess(cmd)
	if err != nil {
		t.Fatal(err)
	}
	stopContainedFixture(t, process)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for range 8 {
		wg.Go(func() { results <- process.stop(ctx) })
	}
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	_ = cmd.Wait()
}

type containmentWaitContext struct {
	context.Context
	entered chan struct{}
	once    sync.Once
}

func (c *containmentWaitContext) Err() error {
	c.once.Do(func() { close(c.entered) })
	return c.Context.Err()
}

func TestContainedProcessWaitDoesNotBlockStop(t *testing.T) {
	cmd := containedFixture(t, "child")
	process, err := startContainedProcess(cmd)
	if err != nil {
		t.Fatal(err)
	}
	stopContainedFixture(t, process)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	waiting := &containmentWaitContext{Context: ctx, entered: make(chan struct{})}
	waited := make(chan error, 1)
	completed := make(chan error, 1)
	go func() { waited <- process.wait(waiting) }()
	go func() { completed <- process.completed(ctx) }()
	<-waiting.entered
	cleanup, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	if err := process.stop(cleanup); err != nil {
		t.Fatalf("passive wait blocked cancellation: %v", err)
	}
	select {
	case err := <-waited:
		if err != nil {
			t.Fatal(err)
		}
	case <-cleanup.Done():
		t.Fatal("passive wait did not observe cancellation's stop receipt")
	}
	select {
	case err := <-completed:
		if !errors.Is(err, errContainedExecutionInterrupted) {
			t.Fatalf("cancellation was treated as natural completion: %v", err)
		}
	case <-cleanup.Done():
		t.Fatal("completion wait did not observe cancellation")
	}
	_ = cmd.Wait()
}

func TestContainedProcessJobHandleCloseStopsDescendants(t *testing.T) {
	cmd := containedFixture(t, "root")
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	process, err := startContainedProcess(cmd)
	if err != nil {
		t.Fatal(err)
	}
	job := process.job
	t.Cleanup(func() {
		if job != 0 {
			_ = windows.CloseHandle(job)
		}
	})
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
	// Simulate the supervisor losing its only handle, as on host process exit.
	if err := windows.CloseHandle(job); err != nil {
		t.Fatal(err)
	}
	job = 0
	process.job = windows.InvalidHandle
	t.Cleanup(process.closeMembers)
	if state, err := windows.WaitForSingleObject(child, 1000); err != nil || state != windows.WAIT_OBJECT_0 {
		t.Fatalf("descendant survived supervisor handle close: state=%d, err=%v", state, err)
	}
	// A closed handle is not itself observed quiescence. The store must still
	// reconcile a host crash conservatively instead of manufacturing a receipt.
	if err := process.wait(context.Background()); err == nil || process.stopped {
		t.Fatalf("closed job fabricated a stop receipt: %v", err)
	}
}

func TestContainedProcessMissingMemberRetainsOwnership(t *testing.T) {
	cmd := containedFixture(t, "root-history")
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	process, err := startContainedProcess(cmd)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		process.mu.Lock()
		defer process.mu.Unlock()
		_ = windows.CloseHandle(process.job)
		process.closeMembers()
	})
	if err := cmd.Wait(); err != nil {
		t.Fatalf("root with short-lived member: %v; %s", err, output.String())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := process.stop(ctx); err == nil || !strings.Contains(err.Error(), "complete member exit evidence") {
		t.Fatalf("missing historical process manufactured a stop receipt: %v", err)
	}
	if process.stopped || process.job == 0 {
		t.Fatal("incomplete lifetime coverage released ownership")
	}
	if err := process.wait(ctx); err == nil {
		t.Fatal("repeated observation lost missing-member uncertainty")
	}
}

func TestContainedProcessLaunchFailures(t *testing.T) {
	if _, err := startContainedProcess(nil); err == nil {
		t.Fatal("accepted missing command")
	}
	cmd := exec.Command(filepath.Join(t.TempDir(), "missing.exe"))
	if process, err := startContainedProcess(cmd); err == nil || process != nil || cmd.Process != nil {
		t.Fatalf("failed launch returned ownership: process=%v err=%v", process, err)
	}
	if cmd.SysProcAttr.CreationFlags&windows.CREATE_SUSPENDED != 0 {
		t.Fatal("failed launch retained caller suspension flag")
	}
	for _, flag := range []uint32{windows.CREATE_SUSPENDED, windows.CREATE_BREAKAWAY_FROM_JOB} {
		cmd := containedFixture(t, "child")
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flag}
		if _, err := startContainedProcess(cmd); err == nil || cmd.Process != nil {
			t.Fatalf("unsafe flags started a child: flag=%x err=%v", flag, err)
		}
	}
}
