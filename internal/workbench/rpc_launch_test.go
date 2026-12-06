//go:build !js && !android && !ios

package workbench

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPiCommandFailureClosesOwnedPipes(t *testing.T) {
	for _, stage := range []string{"stdin", "stdout", "stderr", "process"} {
		t.Run(stage, func(t *testing.T) {
			cmd := exec.Command(filepath.Join(t.TempDir(), "missing-pi.exe"))
			var callerStream *os.File
			if stage != "process" {
				var err error
				callerStream, err = os.CreateTemp(t.TempDir(), "caller-stream-")
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = callerStream.Close() })
				switch stage {
				case "stdin":
					cmd.Stdin = callerStream
				case "stdout":
					cmd.Stdout = callerStream
				case "stderr":
					cmd.Stderr = callerStream
				}
			}
			admitted := 0
			client, err := startPiCommand(cmd, hooks{}, func() { admitted++ })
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
				} else if stage == "stderr" {
					want = "exec: Stderr already set"
				}
				if admitted != 0 || err.Error() != want {
					t.Fatalf("transport failure: admitted=%d err=%v, want %q", admitted, err, want)
				}
				if _, err := callerStream.Stat(); err != nil {
					t.Errorf("closed caller-owned stream: %v", err)
				}
				if stage == "stdin" && cmd.Stdin != callerStream ||
					stage == "stdout" && cmd.Stdout != callerStream ||
					stage == "stderr" && cmd.Stderr != callerStream {
					t.Error("replaced caller-owned stream")
				}
			}
			type ownedPipe struct {
				name   string
				stream any
			}
			var owned []ownedPipe
			if stage != "stdin" {
				owned = append(owned, ownedPipe{"stdin", cmd.Stdin})
			}
			if stage == "stderr" || stage == "process" {
				owned = append(owned, ownedPipe{"stdout", cmd.Stdout})
			}
			if stage == "process" {
				owned = append(owned, ownedPipe{"stderr", cmd.Stderr})
			}
			for _, pipe := range owned {
				file, ok := pipe.stream.(*os.File)
				if !ok {
					t.Fatalf("%s pipe type = %T", pipe.name, pipe.stream)
				}
				t.Cleanup(func() { _ = file.Close() })
				if err := file.Close(); !errors.Is(err, os.ErrClosed) {
					t.Errorf("launcher-owned %s remained open after failure: %v", pipe.name, err)
				}
			}
		})
	}
}
