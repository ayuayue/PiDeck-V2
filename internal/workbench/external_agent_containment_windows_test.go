//go:build windows

package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func startContainedExternalFixture(t *testing.T, mode string, codex *codexSession, contained bool) (*acpClient, string) {
	t.Helper()
	root := t.TempDir()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ready := filepath.Join(root, "ready")
	c, err := startExternalAgent(root, path, []string{"-test.run=^TestProcessContainmentHelper$"},
		[]string{"PINICA_CONTAINMENT_FIXTURE=" + mode, "PINICA_CONTAINMENT_READY=" + ready}, codex, acpHooks{}, contained)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c.stop()
		if process, ok := c.containment.(*containedProcess); ok {
			// Only this isolated test fixture may discard unknown ownership.
			process.mu.Lock()
			if process.job != 0 {
				_ = windows.CloseHandle(process.job)
			}
			process.closeMembers()
			process.mu.Unlock()
		}
		untrackACP(c)
	})
	return c, ready
}

func waitContainedExternalChild(t *testing.T, ready string) windows.Handle {
	t.Helper()
	if err := waitContainmentMarker(ready + ".pid"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(ready + ".pid")
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.ParseUint(string(data), 10, 32)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = windows.CloseHandle(handle) })
	return handle
}

func externalClientRetained(c *acpClient) bool {
	acpMu.Lock()
	defer acpMu.Unlock()
	_, retained := acpTracked[c]
	return retained
}

func TestExternalContainedStopReapsDetachedDescendants(t *testing.T) {
	for _, driver := range []string{"acp", "codex"} {
		t.Run(driver, func(t *testing.T) {
			var codex *codexSession
			if driver == "codex" {
				codex = &codexSession{}
			}
			c, ready := startContainedExternalFixture(t, "external", codex, true)
			child := waitContainedExternalChild(t, ready)
			if c.containment == nil {
				t.Fatal("delegated external agent launched without containment")
			}
			if state, err := windows.WaitForSingleObject(child, 0); err != nil || state != uint32(windows.WAIT_TIMEOUT) {
				t.Fatalf("fixture child is not live: state=%d err=%v", state, err)
			}
			c.stop()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if err := c.containment.wait(ctx); err != nil {
				t.Fatalf("external container did not stop: %v", err)
			}
			select {
			case <-c.exited:
			default:
				t.Fatal("external stop did not reap the root")
			}
			if state, err := windows.WaitForSingleObject(child, 0); err != nil || state != windows.WAIT_OBJECT_0 {
				t.Fatalf("external stop left a descendant: state=%d err=%v", state, err)
			}
			if externalClientRetained(c) {
				t.Fatal("confirmed external stop retained ownership")
			}
			c.stop()
		})
	}
}

func TestExternalContainedEOFStopsOrRetainsUnconfirmedOwnership(t *testing.T) {
	for _, driver := range []string{"acp", "codex"} {
		t.Run(driver, func(t *testing.T) {
			var codex *codexSession
			if driver == "codex" {
				codex = &codexSession{}
			}
			c, ready := startContainedExternalFixture(t, "external-eof", codex, true)
			child := waitContainedExternalChild(t, ready)
			// No explicit stop: transport EOF must initiate container cleanup.
			select {
			case <-c.exited:
			case <-time.After(5 * time.Second):
				t.Fatal("external EOF did not reap the root")
			}
			if state, err := windows.WaitForSingleObject(child, 5000); err != nil || state != windows.WAIT_OBJECT_0 {
				t.Fatalf("external EOF left a descendant: state=%d err=%v", state, err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if err := c.containment.wait(ctx); err != nil {
				if !strings.Contains(err.Error(), "complete member exit evidence") {
					t.Fatalf("unexpected stop failure: %v", err)
				}
				if !externalClientRetained(c) {
					t.Fatal("unobserved member exit released ownership")
				}
			} else if externalClientRetained(c) {
				t.Fatal("confirmed EOF stop retained ownership")
			}
		})
	}
}

func TestExternalOrdinaryLaunchDoesNotRequireContainment(t *testing.T) {
	c, _ := startContainedExternalFixture(t, "rpc-empty", nil, false)
	if c.containment != nil {
		t.Fatal("ordinary external startup acquired worker containment")
	}
	c.stop()
}

func TestExternalContainedAdmissionFailureClosesOwnedPipes(t *testing.T) {
	cmd := containedFixture(t, "external")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_BREAKAWAY_FROM_JOB}
	admitted := false
	c, err := launchExternalAgentCommand(cmd, nil, acpHooks{}, func() { admitted = true }, true)
	if err == nil || c != nil || cmd.Process != nil || !admitted {
		t.Fatalf("unsafe launch: client=%v process=%v admitted=%v err=%v", c != nil, cmd.Process, admitted, err)
	}
	for _, pipe := range []any{cmd.Stdin, cmd.Stdout} {
		file, ok := pipe.(*os.File)
		if !ok {
			t.Fatalf("pipe type = %T", pipe)
		}
		if err := file.Close(); !errors.Is(err, os.ErrClosed) {
			t.Errorf("rejected external admission retained a pipe: %v", err)
		}
	}
}

func TestExternalContainedUnknownStopRetainsOwnership(t *testing.T) {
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
	c := &acpClient{cmd: cmd, in: in, exited: make(chan struct{}), containment: failedPiContainment{err: unknown}}
	go func() { _ = cmd.Wait(); close(c.exited) }()
	trackACP(c)
	t.Cleanup(func() { c.stop(); untrackACP(c) })
	c.stop()
	select {
	case <-c.exited:
	default:
		t.Fatal("fixture root did not stop")
	}
	if !externalClientRetained(c) {
		t.Fatal("root exit released unknown container ownership")
	}
	if err := c.containment.wait(context.Background()); !errors.Is(err, unknown) {
		t.Fatalf("root exit manufactured a receipt: %v", err)
	}
}
