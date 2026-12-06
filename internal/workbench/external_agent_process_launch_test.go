//go:build !js && !android && !ios

package workbench

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestExternalAgentCommandFailureClosesOwnedPipes(t *testing.T) {
	for _, driver := range []string{"acp", "codex"} {
		t.Run(driver, func(t *testing.T) {
			for _, stage := range []string{"stdin", "stdout", "process"} {
				t.Run(stage, func(t *testing.T) {
					cmd := exec.Command(filepath.Join(t.TempDir(), "missing-agent.exe"))
					var callerStream *os.File
					if stage != "process" {
						var err error
						callerStream, err = os.CreateTemp(t.TempDir(), "caller-stream-")
						if err != nil {
							t.Fatal(err)
						}
						t.Cleanup(func() { _ = callerStream.Close() })
						if stage == "stdin" {
							cmd.Stdin = callerStream
						} else {
							cmd.Stdout = callerStream
						}
					}
					var codex *codexSession
					if driver == "codex" {
						codex = &codexSession{}
					}
					admitted := 0
					client, err := startExternalAgentCommand(cmd, codex, acpHooks{}, func() { admitted++ })
					if err == nil || client != nil || cmd.Process != nil {
						t.Fatalf("failed launch: client=%v process=%v err=%v", client != nil, cmd.Process, err)
					}
					if stage == "process" {
						var pathError *os.PathError
						if admitted != 1 || !errors.As(err, &pathError) || pathError.Path != cmd.Path {
							t.Fatalf("process creation boundary: admitted=%d err=%v", admitted, err)
						}
					} else {
						want := "exec: Stdin already set"
						if stage == "stdout" {
							want = "exec: Stdout already set"
						}
						if admitted != 0 || err.Error() != want {
							t.Fatalf("transport failure: admitted=%d err=%v, want %q", admitted, err, want)
						}
						if _, err := callerStream.Stat(); err != nil {
							t.Errorf("closed caller-owned stream: %v", err)
						}
						if stage == "stdin" && cmd.Stdin != callerStream || stage == "stdout" && cmd.Stdout != callerStream {
							t.Error("replaced caller-owned stream")
						}
					}
					if stage != "stdin" {
						input, ok := cmd.Stdin.(*os.File)
						if !ok {
							t.Fatalf("stdin pipe type = %T", cmd.Stdin)
						}
						t.Cleanup(func() { _ = input.Close() })
						if err := input.Close(); !errors.Is(err, os.ErrClosed) {
							t.Errorf("launcher-owned stdin remained open after failure: %v", err)
						}
					}
					if stage == "process" {
						output, ok := cmd.Stdout.(*os.File)
						if !ok {
							t.Fatalf("stdout pipe type = %T", cmd.Stdout)
						}
						t.Cleanup(func() { _ = output.Close() })
						if err := output.Close(); !errors.Is(err, os.ErrClosed) {
							t.Errorf("launcher-owned stdout remained open after failed process creation: %v", err)
						}
					}
				})
			}
		})
	}
}
