//go:build !js && !android && !ios

package workbench

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"
)

// The helper owns real kernel locks in a separate process. Exiting deliberately
// skips Close, proving that process death, not stale-lock deletion, frees them.
func TestSessionContinuationLeaseProcessHelper(t *testing.T) {
	dir := os.Getenv("PIDECK_TEST_CONTINUATION_LEASE_ROOT")
	if dir == "" {
		return
	}
	st := &store{dir: dir}
	var closer io.Closer
	var err error
	if os.Getenv("PIDECK_TEST_CONTINUATION_LEASE_KIND") == "metadata" {
		closer, err = st.lockContinuationMetadata(context.Background(), "logical")
	} else {
		closer, err = st.acquireContinuationWriter(context.Background(), "logical", []continuationNativeBinding{continuationLeaseTestBinding()})
	}
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("lease-ready")
	var command [1]byte
	os.Stdin.Read(command[:])
	runtime.KeepAlive(closer)
	os.Exit(0)
}

func TestSessionContinuationLeaseProcessExitReleasesKernelOwnership(t *testing.T) {
	for _, kind := range []string{"metadata", "native"} {
		t.Run(kind, func(t *testing.T) {
			st := &store{dir: t.TempDir()}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSessionContinuationLeaseProcessHelper$", "-test.timeout=12s")
			cmd.Env = append(os.Environ(), "PIDECK_TEST_CONTINUATION_LEASE_ROOT="+st.dir, "PIDECK_TEST_CONTINUATION_LEASE_KIND="+kind)
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer stdin.Close()
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			waited := false
			defer func() {
				if !waited {
					cmd.Process.Kill()
					cmd.Wait()
				}
			}()
			ready := make(chan string, 1)
			go func() { line, _ := bufio.NewReader(stdout).ReadString('\n'); ready <- line }()
			select {
			case line := <-ready:
				if line != "lease-ready\n" {
					t.Fatalf("helper did not acquire ownership: %q", line)
				}
			case <-ctx.Done():
				t.Fatal("helper did not acquire ownership before deadline")
			}
			acquire := func() (io.Closer, error) {
				if kind == "metadata" {
					return st.lockContinuationMetadata(ctx, "logical")
				}
				return st.acquireContinuationWriter(ctx, "other-logical", []continuationNativeBinding{continuationLeaseTestBinding()})
			}
			if lease, err := acquire(); !errors.Is(err, errContinuationLeaseBusy) {
				if err == nil {
					lease.Close()
				}
				t.Fatalf("another process acquired live ownership: %v", err)
			}
			if err := cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			_ = cmd.Wait()
			waited = true
			if ctx.Err() != nil {
				t.Fatal("helper exceeded process-exit deadline")
			}
			lease, err := acquire()
			if err != nil {
				t.Fatalf("kernel ownership survived process exit: %v; helper: %s", err, stderr.String())
			}
			if err := lease.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
