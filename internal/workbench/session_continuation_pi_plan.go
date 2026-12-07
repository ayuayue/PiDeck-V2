//go:build !js && !android && !ios

package workbench

import (
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
)

// A new pi segment always gets a new native identity, including a return to pi.
// Planning pins configuration and transcript scopes without starting a process.
type continuationPiPlan struct {
	mu         sync.Mutex
	used       bool
	command    *exec.Cmd
	executable string
	args       []string
	selection  continuationBackendSelection
	agentDir   string
	sessions   string
	nativeID   string
}

func planContinuationPi(cwd, piPath, sessions string, local ...piLocalTools) (*continuationPiPlan, error) {
	if len(local) > 0 && local[0].modelProbe {
		return nil, errors.New("pi continuation requires persistent sessions")
	}
	cwd, err := continuationScopePath(cwd)
	if err != nil {
		return nil, err
	}
	sessions, err = continuationScopePath(sessions)
	if err != nil {
		return nil, err
	}
	nativeID := rand.Text()
	cmd, err := buildPiCommand(localTarget, piPath, cwd, sessions, nativeID, "", local...)
	if err != nil {
		return nil, err
	}
	return scopedContinuationPiPlan(cmd, sessions, nativeID)
}

func scopedContinuationPiPlan(cmd *exec.Cmd, sessions, nativeID string) (*continuationPiPlan, error) {
	if cmd == nil || !validContinuationID(nativeID) {
		return nil, errors.New("pi startup requires a fresh native identity and command")
	}
	cwd, err := continuationScopePath(cmd.Dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(cwd)
	if err != nil || !info.IsDir() {
		return nil, errors.New("pi workspace is not a directory")
	}
	sessions, err = continuationScopePath(sessions)
	if err != nil {
		return nil, err
	}
	if err := continuationPiScopeDirectory(sessions); err != nil {
		return nil, err
	}
	childEnv := cmd.Environ()
	agentDir := continuationChildEnv(childEnv, "PI_CODING_AGENT_DIR")
	homeKey := "HOME"
	if runtime.GOOS == "windows" {
		homeKey = "USERPROFILE"
	}
	home := continuationChildEnv(childEnv, homeKey)
	if agentDir == "" || agentDir == "~" || strings.HasPrefix(agentDir, "~/") || strings.HasPrefix(agentDir, `~\`) {
		if !filepath.IsAbs(home) {
			return nil, errors.New("pi child environment has no absolute user home")
		}
		if agentDir == "" {
			agentDir = filepath.Join(home, ".pi", "agent")
		} else {
			agentDir = filepath.Join(home, strings.TrimLeft(agentDir[1:], `/\`))
		}
	} else if !filepath.IsAbs(agentDir) {
		agentDir = filepath.Join(cwd, agentDir)
	}
	agentDir, err = continuationScopePath(agentDir)
	if err != nil {
		return nil, err
	}
	if err := continuationPiScopeDirectory(agentDir); err != nil {
		return nil, err
	}
	cmd.Dir = cwd
	cmd.Env = append(childEnv, "PI_CODING_AGENT_DIR="+agentDir)
	return &continuationPiPlan{command: cmd, executable: cmd.Path, args: slices.Clone(cmd.Args), nativeID: nativeID, sessions: sessions, agentDir: agentDir,
		selection: continuationBackendSelection{Driver: "pi", Profile: continuationPiProfile(agentDir), Cwd: cwd}}, nil
}

func continuationPiProfile(agentDir string) string {
	return "pi-agent-dir-" + continuationContentHash([]byte(pathKey(agentDir)))
}

func (plan *continuationPiPlan) checkScope() error {
	if plan.command.Path != plan.executable || !slices.Equal(plan.command.Args, plan.args) {
		return errors.New("prepared pi command changed")
	}
	cwd, err := continuationScopePath(plan.command.Dir)
	if err != nil || !samePath(cwd, plan.selection.Cwd) {
		return errors.New("prepared pi workspace changed")
	}
	info, err := os.Stat(cwd)
	if err != nil || !info.IsDir() {
		return errors.New("prepared pi workspace is unavailable")
	}
	agentDir, err := continuationScopePath(continuationChildEnv(plan.command.Env, "PI_CODING_AGENT_DIR"))
	if err != nil || !samePath(agentDir, plan.agentDir) || continuationPiProfile(agentDir) != plan.selection.Profile {
		return errors.New("prepared pi profile changed")
	}
	sessions, err := continuationScopePath(plan.sessions)
	if err != nil || !samePath(sessions, plan.sessions) {
		return errors.New("prepared pi transcript directory changed")
	}
	if err := continuationPiScopeDirectory(agentDir); err != nil {
		return err
	}
	return continuationPiScopeDirectory(sessions)
}

func continuationPiScopeDirectory(path string) error {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("pi native scope is not a directory")
	}
	return nil
}

func (plan *continuationPiPlan) checkNewPath(path string) error {
	if err := plan.checkTranscriptPath(path); err != nil {
		return err
	}
	// Current pi defers creation until the first user message. Never adopt an
	// existing transcript under a command that was prepared for a fresh segment.
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return errors.New("pi startup did not produce an unused transcript path")
	}
	return nil
}

func (plan *continuationPiPlan) checkTranscriptPath(path string) error {
	if !filepath.IsAbs(path) {
		return errors.New("pi did not return an absolute transcript path")
	}
	resolved, err := continuationScopePath(path)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(plan.sessions, resolved)
	if err != nil || rel == "." || !filepath.IsLocal(rel) || filepath.Ext(path) != ".jsonl" {
		return errors.New("pi transcript is outside the prepared session directory")
	}
	return nil
}
