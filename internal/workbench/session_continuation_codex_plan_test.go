//go:build !js && !android && !ios

package workbench

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSessionContinuationCodexPlanUsesFinalChildEnvironmentWithoutLaunching(t *testing.T) {
	cwd, root := t.TempDir(), t.TempDir()
	for _, action := range []string{"explicit", "relative", "default", "last-value"} {
		t.Run(action, func(t *testing.T) {
			env := []string{"CODEX_HOME=", "USERPROFILE=" + root, "HOME=" + root}
			want := filepath.Join(root, ".codex")
			switch action {
			case "explicit":
				want = filepath.Join(root, "explicit")
				env = append(env, "CODEX_HOME="+want)
			case "relative":
				want = filepath.Join(cwd, "relative", "profile")
				env = append(env, "CODEX_HOME=relative/profile")
			case "last-value":
				want = filepath.Join(root, "last")
				env = append(env, "CODEX_HOME="+filepath.Join(root, "first"), "CODEX_HOME="+want)
			}
			plan, err := planContinuationCodex(cwd, os.Args[0], nil, env, codexLaunchSettings{}, acpHooks{})
			if err != nil {
				t.Fatal(err)
			}
			want, err = continuationScopePath(want)
			if err != nil || plan.home != want || continuationChildEnv(plan.command.Env, "CODEX_HOME") != want ||
				plan.selection.Profile != continuationCodexProfile(want) || plan.selection.Driver != codexNativeID ||
				!filepath.IsAbs(plan.command.Path) || plan.command.Process != nil || plan.used {
				t.Fatalf("plan scope or launch: %+v, %v", plan.selection, err)
			}
			if _, err := os.Stat(want); !os.IsNotExist(err) {
				t.Fatalf("planning created a home: %v", err)
			}
			if err := plan.checkScope(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSessionContinuationCodexPlanRejectsChangedOrUnavailableScope(t *testing.T) {
	for _, action := range []string{"no-workspace", "file-workspace", "file-home", "no-user-home", "different-home", "deleted-workspace"} {
		t.Run(action, func(t *testing.T) {
			cwd, root := t.TempDir(), t.TempDir()
			env := []string{"CODEX_HOME=" + filepath.Join(root, "home")}
			switch action {
			case "no-workspace":
				cwd = filepath.Join(cwd, "missing")
			case "file-workspace", "file-home":
				file := filepath.Join(root, "file")
				if err := os.WriteFile(file, nil, 0600); err != nil {
					t.Fatal(err)
				}
				if action == "file-home" {
					env = []string{"CODEX_HOME=" + file}
				} else {
					cwd = file
				}
			case "no-user-home":
				env = []string{"CODEX_HOME=", "HOME=", "USERPROFILE="}
			}
			plan, err := planContinuationCodex(cwd, os.Args[0], nil, env, codexLaunchSettings{}, acpHooks{})
			if action == "different-home" || action == "deleted-workspace" {
				if err != nil {
					t.Fatal(err)
				}
				if action == "different-home" {
					plan.command.Env = append(plan.command.Env, "CODEX_HOME="+filepath.Join(root, "other"))
				} else if err := os.Remove(cwd); err != nil {
					t.Fatal(err)
				}
				err = plan.checkScope()
			}
			if err == nil {
				t.Fatal("accepted invalid scope")
			}
		})
	}
}

func TestSessionContinuationCodexPlanChildEnvKeyCase(t *testing.T) {
	want := "exact"
	if runtime.GOOS == "windows" {
		want = "last"
	}
	if got := continuationChildEnv([]string{"CODEX_HOME=exact", "codex_home=last"}, "CODEX_HOME"); got != want {
		t.Fatalf("child environment key semantics: %q", got)
	}
}
