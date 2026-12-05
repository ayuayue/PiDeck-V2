//go:build !js && !android && !ios

package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSessionContinuationCodeBuddyPlanFreezesChildScopeWithoutLaunching(t *testing.T) {
	for _, action := range []string{"explicit", "relative", "default", "blank", "last-value", "literal-tilde", "other-home-variable", "existing-home"} {
		t.Run(action, func(t *testing.T) {
			cwd, root := t.TempDir(), t.TempDir()
			env := []string{"CODEBUDDY_CONFIG_DIR=", "HOME=" + root, "USERPROFILE=" + root}
			want := filepath.Join(root, ".codebuddy")
			switch action {
			case "explicit":
				want = filepath.Join(root, "explicit")
				env = append(env, "CODEBUDDY_CONFIG_DIR="+want)
			case "relative":
				want = filepath.Join(cwd, "relative", "profile")
				env = append(env, "CODEBUDDY_CONFIG_DIR=relative/profile")
			case "blank":
				env = append(env, "CODEBUDDY_CONFIG_DIR=  ")
			case "last-value":
				want = filepath.Join(root, "last")
				env = append(env, "CODEBUDDY_CONFIG_DIR="+filepath.Join(root, "first"), "CODEBUDDY_CONFIG_DIR="+want)
			case "literal-tilde":
				want = filepath.Join(cwd, "~", "profile")
				env = append(env, "CODEBUDDY_CONFIG_DIR=~/profile")
			case "other-home-variable":
				env = append(env, "CODEBUDDY_HOME="+filepath.Join(root, "not-the-config-dir"))
			case "existing-home":
				if err := os.Mkdir(want, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(want, "marker"), []byte("keep native data"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{"--acp", "--test-marker"}
			plan, err := planContinuationCodeBuddy(cwd, os.Args[0], args, env)
			if err != nil {
				t.Fatal(err)
			}
			want, err = continuationScopePath(want)
			if err != nil || plan.home != want || continuationChildEnv(plan.command.Env, "CODEBUDDY_CONFIG_DIR") != want ||
				plan.selection != (continuationBackendSelection{Driver: "acp", Preset: "codebuddy", Cwd: plan.command.Dir,
					Profile: continuationCodeBuddyProfile(want)}) || !filepath.IsAbs(plan.command.Path) || plan.command.Process != nil ||
				!slices.Equal(plan.command.Args[1:], args) || continuationChildEnv(plan.command.Env, "PIDECK_V2") != "1" {
				t.Fatalf("wrong frozen scope or command: %+v, %v", plan.selection, err)
			}
			if action == "existing-home" {
				if data, err := os.ReadFile(filepath.Join(want, "marker")); err != nil || string(data) != "keep native data" {
					t.Fatalf("planning changed native data: %v", err)
				}
			} else if _, err := os.Stat(want); !os.IsNotExist(err) {
				t.Fatalf("planning created a profile: %v", err)
			}
			if err := plan.checkScope(); err != nil {
				t.Fatal(err)
			}
			// A later parent-environment change must not change this child.
			t.Setenv("CODEBUDDY_CONFIG_DIR", filepath.Join(root, "other-parent-home"))
			if err := plan.checkScope(); err != nil {
				t.Fatalf("parent environment affected frozen command: %v", err)
			}
		})
	}
}

func TestSessionContinuationCodeBuddyPlanRejectsUnavailableScope(t *testing.T) {
	for _, action := range []string{"no-workspace", "file-workspace", "file-home", "no-user-home", "empty-command", "missing-command"} {
		t.Run(action, func(t *testing.T) {
			cwd, root := t.TempDir(), t.TempDir()
			command := os.Args[0]
			env := []string{"CODEBUDDY_CONFIG_DIR=" + filepath.Join(root, "home")}
			switch action {
			case "no-workspace":
				cwd = filepath.Join(cwd, "missing")
			case "file-workspace", "file-home":
				file := filepath.Join(root, "file")
				if err := os.WriteFile(file, nil, 0600); err != nil {
					t.Fatal(err)
				}
				if action == "file-workspace" {
					cwd = file
				} else {
					env = []string{"CODEBUDDY_CONFIG_DIR=" + file}
				}
			case "no-user-home":
				env = []string{"CODEBUDDY_CONFIG_DIR=", "HOME=", "USERPROFILE="}
			case "empty-command":
				command = ""
			case "missing-command":
				command = filepath.Join(root, "missing-codebuddy")
			}
			if _, err := planContinuationCodeBuddy(cwd, command, []string{"--acp"}, env); err == nil {
				t.Fatal("accepted unavailable launch scope")
			}
		})
	}
}

func TestSessionContinuationCodeBuddyPlanRejectsMutationBeforeUse(t *testing.T) {
	for _, action := range []string{"executable", "args", "environment", "home-env", "workspace", "deleted-workspace", "home-file", "profile", "preset", "driver", "target"} {
		t.Run(action, func(t *testing.T) {
			cwd, root := t.TempDir(), t.TempDir()
			plan, err := planContinuationCodeBuddy(cwd, os.Args[0], []string{"--acp"}, []string{"CODEBUDDY_CONFIG_DIR=" + filepath.Join(root, "home")})
			if err != nil {
				t.Fatal(err)
			}
			switch action {
			case "executable":
				plan.command.Path = filepath.Join(root, "other-command")
			case "args":
				plan.command.Args[1] = "--resume"
			case "environment":
				plan.command.Env[0] += "changed"
			case "home-env":
				plan.command.Env = append(plan.command.Env, "CODEBUDDY_CONFIG_DIR="+filepath.Join(root, "other"))
			case "workspace":
				plan.command.Dir = root
			case "deleted-workspace":
				if err := os.Remove(cwd); err != nil {
					t.Fatal(err)
				}
			case "home-file":
				if err := os.WriteFile(plan.home, nil, 0600); err != nil {
					t.Fatal(err)
				}
			case "profile":
				plan.selection.Profile = "other-profile"
			case "preset":
				plan.selection.Preset = "other-preset"
			case "driver":
				plan.selection.Driver = "pi"
			case "target":
				plan.selection.Target = "remote"
			}
			if err := plan.checkScope(); err == nil {
				t.Fatal("accepted changed launch scope")
			}
			if plan.command.Process != nil {
				t.Fatal("scope check launched a process")
			}
		})
	}
	for _, plan := range []*continuationCodeBuddyPlan{nil, {}} {
		if err := plan.checkScope(); err == nil {
			t.Fatal("accepted missing launch plan")
		}
	}
}

func TestSessionContinuationCodeBuddyPlanRechecksAncestorAliases(t *testing.T) {
	cwd, root := t.TempDir(), t.TempDir()
	link, target := filepath.Join(root, "alias"), filepath.Join(root, "real")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	plan, err := planContinuationCodeBuddy(cwd, os.Args[0], []string{"--acp"}, []string{"CODEBUDDY_CONFIG_DIR=" + filepath.Join(link, "profile")})
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := continuationScopePath(filepath.Join(target, "profile"))
	if err != nil || plan.home != resolved {
		t.Fatalf("profile did not canonicalize existing ancestor: %q, %v", plan.home, err)
	}
	if err := os.Symlink(cwd, plan.home); err != nil {
		t.Fatal(err)
	}
	if err := plan.checkScope(); err == nil {
		t.Fatal("accepted a new profile symlink into another scope")
	}
}
