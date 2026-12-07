//go:build windows

package workbench

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

type containedPiChild struct {
	handle windows.Handle
	err    error
}

func startContainedPiFixture(t *testing.T, mode string, contained bool) (*piClient, <-chan containedPiChild, <-chan struct{}) {
	t.Helper()
	root := t.TempDir()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(root, "fixture.cmd")
	if err := os.WriteFile(shim, []byte(fmt.Sprintf("@echo off\r\n\"%s\" -test.run=^TestProcessContainmentHelper$\r\n", path)), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PINICA_CONTAINMENT_FIXTURE", mode)
	t.Setenv("PINICA_CONTAINMENT_READY", filepath.Join(root, "ready"))
	children := make(chan containedPiChild, 1)
	exit := make(chan struct{})
	c, err := startPi(target{}, shim, root, filepath.Join(root, "sessions"), "contained-pi", "", func(event piEvent) {
		if event.Type != "containment_ready" {
			return
		}
		pid, err := strconv.ParseUint(event.Name, 10, 32)
		var handle windows.Handle
		if err == nil {
			handle, err = windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
		}
		// Pin the live process incarnation before the reader handles EOF.
		children <- containedPiChild{handle: handle, err: err}
	}, nil, func(error) { close(exit) }, piLocalTools{contained: contained})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c.stop()
		if process, ok := c.containment.(*containedProcess); ok {
			// Test teardown owns these fixtures, including deliberately unknown
			// receipts. Production must retain those owners for investigation.
			process.mu.Lock()
			if process.job != 0 {
				_ = windows.CloseHandle(process.job)
			}
			process.closeMembers()
			process.mu.Unlock()
		}
		untrack(c)
	})
	return c, children, exit
}

func waitContainedPiChild(t *testing.T, children <-chan containedPiChild) windows.Handle {
	t.Helper()
	select {
	case child := <-children:
		if child.err != nil {
			t.Fatal(child.err)
		}
		t.Cleanup(func() { _ = windows.CloseHandle(child.handle) })
		return child.handle
	case <-time.After(5 * time.Second):
		t.Fatal("pi fixture did not report its detached descendant")
		return 0
	}
}

func assertContainedPiStopped(t *testing.T, c *piClient, child windows.Handle) {
	t.Helper()
	if c.containment == nil {
		t.Fatal("pi worker launched without containment")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.containment.wait(ctx); err != nil {
		t.Fatalf("pi container did not stop: %v", err)
	}
	c.mu.Lock()
	exited := c.exited
	c.mu.Unlock()
	select {
	case <-exited:
	default:
		t.Fatal("pi stop did not reap the root")
	}
	if state, err := windows.WaitForSingleObject(child, 0); err != nil || state != windows.WAIT_OBJECT_0 {
		t.Fatalf("pi stop left a detached descendant: state=%d err=%v", state, err)
	}
}

func TestPiContainedStopReapsDetachedDescendants(t *testing.T) {
	c, children, _ := startContainedPiFixture(t, "rpc", true)
	child := waitContainedPiChild(t, children)
	if state, err := windows.WaitForSingleObject(child, 0); err != nil || state != uint32(windows.WAIT_TIMEOUT) {
		t.Fatalf("fixture must keep a live detached descendant: state=%d err=%v", state, err)
	}
	c.stop()
	assertContainedPiStopped(t, c, child)
	trackMu.Lock()
	_, retained := tracked[c]
	trackMu.Unlock()
	if retained {
		t.Fatal("stopped pi container retained its global ownership entry")
	}
	c.stop()
}

func TestPiContainedEOFStopsOrRetainsUnconfirmedOwnership(t *testing.T) {
	c, children, exit := startContainedPiFixture(t, "rpc-eof", true)
	child := waitContainedPiChild(t, children)
	select {
	case <-exit:
	case <-time.After(5 * time.Second):
		t.Fatal("pi EOF was not delivered")
	}
	// EOF must trigger cancellation without another caller invoking stop.
	if state, err := windows.WaitForSingleObject(child, 5000); err != nil || state != windows.WAIT_OBJECT_0 {
		t.Fatalf("EOF did not stop the detached descendant: state=%d err=%v", state, err)
	}
	c.stop()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := c.containment.wait(ctx); err == nil {
		assertContainedPiStopped(t, c, child)
	} else {
		if !strings.Contains(err.Error(), "complete member exit evidence") {
			t.Fatalf("unexpected EOF stop failure: %v", err)
		}
		trackMu.Lock()
		_, retained := tracked[c]
		trackMu.Unlock()
		if !retained {
			t.Fatal("unobserved wrapper exit released pi ownership")
		}
	}
}

func TestPiOrdinaryLaunchDoesNotRequireContainment(t *testing.T) {
	c, _, _ := startContainedPiFixture(t, "rpc-empty", false)
	if c.containment != nil {
		t.Fatal("ordinary pi startup acquired worker containment")
	}
	c.stop()
}

func TestPiContainedLaunchRejectsUnsafeAdmissionAndClosesPipes(t *testing.T) {
	cmd := containedFixture(t, "rpc")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_BREAKAWAY_FROM_JOB}
	c, err := launchPiCommand(cmd, hooks{}, nil, true)
	if err == nil || c != nil || cmd.Process != nil {
		t.Fatalf("unsafe admission started pi: client=%v process=%v err=%v", c != nil, cmd.Process, err)
	}
	for _, pipe := range []any{cmd.Stdin, cmd.Stdout, cmd.Stderr} {
		file, ok := pipe.(*os.File)
		if !ok {
			t.Fatalf("pipe type = %T", pipe)
		}
		if err := file.Close(); !errors.Is(err, os.ErrClosed) {
			t.Errorf("rejected pi admission retained a pipe: %v", err)
		}
	}
}

type failedPiContainment struct {
	err error
}

func (p failedPiContainment) prepareStop() error              { return p.err }
func (p failedPiContainment) wait(context.Context) error      { return p.err }
func (p failedPiContainment) completed(context.Context) error { return p.err }
func (p failedPiContainment) stop(context.Context) error      { return p.err }

func TestPiContainedUnknownStopRetainsOwnership(t *testing.T) {
	cmd := containedFixture(t, "rpc-empty")
	hideWindow(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	unknown := errors.New("container observation failed")
	c := &piClient{cmd: cmd, in: in, containment: failedPiContainment{err: unknown}}
	track(c)
	t.Cleanup(func() { c.stop(); untrack(c) })
	c.stop()
	c.mu.Lock()
	exited := c.exited
	c.mu.Unlock()
	select {
	case <-exited:
	default:
		t.Fatal("fixture root did not stop")
	}
	trackMu.Lock()
	_, retained := tracked[c]
	trackMu.Unlock()
	if !retained {
		t.Fatal("root exit released ownership despite unknown container stop")
	}
	if err := c.containment.wait(context.Background()); !errors.Is(err, unknown) {
		t.Fatalf("root exit manufactured a container receipt: %v", err)
	}
}

// The containment entry point must never return a non-nil interface containing
// a nil pointer after failed admission; callers must not manufacture evidence.
func TestPiContainedLaunchFailureReturnsNoOwner(t *testing.T) {
	owner, err := startDelegatedProcess(exec.Command(filepath.Join(t.TempDir(), "missing.exe")))
	if err == nil || owner != nil {
		t.Fatalf("failed managed launch returned an owner: owner=%v err=%v", owner, err)
	}
}
