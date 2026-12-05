//go:build !js && !android && !ios

package workbench

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

// This freezes a candidate CodeBuddy configuration scope, not a native binding.
// Product-specific configuration can override CODEBUDDY_CONFIG_DIR; startup
// must verify creation of a fresh transcript in this scope before binding it.
type continuationCodeBuddyPlan struct {
	mu          sync.Mutex
	used        bool
	command     *exec.Cmd
	selection   continuationBackendSelection
	home        string
	executable  string
	args        []string
	environment []string
}

func planContinuationCodeBuddy(cwd, command string, args, env []string) (*continuationCodeBuddyPlan, error) {
	cwd, err := continuationScopePath(cwd)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(cwd)
	if err != nil || !info.IsDir() {
		return nil, errors.New("CodeBuddy workspace is not a directory")
	}
	cmd, err := externalAgentCommand(cwd, command, args, env)
	if err != nil {
		return nil, err
	}
	childEnv := cmd.Environ()
	home := continuationChildEnv(childEnv, "CODEBUDDY_CONFIG_DIR")
	if strings.TrimSpace(home) == "" {
		key := "HOME"
		if runtime.GOOS == "windows" {
			key = "USERPROFILE"
		}
		userHome := continuationChildEnv(childEnv, key)
		if !filepath.IsAbs(userHome) {
			return nil, errors.New("CodeBuddy child environment has no absolute user home")
		}
		home = filepath.Join(userHome, ".codebuddy")
	} else if !filepath.IsAbs(home) {
		// The native resolver returns this value verbatim. Relative paths are
		// relative to the child's cwd; it does not expand a literal '~'.
		home = filepath.Join(cwd, home)
	}
	home, err = continuationScopePath(home)
	if err != nil {
		return nil, err
	}
	cmd.Env = append(childEnv, "CODEBUDDY_CONFIG_DIR="+home)
	plan := &continuationCodeBuddyPlan{command: cmd, home: home, executable: cmd.Path,
		args: slices.Clone(cmd.Args), environment: slices.Clone(cmd.Env),
		selection: continuationBackendSelection{Driver: "acp", Preset: "codebuddy",
			Profile: continuationCodeBuddyProfile(home), Cwd: cwd}}
	if err := plan.checkScope(); err != nil {
		return nil, err
	}
	return plan, nil
}

func continuationCodeBuddyProfile(home string) string {
	return "codebuddy-config-dir-" + continuationContentHash([]byte(pathKey(home)))
}

func (plan *continuationCodeBuddyPlan) checkScope() error {
	if plan == nil || plan.command == nil {
		return errors.New("missing CodeBuddy launch plan")
	}
	cmd := plan.command
	if cmd.Path != plan.executable || !slices.Equal(cmd.Args, plan.args) || !slices.Equal(cmd.Env, plan.environment) {
		return errors.New("prepared CodeBuddy command or environment changed")
	}
	if plan.selection.Target != "" || plan.selection.Driver != "acp" || plan.selection.Preset != "codebuddy" {
		return errors.New("prepared CodeBuddy backend changed")
	}
	cwd, err := continuationScopePath(cmd.Dir)
	if err != nil || !samePath(cwd, plan.selection.Cwd) {
		return errors.New("prepared CodeBuddy workspace changed")
	}
	info, err := os.Stat(cwd)
	if err != nil || !info.IsDir() {
		return errors.New("prepared CodeBuddy workspace is unavailable")
	}
	home, err := continuationScopePath(continuationChildEnv(cmd.Env, "CODEBUDDY_CONFIG_DIR"))
	if err != nil || !samePath(home, plan.home) || continuationCodeBuddyProfile(home) != plan.selection.Profile {
		return errors.New("prepared CodeBuddy profile changed")
	}
	info, err = os.Stat(home)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("CodeBuddy home is not a directory")
	}
	return nil
}
