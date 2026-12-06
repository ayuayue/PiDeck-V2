//go:build windows

package workbench

// A .cmd pi shim has to reach cmd.exe with its quotes intact: passing a
// quoted line as one argument of /c makes Go escape the quotes, and cmd.exe
// answers `'"...\pi.cmd"' 不是内部或外部命令` for every probe and session.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestWindowsBackgroundCommandDoesNotCreateConsole(t *testing.T) {
	for _, tt := range []struct {
		name       string
		configure  func(*exec.Cmd)
		hideWindow bool
	}{
		{"background tool", hideWindow, true},
		{"GUI launcher", hideConsole, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cmd := batchCommand(`C:\tools\example.cmd`, []string{"argument with spaces"})
			line := cmd.SysProcAttr.CmdLine
			cmd.SysProcAttr.CreationFlags = windows.CREATE_NEW_PROCESS_GROUP
			tt.configure(cmd)
			attr := cmd.SysProcAttr
			if want := uint32(windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP); attr.CreationFlags != want {
				t.Errorf("creation flags = %#x, want %#x", attr.CreationFlags, want)
			}
			if attr.HideWindow != tt.hideWindow || attr.CmdLine != line {
				t.Errorf("startup attributes = %+v, want HideWindow=%v and CmdLine=%q", attr, tt.hideWindow, line)
			}
		})
	}
	cmd := exec.Command("taskkill.exe")
	hideWindow(cmd)
	if attr := cmd.SysProcAttr; attr == nil || !attr.HideWindow || attr.CreationFlags != windows.CREATE_NO_WINDOW {
		t.Fatalf("direct command startup attributes = %+v, want CREATE_NO_WINDOW and HideWindow", attr)
	}
}

// writeShim writes a .cmd that echoes the arguments it was given. The name
// holds a space, so an unquoted path fails the same way a real one would.
func writeShim(t *testing.T, dir, body string) string {
	t.Helper()
	path := filepath.Join(dir, "pi shim.cmd")
	if err := os.WriteFile(path, []byte("@echo off\r\n"+body+"\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestBatchShimCommandLaunch checks a session's pi command runs a shim with
// its arguments intact.
func TestBatchShimCommandLaunch(t *testing.T) {
	dir := t.TempDir()
	shim := writeShim(t, dir, "echo %*")
	cmd, err := localTarget.command(shim, dir, dir, "abc", "", []string{"--mode", "rpc"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("running the shim: %v", err)
	}
	// The shim quotes each argument; what matters is that the line reached
	// it whole.
	got := strings.ReplaceAll(strings.TrimSpace(string(out)), `"`, "")
	for _, want := range []string{"--mode rpc", "--session-dir", "--session-id abc", filepath.Base(dir)} {
		if !strings.Contains(got, want) {
			t.Errorf("shim saw %q, want it to hold %q", got, want)
		}
	}
}

// TestBatchShimProbe checks the environment probe reads a shim's version.
func TestBatchShimProbe(t *testing.T) {
	dir := t.TempDir()
	shim := writeShim(t, dir, "echo 1.6.0")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := batchCommandContext(ctx, shim, []string{"--version"}).Output()
	if err != nil {
		t.Fatalf("running the shim: %v", err)
	}
	if got := strings.TrimSpace(string(out)); got != "1.6.0" {
		t.Errorf("version = %q, want %q", got, "1.6.0")
	}
}
