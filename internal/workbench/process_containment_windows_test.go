//go:build windows

package workbench

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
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

func containedFixture(t *testing.T, mode string) *exec.Cmd {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(path, "-test.run=^TestProcessContainmentHelper$")
	cmd.Env = append(os.Environ(), "PINICA_CONTAINMENT_FIXTURE="+mode, "PINICA_CONTAINMENT_READY="+filepath.Join(t.TempDir(), "ready"))
	return cmd
}

func stopContainedFixture(t *testing.T, process *containedProcess) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := process.stop(ctx); err != nil {
			// Cleanup must still close the kill-on-close job if observation failed.
			process.mu.Lock()
			_ = windows.CloseHandle(process.job)
			process.mu.Unlock()
			t.Errorf("clean up process job: %v", err)
		}
	})
}

func TestContainedProcessRootExitRetainsDescendants(t *testing.T) {
	cmd := containedFixture(t, "root")
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	process, err := startContainedProcess(cmd)
	if err != nil {
		t.Fatal(err)
	}
	stopContainedFixture(t, process)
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
	if state, err := windows.WaitForSingleObject(child, 1000); err != nil || state != windows.WAIT_OBJECT_0 {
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
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	process, err := startContainedProcess(cmd)
	if err != nil {
		t.Fatal(err)
	}
	stopContainedFixture(t, process)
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
	go func() { waited <- process.wait(waiting) }()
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
	if state, err := windows.WaitForSingleObject(child, 1000); err != nil || state != windows.WAIT_OBJECT_0 {
		t.Fatalf("descendant survived supervisor handle close: state=%d, err=%v", state, err)
	}
	// A closed handle is not itself observed quiescence. The store must still
	// reconcile a host crash conservatively instead of manufacturing a receipt.
	if err := process.wait(context.Background()); err == nil || process.stopped {
		t.Fatalf("closed job fabricated a stop receipt: %v", err)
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

// The helper is the test binary itself; no external runtime or user config is
// involved. Its detached child deliberately outlives the root and closes stdio.
func TestProcessContainmentHelper(t *testing.T) {
	mode := os.Getenv("PINICA_CONTAINMENT_FIXTURE")
	if mode == "" {
		return
	}
	fail := func(err error) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if mode == "child" {
		if err := os.WriteFile(os.Getenv("PINICA_CONTAINMENT_READY"), []byte("ready"), 0600); err != nil {
			fail(err)
		}
		// Bounded fallback in case the parent test crashes before job assignment.
		<-time.After(30 * time.Second)
		os.Exit(0)
	}
	child := exec.Command(os.Args[0], "-test.run=^TestProcessContainmentHelper$")
	child.Env = append(os.Environ(), "PINICA_CONTAINMENT_FIXTURE=child")
	child.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP}
	if mode == "breakaway" {
		child.SysProcAttr.CreationFlags |= windows.CREATE_BREAKAWAY_FROM_JOB
		if err := child.Start(); !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			if err == nil {
				_ = child.Process.Kill()
				_ = child.Wait()
			}
			fail(fmt.Errorf("breakaway must fail with access denied: %v", err))
		}
		fmt.Print("breakaway denied\n")
		os.Exit(0)
	}
	if mode != "root" {
		fail(fmt.Errorf("unknown containment fixture: %s", mode))
	}
	if err := child.Start(); err != nil {
		fail(err)
	}
	deadline := time.NewTimer(5 * time.Second)
	ticker := time.NewTicker(10 * time.Millisecond)
	for {
		if _, err := os.Stat(os.Getenv("PINICA_CONTAINMENT_READY")); err == nil {
			fmt.Println(child.Process.Pid)
			_ = child.Process.Release()
			os.Exit(0)
		}
		select {
		case <-deadline.C:
			fail(errors.New("descendant did not become ready"))
		case <-ticker.C:
		}
	}
}
