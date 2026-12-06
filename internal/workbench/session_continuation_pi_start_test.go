//go:build !js && !android && !ios

package workbench

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Only this test binary can act as pi. No PATH lookup, external CLI or model.
func TestSessionContinuationPiStartupProtocolFixture(t *testing.T) {
	mode := os.Getenv("PIDECK_PI_START_FIXTURE")
	if mode == "" {
		return
	}
	cwd, _ := os.Getwd()
	path := os.Getenv("PIDECK_PI_START_NATIVE_PATH")
	id := os.Getenv("PIDECK_PI_START_NATIVE_ID")
	launch, _ := json.Marshal(map[string]string{"cwd": cwd, "agentDir": os.Getenv("PI_CODING_AGENT_DIR")})
	if err := os.WriteFile(os.Getenv("PIDECK_PI_START_LAUNCH"), launch, 0600); err != nil {
		os.Exit(3)
	}
	log, err := os.OpenFile(os.Getenv("PIDECK_PI_START_COMMANDS"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		os.Exit(3)
	}
	defer log.Close()
	scan := bufio.NewScanner(os.Stdin)
	requests := 0
	for scan.Scan() {
		var cmd map[string]any
		if json.Unmarshal(scan.Bytes(), &cmd) != nil {
			os.Exit(3)
		}
		fmt.Fprintln(log, cmd["type"])
		if cmd["type"] == "abort" {
			continue
		}
		if cmd["type"] != "get_state" {
			os.Exit(3)
		}
		requests++
		if mode == "hang" {
			continue
		}
		state := map[string]any{"sessionId": id, "sessionFile": path, "messageCount": 0, "pendingMessageCount": 0, "isStreaming": false, "isCompacting": false}
		continuationPiFixtureModel(state, requests)
		command := "get_state"
		switch mode {
		case "wrong-id":
			state["sessionId"] = "other-native"
		case "missing-message-count":
			delete(state, "messageCount")
		case "streaming":
			state["isStreaming"] = true
		case "compacting":
			state["isCompacting"] = true
		case "history":
			state["messageCount"] = 1
		case "pending":
			state["pendingMessageCount"] = 1
		case "negative-count":
			state["messageCount"] = -1
		case "changed-path":
			if requests > 1 {
				state["sessionFile"] = filepath.Join(filepath.Dir(path), "changed.jsonl")
			}
		case "wrong-command":
			if requests > 1 {
				command = "get_messages"
			}
		case "event":
			if requests > 1 {
				fmt.Fprintln(os.Stdout, `{"type":"agent_start"}`)
			}
		}
		raw, _ := json.Marshal(map[string]any{"type": "response", "id": cmd["id"], "command": command, "success": true, "data": state})
		fmt.Fprintln(os.Stdout, string(raw))
	}
	os.Exit(0)
}

func continuationPiStartFixture(t *testing.T, mode string, change ...func(*continuationHandoff)) (*store, continuationSwitch, *continuationWriterLease, *continuationPiPlan, continuationSourceFiles, string, string) {
	t.Helper()
	root, cwd := t.TempDir(), t.TempDir()
	nativeID := "new-pi-native"
	sessions := filepath.Join(root, "sessions")
	cmd, err := localTarget.command(os.Args[0], cwd, sessions, nativeID, "", []string{"-test.run=^TestSessionContinuationPiStartupProtocolFixture$", "--", "--mode", "rpc"})
	if err != nil {
		t.Fatal(err)
	}
	launch, commands := filepath.Join(root, "launch.json"), filepath.Join(root, "commands.txt")
	cmd.Env = append(os.Environ(), "PI_CODING_AGENT_DIR="+filepath.Join(root, "agent"),
		"PIDECK_PI_START_FIXTURE="+mode, "PIDECK_PI_START_NATIVE_ID="+nativeID,
		"PIDECK_PI_START_NATIVE_PATH="+filepath.Join(sessions, "new.jsonl"), "PIDECK_PI_START_LAUNCH="+launch, "PIDECK_PI_START_COMMANDS="+commands)
	plan, err := scopedContinuationPiPlan(cmd, sessions, nativeID)
	if err != nil {
		t.Fatal(err)
	}
	st, m, draft := continuationContextFixture(t)
	m.Segments[0].Binding.NativePath = filepath.Join(root, "source.jsonl")
	if err := os.WriteFile(m.Segments[0].Binding.NativePath, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	m, err = st.saveSessionContinuation(m)
	if err != nil {
		t.Fatal(err)
	}
	source, err := captureContinuationSource(context.Background(), m, nil)
	if err != nil {
		t.Fatal(err)
	}
	draft.Target = plan.selection
	for _, apply := range change {
		apply(&draft)
	}
	h, err := st.buildSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := st.prepareContinuationSwitch(context.Background(), m.Revision, h)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := st.acquireContinuationWriter(context.Background(), m.SessionID, []continuationNativeBinding{m.Segments[0].Binding})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lease.Close() })
	return st, c, lease, plan, source, launch, commands
}

func cleanupContinuationPiRuntime(t *testing.T, run *continuationPiRuntime) {
	t.Helper()
	if run == nil {
		return
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := run.stop(ctx); err != nil {
			t.Error(err)
		}
	})
}

func TestSessionContinuationPiStartupBindsFreshIdentityWithoutPrompt(t *testing.T) {
	st, c, lease, plan, source, launch, commands := continuationPiStartFixture(t, "empty")
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(t.TempDir(), "changed-parent"))
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	run, ready, err := st.startContinuationPi(ctx, c.token(), lease, plan, source, settledContinuationSource(c.Handoff.Generation))
	cleanupContinuationPiRuntime(t, run)
	if err != nil || ready.Handoff.Phase != continuationTargetReady || run.binding.NativeSessionID != plan.nativeID || len(lease.bindings) != 2 {
		t.Fatalf("startup = %+v, %v", ready, err)
	}
	var child map[string]string
	raw, err := os.ReadFile(launch)
	if err != nil || json.Unmarshal(raw, &child) != nil || !samePath(child["cwd"], plan.selection.Cwd) || !samePath(child["agentDir"], plan.agentDir) {
		t.Fatalf("child scope = %s, %v", raw, err)
	}
	if raw, err := os.ReadFile(commands); err != nil || string(raw) != "get_state\nget_state\n" {
		t.Fatalf("startup commands = %q, %v", raw, err)
	}
	if _, err := os.Stat(run.binding.NativePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty startup claims an existing transcript: %v", err)
	}
	if err := run.client.write(map[string]any{"type": "prompt", "message": "must stay fenced"}); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("target input bypassed fence: %v", err)
	}
	if _, _, err := st.startContinuationPi(ctx, c.token(), lease, plan, source, settledContinuationSource(c.Handoff.Generation)); err == nil {
		t.Fatal("launched a plan twice")
	}
}
