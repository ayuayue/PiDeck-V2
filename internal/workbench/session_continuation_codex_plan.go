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

// A plan freezes the actual child command before its scope is persisted. It
// never launches, creates a profile directory, or reads credentials.
type continuationCodexPlan struct {
	mu         sync.Mutex
	used       bool
	command    *exec.Cmd
	selection  continuationBackendSelection
	home       string
	settings   codexLaunchSettings
	hooks      acpHooks
	executable string
	args       []string
}

func planContinuationCodex(cwd, command string, args, env []string, settings codexLaunchSettings, hooks acpHooks) (*continuationCodexPlan, error) {
	cwd, err := continuationScopePath(cwd)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(cwd)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("Codex workspace is not a directory")
	}
	cmd, err := externalAgentCommand(cwd, command, args, env)
	if err != nil {
		return nil, err
	}
	childEnv := cmd.Environ()
	home := continuationChildEnv(childEnv, "CODEX_HOME")
	if home == "" {
		key := "HOME"
		if runtime.GOOS == "windows" {
			key = "USERPROFILE"
		}
		userHome := continuationChildEnv(childEnv, key)
		if !filepath.IsAbs(userHome) {
			return nil, errors.New("Codex child environment has no absolute user home")
		}
		home = filepath.Join(userHome, ".codex")
	} else if !filepath.IsAbs(home) {
		home = filepath.Join(cwd, home)
	}
	home, err = continuationScopePath(home)
	if err != nil {
		return nil, err
	}
	if err := continuationCodexHomeDirectory(home); err != nil {
		return nil, err
	}
	// Pin the resolved home so changes to the parent's environment cannot
	// silently launch the prepared handoff in another profile.
	cmd.Env = append(childEnv, "CODEX_HOME="+home)
	return &continuationCodexPlan{command: cmd, home: home, settings: settings, hooks: hooks,
		executable: cmd.Path, args: slices.Clone(cmd.Args),
		selection: continuationBackendSelection{Driver: codexNativeID, Profile: continuationCodexProfile(home), Cwd: cwd}}, nil
}

func continuationCodexProfile(home string) string {
	return "codex-home-" + continuationContentHash([]byte(pathKey(home)))
}

func continuationChildEnv(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		name, value, ok := strings.Cut(env[i], "=")
		if ok && (name == key || runtime.GOOS == "windows" && strings.EqualFold(name, key)) {
			return value
		}
	}
	return ""
}

// Resolve existing ancestors too: a first-use profile need not exist yet, but
// an alias of its parent must not create a second profile/writer identity.
func continuationScopePath(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("empty native scope path")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	var suffix []string
	for current := filepath.Clean(absolute); ; current = filepath.Dir(current) {
		resolved, err := filepath.EvalSymlinks(current)
		if err == nil {
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			return resolved, nil
		}
		if !errors.Is(err, os.ErrNotExist) || filepath.Dir(current) == current {
			return "", err
		}
		suffix = append(suffix, filepath.Base(current))
	}
}

func (plan *continuationCodexPlan) checkScope() error {
	if plan.command.Path != plan.executable || !slices.Equal(plan.command.Args, plan.args) {
		return errors.New("prepared Codex command changed")
	}
	cwd, err := continuationScopePath(plan.command.Dir)
	if err != nil || !samePath(cwd, plan.selection.Cwd) {
		return errors.New("prepared Codex workspace changed")
	}
	info, err := os.Stat(cwd)
	if err != nil || !info.IsDir() {
		return errors.New("prepared Codex workspace is unavailable")
	}
	home, err := continuationScopePath(continuationChildEnv(plan.command.Env, "CODEX_HOME"))
	if err != nil || !samePath(home, plan.home) || continuationCodexProfile(home) != plan.selection.Profile {
		return errors.New("prepared Codex profile changed")
	}
	return continuationCodexHomeDirectory(home)
}

func (plan *continuationCodexPlan) checkNativePath(path string) error {
	if path == "" {
		return nil // Older servers may omit it; this is not native visibility proof.
	}
	resolved, err := continuationCodexNativePath(path)
	if err != nil {
		return err
	}
	home, err := continuationCodexNativePath(plan.home)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(home, resolved)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return errors.New("Codex transcript is outside the prepared home")
	}
	return nil
}

func continuationCodexHomeDirectory(home string) error {
	info, err := os.Stat(home)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("Codex home is not a directory")
	}
	return nil
}
