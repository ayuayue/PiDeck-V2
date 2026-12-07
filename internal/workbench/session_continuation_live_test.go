//go:build !js && !android && !ios

package workbench

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

// Both executables are this test binary. No installed CLI, credentials, network
// or model is involved in the ordinary pi -> Codex -> pi path below.
func liveContinuationExecutable(t *testing.T, name, testName string) string {
	t.Helper()
	dir := t.TempDir()
	code := "#!/bin/sh\nexec " + shellQuote(os.Args[0]) + " '-test.run=^" + testName + "$' -- \"$@\"\n"
	if filepath.Separator == '\\' {
		name += ".cmd"
		code = "@echo off\r\n\"" + os.Args[0] + "\" -test.run=^^" + testName + "$ -- %*\r\n"
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(code), 0700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSessionContinuationLivePiFixture(t *testing.T) {
	if os.Getenv("PIDECK_LIVE_FIXTURE") != "1" {
		return
	}
	arg := func(key string) string {
		for i, a := range os.Args {
			if a == key && i+1 < len(os.Args) {
				return os.Args[i+1]
			}
		}
		return ""
	}
	id, sessions := arg("--session-id"), arg("--session-dir")
	path := filepath.Join(sessions, id+".jsonl")
	cwd, _ := os.Getwd()
	out := json.NewEncoder(os.Stdout)
	count := 0
	parent := ""
	if id == "native-source" {
		parent, count = "a1", 2
	}
	writeTurn := func(text, answer string) {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		native := json.NewEncoder(file)
		if count == 0 {
			native.Encode(map[string]any{"type": "session", "version": 3, "id": id, "cwd": cwd, "timestamp": continuationPiTestTime})
		}
		user, assistant := fmt.Sprintf("u%d", count+1), fmt.Sprintf("a%d", count+2)
		native.Encode(continuationPiTestEntry(user, parent, continuationPiTestMessage("user", text)))
		native.Encode(continuationPiTestEntry(assistant, user, continuationPiTestMessage("assistant", answer)))
		count += 2
		parent = assistant
	}
	scan := bufio.NewScanner(os.Stdin)
	scan.Buffer(make([]byte, 4096), 1<<20)
	for scan.Scan() {
		var cmd map[string]any
		if json.Unmarshal(scan.Bytes(), &cmd) != nil {
			os.Exit(3)
		}
		kind, _ := cmd["type"].(string)
		data := any(map[string]any{})
		switch kind {
		case "get_state":
			state := map[string]any{"sessionId": id, "sessionFile": path, "messageCount": count, "isStreaming": false, "isCompacting": false, "pendingMessageCount": 0}
			continuationPiFixtureModel(state, 1)
			data = state
		case "prompt", "test/background":
			text, _ := cmd["message"].(string)
			if kind == "test/background" {
				text = "late source input"
			}
			writeTurn(text, "pi answer")
			data = map[string]any{"disposition": "started"}
			out.Encode(map[string]any{"type": "response", "id": cmd["id"], "command": kind, "success": true, "data": data})
			out.Encode(map[string]any{"type": "agent_start"})
			out.Encode(map[string]any{"type": "message_end", "message": continuationPiTestMessage("user", text)})
			out.Encode(map[string]any{"type": "message_end", "message": continuationPiTestMessage("assistant", "pi answer")})
			out.Encode(map[string]any{"type": "agent_end"})
			out.Encode(map[string]any{"type": "agent_settled"})
			continue
		case "abort":
			continue
		case "get_messages":
			data = map[string]any{"messages": []any{}}
		}
		out.Encode(map[string]any{"type": "response", "id": cmd["id"], "command": kind, "success": true, "data": data})
	}
	os.Exit(0)
}

func TestSessionContinuationLiveCodexFixture(t *testing.T) {
	if os.Getenv("PIDECK_LIVE_FIXTURE") != "1" {
		return
	}
	out := json.NewEncoder(os.Stdout)
	scan := bufio.NewScanner(os.Stdin)
	scan.Buffer(make([]byte, 4096), 1<<20)
	turns := 0
	pending := ""
	complete := func(id string) {
		out.Encode(map[string]any{"method": "item/completed", "params": map[string]any{"threadId": "native-target", "turnId": id, "item": map[string]string{"id": "reply", "type": "agentMessage", "text": "codex answer"}}})
		out.Encode(map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": "native-target", "turn": map[string]string{"id": id, "status": "completed"}}})
	}
	for scan.Scan() {
		var cmd struct {
			ID     int             `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(scan.Bytes(), &cmd) != nil {
			os.Exit(3)
		}
		if path := os.Getenv("PIDECK_LIVE_CODEX_LOG"); path != "" {
			log, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintln(log, cmd.Method)
			log.Close()
		}
		data := any(map[string]any{})
		switch cmd.Method {
		case "initialized":
			continue
		case "model/list":
			data = map[string]any{"data": []any{}}
		case "thread/start", "thread/resume":
			cwd, _ := os.Getwd()
			path := filepath.Join(os.Getenv("CODEX_HOME"), "sessions", "native-target.jsonl")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("{}\n"), 0600); err != nil {
				t.Fatal(err)
			}
			data = map[string]any{"thread": map[string]any{"id": "native-target", "cwd": cwd, "path": path}}
		case "test/complete":
			complete(pending)
			pending = ""
		case "turn/start":
			turns++
			id := fmt.Sprintf("native-turn-%d", turns)
			data = map[string]any{"turn": map[string]any{"id": id, "status": "inProgress"}}
			out.Encode(map[string]any{"id": cmd.ID, "result": data})
			out.Encode(map[string]any{"method": "turn/started", "params": map[string]any{"threadId": "native-target", "turn": map[string]string{"id": id}}})
			if turns == 1 && os.Getenv("PIDECK_LIVE_HOLD_CODEX") == "1" {
				pending = id
			} else {
				complete(id)
			}
			continue
		}
		out.Encode(map[string]any{"id": cmd.ID, "result": data})
	}
	os.Exit(0)
}

func continuationLiveSwitchFixture(t *testing.T) (*app, *nsgotest.App, *session, *piClient) {
	t.Helper()
	pi := liveContinuationExecutable(t, "pi", "TestSessionContinuationLivePiFixture")
	codex := liveContinuationExecutable(t, "codex", "TestSessionContinuationLiveCodexFixture")
	t.Setenv("PIDECK_LIVE_FIXTURE", "1")
	t.Setenv("PIDECK_LIVE_HOLD_CODEX", "1")
	t.Setenv("CODEX_HOME", t.TempDir())
	t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
	a, screen, s, _, _ := orchestrationFixture(t)
	file := filepath.Join(a.st.sessions, "native-source.jsonl")
	if err := os.MkdirAll(a.st.sessions, 0700); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	rows := []map[string]any{{"type": "session", "version": 3, "id": "native-source", "cwd": s.WS, "timestamp": continuationPiTestTime},
		continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "original task")),
		continuationPiTestEntry("a1", "u1", continuationPiTestMessage("assistant", "original answer"))}
	for _, row := range rows {
		line, _ := json.Marshal(row)
		raw = append(raw, append(line, '\n')...)
	}
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	client, err := startPi(localTarget, pi, s.WS, a.st.sessions, "native-source", "", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.stop)
	probe, probeCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer probeCancel()
	var nativeState struct {
		SessionID string `json:"sessionId"`
	}
	if err := client.callReserved(probe, map[string]any{"type": "get_state"}, &nativeState, 3*time.Second, nil); err != nil || nativeState.SessionID != "native-source" {
		t.Fatalf("fake source did not initialize: state=%+v err=%v stderr=%s", nativeState, err, client.stderrText())
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("continuation failed: manifest=%+v live=%+v notice=%q sourceStderr=%q", s.continuation, s.continuationLive, s.notice.GetUntracked(), client.stderrText())
			buf := make([]byte, 256<<10)
			n := runtime.Stack(buf, true)
			for _, trace := range strings.Split(string(buf[:n]), "\n\n") {
				if strings.Contains(trace, "runContinuationSwitch") {
					t.Log(trace)
				}
			}
		}
		screen.Post(func() { a.closeAgent(s) })
		screen.Settle()
		if s.agentStopped != nil {
			select {
			case <-s.agentStopped:
			case <-time.After(5 * time.Second):
				t.Error("continuation processes did not stop during cleanup")
			}
		}
	})
	screen.Post(func() {
		a.workspaceOf(s.WS).Sessions.Set([]*session{s})
		a.cfg.PiExecutable = pi
		s.engine, s.File = client, file
		s.loaded.Set(true)
		s.readySig.Set(true)
		s.turns.Set([]turn{{ID: "old", Prompt: "original task", Final: "original answer", Status: chat.Completed}})
		p := nativeCodexPreset()
		p.Command = codex
		if a.chooseSessionAgent(s, &p) != s || s.continuationNext == nil || s.acp != nil {
			t.Error("picker did not stage same-chat choice")
		}
		s.draft.Set("first target request")
		a.sendDraft(s, "")
	})
	screen.Settle()
	if !s.continuationInputHeld() && s.continuationError == nil {
		t.Fatalf("switch not submitted: next=%+v persona=%q notice=%q draft=%q trust=%v", s.continuationNext, s.personaID, s.notice.GetUntracked(), s.draft.GetUntracked(), a.projectTrusted(a.workspaceOf(s.WS)))
	}
	screen.WaitUntil(8*time.Second, func() bool {
		return s.continuationError != nil || s.acp != nil && s.acpSID == "native-target"
	})
	if s.continuationError != nil {
		t.Fatal(s.continuationError)
	}
	return a, screen, s, client
}

func TestSessionContinuationLiveOrdinarySwitchRetainsSource(t *testing.T) {
	a, screen, s, client := continuationLiveSwitchFixture(t)
	visibleChats := 1
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := client.callReserved(ctx, map[string]any{"type": "test/background"}, nil, time.Second, nil); err != nil {
		t.Fatal(err)
	}
	screen.WaitUntil(5*time.Second, func() bool {
		owner := s.continuationLive.owners[0]
		return len(owner.turns.GetUntracked()) > 1 && !owner.busyNow() && s.continuationLive.journal != nil
	})
	var written <-chan struct{}
	screen.Post(func() {
		written = s.continuationLive.journal
		if !s.continuationInputHeld() || s.acpSID != "native-target" {
			t.Error("late source output released or replaced the running target")
		}
		if a.submitTurn(s, "duplicate during handoff", nil, false) != "" || a.submitTurn(s.continuationLive.owners[0], "wrong owner", nil, false) != "" {
			t.Error("a running handoff or retained source accepted ordinary input")
		}
	})
	screen.Settle()
	// Attachment precedes turn/start. Complete only the acknowledged turn,
	// rather than racing the test control message with its native admission.
	screen.WaitUntil(5*time.Second, func() bool {
		s.acp.codex.mu.Lock()
		defer s.acp.codex.mu.Unlock()
		return s.acp.codex.active != nil && s.acp.codex.active.id != ""
	})
	// The sender owns the writer until its receipt/projection settles. Late
	// source rows queue behind it without blocking the running target.
	if err := s.acp.callContext(ctx, "test/complete", nil, nil, time.Second); err != nil {
		t.Fatal(err)
	}
	screen.WaitUntil(8*time.Second, func() bool {
		return s.continuationError != nil || s.continuation != nil && !s.continuationInputHeld() && !s.historyLoading
	})
	if s.continuationError != nil {
		t.Fatal(s.continuationError)
	}
	if s.acp == nil || s.acpPreset != codexNativeID || s.nativeHistoryOnly() || client.isClosed() {
		t.Fatal("target not promoted or source stopped")
	}
	if len(a.workspaceOf(s.WS).Sessions.GetUntracked()) != visibleChats {
		var ids []string
		for _, item := range a.workspaceOf(s.WS).Sessions.GetUntracked() {
			ids = append(ids, item.ID)
		}
		t.Fatalf("switch changed visible chats: before=%d after=%v logical=%s", visibleChats, ids, s.ID)
	}
	if written != nil {
		select {
		case <-written:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	history, err := a.st.readContinuationHistory(ctx, *s.continuation)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) < 3 || history[0].continuationSource.SegmentID == history[len(history)-1].continuationSource.SegmentID {
		t.Fatal("late source result lost its segment")
	}
	screen.WaitUntil(5*time.Second, func() bool { return !s.historyLoading })
	awaitOrdinary := func(prompt, final string) {
		t.Helper()
		screen.WaitUntil(5*time.Second, func() bool {
			if s.busyNow() || s.historyLoading {
				return false
			}
			for _, row := range s.turns.GetUntracked() {
				if row.Prompt == prompt && row.Final == final && row.Status == chat.Completed {
					return true
				}
			}
			return false
		})
		screen.Post(func() { written = s.continuationLive.journal })
		screen.Settle()
		if written != nil {
			select {
			case <-written:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		rows, err := a.st.readContinuationHistory(ctx, *s.continuation)
		if err != nil {
			t.Fatal(err)
		}
		matches := 0
		for _, row := range rows {
			if row.Prompt == prompt && row.Final == final && row.continuationSource.SegmentID == s.continuation.ActiveSegmentID {
				matches++
			}
		}
		if matches != 1 {
			t.Fatalf("ordinary request %q has %d committed results in its active segment", prompt, matches)
		}
	}
	screen.Post(func() { s.draft.Set("ordinary Codex request"); a.sendDraft(s, "") })
	awaitOrdinary("ordinary Codex request", "codex answer")
	screen.WaitUntil(5*time.Second, func() bool { return s.loaded.GetUntracked() && !s.historyLoading })
	screen.Post(func() {
		state, stateErr := a.continuationSourceState(s, 1)
		if stateErr != nil {
			t.Errorf("return to pi source was not ready: %+v: %v", state, stateErr)
			return
		}
		if a.chooseSessionAgent(s, nil) != s || s.continuationNext == nil {
			t.Error("return to pi did not select the independent same-chat target")
			return
		}
		s.draft.Set("back to pi")
		a.sendDraft(s, "")
		if !s.continuationInputHeld() {
			t.Errorf("return to pi was not submitted: notice=%q draft=%q", s.notice.GetUntracked(), s.draft.GetUntracked())
		}
	})
	screen.WaitUntil(8*time.Second, func() bool {
		return s.continuationError != nil || !s.continuationInputHeld() && !s.historyLoading && backendOf(s) == "pi"
	})
	if s.continuationError != nil {
		t.Fatal(s.continuationError)
	}
	if s.engine == nil || s.engine == client || s.nativeHistoryOnly() || len(s.continuation.Segments) != 3 {
		t.Fatal("pi target did not get a fresh native identity")
	}
	screen.Post(func() { s.draft.Set("ordinary pi request"); a.sendDraft(s, "") })
	awaitOrdinary("ordinary pi request", "pi answer")
	var lease *continuationWriterLease
	var stopped <-chan struct{}
	screen.Post(func() { lease = s.continuationLive.lease; a.closeAgent(s); stopped = s.agentStopped })
	screen.Settle()
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if !lease.closed || !client.isClosed() {
		t.Fatal("group close released before all processes exited")
	}
	if !strings.Contains(history[0].Prompt, "original task") {
		t.Fatal("original history lost")
	}
	screen.WaitUntil(time.Second, func() bool { return s.continuationLive == nil && !s.agentStopping })
	for _, owner := range a.all {
		if owner.continuationParent == s {
			t.Fatal("closed group left a hidden owner registered")
		}
	}
}

func TestSessionContinuationLiveCancelRetainsSourceWithoutReplay(t *testing.T) {
	log := filepath.Join(t.TempDir(), "codex-commands")
	t.Setenv("PIDECK_LIVE_CODEX_LOG", log)
	a, screen, s, source := continuationLiveSwitchFixture(t)
	screen.WaitUntil(5*time.Second, func() bool {
		s.acp.codex.mu.Lock()
		defer s.acp.codex.mu.Unlock()
		return s.acp.codex.active != nil && s.acp.codex.active.id != ""
	})
	var lease *continuationWriterLease
	screen.Post(func() {
		lease = s.continuationLive.lease
		a.stop(s)
	})
	screen.WaitUntil(8*time.Second, func() bool {
		return !s.continuationLive.busy && s.continuationError != nil
	})
	if source.isClosed() || lease.closed || !s.nativeHistoryOnly() {
		t.Fatal("cancellation stopped the retained source, released its writer, or enabled uncertain input")
	}
	manifest, err := a.st.readSessionContinuation(s.ID)
	if err != nil || manifest.PendingHandoffID == "" {
		t.Fatal("cancelled handoff lost its pending native identity", err)
	}
	pending, err := a.st.readSessionHandoff(s.ID, manifest.PendingHandoffID)
	if err != nil || pending.Phase != continuationAccepted || pending.NativeTurnID == "" {
		t.Fatalf("acknowledged native delivery was not retained after cancellation: %+v, %v", pending, err)
	}
	screen.Post(func() {
		if a.submitTurn(s, "must not replay", nil, false) != "" {
			t.Error("cancelled handoff accepted another ordinary send")
		}
	})
	screen.Settle()
	commands, err := os.ReadFile(log)
	if err != nil || strings.Count(string(commands), "turn/start\n") != 1 {
		t.Fatalf("cancellation replayed the native request: %q, %v", commands, err)
	}
	var stopped <-chan struct{}
	screen.Post(func() { a.closeAgent(s); stopped = s.agentStopped })
	screen.Settle()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled group did not release its processes")
	}
	if !source.isClosed() || !lease.closed {
		t.Fatal("explicit close did not drain the retained source and writer")
	}
}
