//go:build windows

package workbench

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

func waitContainmentMarker(path string) error {
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := os.Stat(path); err == nil {
			return nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		select {
		case <-deadline.C:
			return errors.New("containment fixture handshake timed out")
		case <-ticker.C:
		}
	}
}

func releaseContainedFixture(t *testing.T, cmd *exec.Cmd, process *containedProcess) {
	t.Helper()
	var path string
	for _, env := range cmd.Env {
		if value, ok := strings.CutPrefix(env, "PINICA_CONTAINMENT_READY="); ok {
			path = value
		}
	}
	if err := waitContainmentMarker(path + ".held"); err != nil {
		t.Fatal(err)
	}
	// A Windows console host can be a short-lived member too. The successful
	// receipt fixture deliberately pins all members before permitting root exit.
	if err := process.prepareStop(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".release", []byte("release"), 0600); err != nil {
		t.Fatal(err)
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
	path := os.Getenv("PINICA_CONTAINMENT_READY")
	pause := func() {
		if os.Getenv("PINICA_CONTAINMENT_PAUSE") != "1" {
			return
		}
		if err := os.WriteFile(path+".held", []byte("held"), 0600); err != nil {
			fail(err)
		}
		if err := waitContainmentMarker(path + ".release"); err != nil {
			fail(err)
		}
	}
	if mode == "rpc-empty" {
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	if mode == "child" {
		if err := os.WriteFile(path, []byte("ready"), 0600); err != nil {
			fail(err)
		}
		if os.Getenv("PINICA_CONTAINMENT_CHILD_RELEASE") == "1" {
			if err := waitContainmentMarker(path + ".child-release"); err != nil {
				fail(err)
			}
		} else {
			// Bounded fallback if the parent test crashes before job assignment.
			<-time.After(30 * time.Second)
		}
		os.Exit(0)
	}
	if mode == "root-history" {
		short := exec.Command(os.Args[0], "-test.run=^TestProcessContainmentHelper$")
		short.Env = append(os.Environ(), "PINICA_CONTAINMENT_FIXTURE=rpc-empty")
		if err := short.Run(); err != nil {
			fail(err)
		}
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
		pause()
		fmt.Print("breakaway denied\n")
		os.Exit(0)
	}
	if mode != "root" && mode != "root-history" && mode != "rpc" && mode != "rpc-eof" && mode != "external" && mode != "external-eof" {
		fail(fmt.Errorf("unknown containment fixture: %s", mode))
	}
	if err := child.Start(); err != nil {
		fail(err)
	}
	if err := waitContainmentMarker(path); err != nil {
		fail(err)
	}
	if mode == "external" || mode == "external-eof" {
		if err := os.WriteFile(path+".pid", []byte(fmt.Sprint(child.Process.Pid)), 0600); err != nil {
			fail(err)
		}
	} else if mode == "root" || mode == "root-history" {
		fmt.Println(child.Process.Pid)
	} else {
		fmt.Printf("{\"type\":\"containment_ready\",\"name\":\"%d\"}\n", child.Process.Pid)
	}
	_ = child.Process.Release()
	if mode == "rpc" || mode == "external" {
		_, _ = io.Copy(io.Discard, os.Stdin)
	}
	pause()
	os.Exit(0)
}
