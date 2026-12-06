//go:build !js && !android && !ios

package workbench

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTargetSessionPathsAcceptNewAndLegacyRoots(t *testing.T) {
	for _, tc := range []struct {
		file string
		want bool
	}{
		{"/home/user/.pinica/sessions/a.jsonl", true},
		{"/home/user/.pideck-v2/sessions/child/a.jsonl", true},
		{"/home/user/.pinica/sessions/../outside.jsonl", false},
		{"/home/user/.pinica/sessions/a.txt", false},
		{".pinica/sessions/a.jsonl", false},
		{"/home/user/.pinica/sessions/a\n.jsonl", false},
		{"/home/user/.other/sessions/a.jsonl", false},
	} {
		if got := validTargetSessionFile(tc.file); got != tc.want {
			t.Errorf("validTargetSessionFile(%q) = %v, want %v", tc.file, got, tc.want)
		}
	}
	invocation := targetPiInvocation([]string{"--mode", "rpc"}, "")
	if !strings.Contains(invocation, remoteDir) || strings.Contains(invocation, ".pideck-v2") {
		t.Fatalf("new remote session uses a legacy root: %s", invocation)
	}
	if got := targetPiInvocation([]string{"--session", "/home/user/.pideck-v2/sessions/a.jsonl"}, "legacy"); strings.Contains(got, "--session-dir") {
		t.Fatal("resuming a legacy session replaced its explicit path")
	}
}

func TestTargetSessionGuardKeepsHomeBoundary(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("POSIX shell unavailable")
	}
	for _, tc := range []struct {
		file string
		want bool
	}{
		{".pinica/sessions/a.jsonl", true},
		{".pideck-v2/sessions/a.jsonl", true},
		{"project/.pinica/sessions/a.jsonl", false},
	} {
		t.Run(tc.file, func(t *testing.T) {
			home := t.TempDir()
			file := filepath.Join(home, filepath.FromSlash(tc.file))
			if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			// pwd normalizes Git Bash's Windows fixture path into a POSIX
			// home. Everything the shell can access here belongs to TempDir.
			script := `HOME="$(cd "$1" && pwd -P)"
set -- ignored "$HOME/$2"
` + targetSessionGuard + `printf '%s' "$root"`
			cmd := exec.CommandContext(ctx, sh, "-c", script, "fixture", filepath.ToSlash(home), tc.file)
			out, err := cmd.CombinedOutput()
			if tc.want && err != nil || !tc.want && err == nil {
				t.Fatalf("guard: %q, %v (allow=%v)", out, err, tc.want)
			}
			if tc.want && !strings.HasSuffix(string(out), strings.Split(tc.file, "/")[0]) {
				t.Fatalf("trash would use the wrong profile root: %q", out)
			}
		})
	}
}
