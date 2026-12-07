//go:build !js && !android && !ios

package workbench

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"example.com/pideck/internal/viewkit"
)

// startACP spawns an agent in dir and connects to it.
func startACP(dir, command string, args, env []string, onUpdate func(acpUpdate), onPermission func(acpPermission) string, onExit func(error)) (*acpClient, error) {
	return startExternalAgent(dir, command, args, env, nil, acpHooks{update: onUpdate, permission: onPermission, exit: onExit})
}

func externalAgentCommand(dir, command string, args, env []string) (*exec.Cmd, error) {
	if strings.TrimSpace(command) == "" {
		return nil, fmt.Errorf("没有 ACP 命令")
	}
	cmd, err := acpProcessCommand(context.Background(), command, args)
	if err != nil {
		return nil, err
	}
	cmd.Dir = dir
	cmd.Env = append(cmd.Env, agentProxy.env()...)
	cmd.Env = append(cmd.Env, env...)
	cmd.Env = append(cmd.Env, "PIDECK_V2=1")
	return cmd, nil
}

func startExternalAgent(dir, command string, args, env []string, codex *codexSession, hooks acpHooks, contained ...bool) (*acpClient, error) {
	cmd, err := externalAgentCommand(dir, command, args, env)
	if err != nil {
		return nil, err
	}
	return launchExternalAgentCommand(cmd, codex, hooks, nil, len(contained) > 0 && contained[0])
}

// The prepared command freezes the executable and child environment. Native
// continuations derive their profile from this same command before starting it.
func startExternalAgentCommand(cmd *exec.Cmd, codex *codexSession, hooks acpHooks, beforeStart func()) (*acpClient, error) {
	return launchExternalAgentCommand(cmd, codex, hooks, beforeStart, false)
}

func launchExternalAgentCommand(cmd *exec.Cmd, codex *codexSession, hooks acpHooks, beforeStart func(), contained bool) (*acpClient, error) {
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		// Start/Wait cannot close either stdin end when transport setup fails.
		_ = in.Close()
		_ = cmd.Stdin.(*os.File).Close()
		return nil, err
	}
	stderr := &ringBuffer{limit: 64 << 10}
	cmd.Stderr = stderr
	// Continuations consume their unstarted receipt only after transport setup,
	// while their caller still holds the writer lock through process creation.
	if beforeStart != nil {
		beforeStart()
	}
	var owner processContainment
	if contained {
		owner, err = startDelegatedProcess(cmd)
	} else {
		err = cmd.Start()
	}
	if err != nil {
		// Managed admission can fail before exec.Start owns pipe cleanup.
		_ = in.Close()
		_ = out.Close()
		_ = cmd.Stdin.(*os.File).Close()
		_ = cmd.Stdout.(*os.File).Close()
		return nil, err
	}
	c := &acpClient{cmd: cmd, in: in, stderr: stderr, codex: codex, containment: owner, pending: map[int]chan acpResponse{},
		done: make(chan struct{}), exited: make(chan struct{})}
	c.setHooks(hooks)
	trackACP(c)
	go func() {
		c.read(out)
		// EOF closes the transport, not necessarily its detached descendants.
		if c.containment == nil {
			killTree(cmd)
		} else {
			c.stopContainment()
		}
		_ = cmd.Wait()
		close(c.exited)
		if c.containment == nil {
			untrackACP(c)
		}
	}()
	return c, nil
}

// pid is the process id, 0 before it starts.
func (c *acpClient) pid() int {
	if c == nil || c.cmd == nil || c.cmd.Process == nil {
		return 0
	}
	return c.cmd.Process.Pid
}

// stderrText is the newest stderr, one line.
func (c *acpClient) stderrText() string {
	if c == nil || c.stderr == nil {
		return ""
	}
	return viewkit.FirstLine(c.stderr.String(), 160)
}

// stop closes the connection and the process.
func (c *acpClient) stop() {
	if c == nil {
		return
	}
	if c.containment != nil {
		_ = c.containment.prepareStop()
	}
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	_ = c.in.Close()
	select {
	case <-c.exited:
	case <-time.After(3 * time.Second):
		if c.containment == nil {
			killTree(c.cmd)
		} else {
			c.stopContainment()
		}
		select {
		case <-c.exited:
		case <-time.After(2 * time.Second):
		}
	}
	c.stopContainment()
}

func (c *acpClient) stopContainment() {
	if c.containment == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if c.containment.stop(ctx) == nil {
		untrackACP(c)
	}
}

// The app's live ACP processes, so quitting can stop them all.
var (
	acpMu      sync.Mutex
	acpTracked = map[*acpClient]struct{}{}
)

func trackACP(c *acpClient) {
	acpMu.Lock()
	acpTracked[c] = struct{}{}
	acpMu.Unlock()
}

func untrackACP(c *acpClient) {
	acpMu.Lock()
	delete(acpTracked, c)
	acpMu.Unlock()
}

// closeAllACP stops every agent process.
func closeAllACP() {
	acpMu.Lock()
	all := make([]*acpClient, 0, len(acpTracked))
	for c := range acpTracked {
		all = append(all, c)
	}
	// Each stopped client releases its own registration. Unknown container
	// ownership must survive a bulk stop just as it does an individual stop.
	acpMu.Unlock()
	for _, c := range all {
		c.stop()
	}
}

func (a *app) externalAgentTools(s *session, generation uint64, preset acpPreset) ([]string, []string, []any, func()) {
	closeTools := func() {}
	var servers []any
	args, env := preset.launchArgs(), preset.envList()
	if a.orchestration != nil && !s.Target.remote() && s.orchestrationID == "" {
		url, token, closeListener, err := a.startPrivateTools(s, a.orchestrationServer(s), func() bool {
			return s.orchestrationID == "" && s.acpGeneration == generation && s.backend == "acp"
		})
		if err == nil {
			closeTools = closeListener
			if preset.ID == codexNativeID {
				args = append(args, "-c", "mcp_servers.pideck_orchestration.url='"+url+"'",
					"-c", "mcp_servers.pideck_orchestration.bearer_token_env_var=PIDECK_V2_ORCHESTRATION_TOKEN")
				env = append(env, "PIDECK_V2_ORCHESTRATION_TOKEN="+token)
			} else {
				servers = []any{map[string]any{"type": "http", "name": "pideck-orchestration", "url": url,
					"headers": []map[string]string{{"name": "Authorization", "value": "Bearer " + token}}}}
			}
		} else {
			a.logEvent("error", "orchestration", s.ID, "private tool listener: %s", err)
		}
	}
	return args, env, servers, closeTools
}
