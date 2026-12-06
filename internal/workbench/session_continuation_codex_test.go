//go:build !js && !android && !ios

package workbench

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"example.com/pideck/internal/remotewire"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSessionContinuationCodexProtocolFixture(t *testing.T) {
	mode := os.Getenv("PIDECK_CONTINUATION_CODEX_FIXTURE")
	if mode == "" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	out := json.NewEncoder(os.Stdout)
	write := func(v any) {
		if err := out.Encode(v); err != nil {
			t.Fatal(err)
		}
	}
	starts := 0
	for scanner.Scan() {
		var msg struct {
			ID     int             `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			t.Fatal(err)
		}
		result := any(map[string]any{})
		switch msg.Method {
		case "initialize":
			if path := os.Getenv("PIDECK_CONTINUATION_CODEX_LAUNCH_PACKET"); path != "" {
				cwd, err := os.Getwd()
				if err != nil {
					t.Fatal(err)
				}
				packet, _ := json.Marshal(map[string]string{"home": os.Getenv("CODEX_HOME"), "cwd": cwd})
				if err := os.WriteFile(path, packet, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "initialize-hang" {
				continue
			}
		case "initialized":
			continue
		case "thread/start":
			if mode == "open-disconnect" {
				return
			}
			var p struct {
				Cwd string `json:"cwd"`
			}
			if err := json.Unmarshal(msg.Params, &p); err != nil {
				t.Fatal(err)
			}
			if mode == "wrong-cwd" {
				p.Cwd = filepath.Join(p.Cwd, "different")
			}
			result = map[string]any{"thread": map[string]any{"id": "native-target", "cwd": p.Cwd, "path": os.Getenv("PIDECK_CONTINUATION_CODEX_THREAD_PATH")}}
		case "model/list":
			result = map[string]any{"data": []any{}}
		case "turn/start":
			starts++
			if starts != 1 {
				t.Fatal("request was replayed")
			}
			if err := os.WriteFile(os.Getenv("PIDECK_CONTINUATION_CODEX_PACKET"), msg.Params, 0600); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "lost-response":
				return
			case "no-id":
				result = map[string]any{"turn": map[string]string{"status": "inProgress"}}
			case "mismatch":
				write(map[string]any{"method": "turn/started", "params": map[string]any{"threadId": "native-target", "turn": map[string]string{"id": "different-turn"}}})
				fallthrough
			default:
				result = map[string]any{"turn": map[string]string{"id": "native-turn", "status": "inProgress"}}
			}
			if mode == "projection-early" {
				write(map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": "native-target", "turn": map[string]string{"id": "other-turn", "status": "completed"}}})
				write(map[string]any{"method": "item/agentMessage/delta", "params": map[string]any{"threadId": "native-target", "turnId": "other-turn", "itemId": "reply", "delta": "foreign"}})
				write(map[string]any{"method": "item/completed", "params": map[string]any{"threadId": "native-target", "turnId": "native-turn", "item": map[string]string{"id": "reply", "type": "agentMessage", "text": "early answer"}}})
				write(map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": "native-target", "turn": map[string]string{"id": "native-turn", "status": "completed"}}})
				write(map[string]any{"method": "item/agentMessage/delta", "params": map[string]any{"threadId": "native-target", "turnId": "native-turn", "itemId": "reply", "delta": "late"}})
			}
		case "test/events":
			var p struct {
				Events []json.RawMessage `json:"events"`
			}
			if err := json.Unmarshal(msg.Params, &p); err != nil {
				t.Fatal(err)
			}
			for _, event := range p.Events {
				write(event)
			}
		case "test/finish":
			status := "completed"
			if mode == "failed" || mode == "interrupted" {
				status = mode
			}
			write(map[string]any{"method": "turn/completed", "params": map[string]any{"threadId": "native-target", "turn": map[string]string{"id": "native-turn", "status": status}}})
		case "test/disconnect":
			return
		default:
			t.Fatalf("unexpected method %s", msg.Method)
		}
		write(map[string]any{"id": msg.ID, "result": result})
	}
}

func continuationCodexFixture(t *testing.T, mode string) (*store, continuationSwitch, *continuationWriterLease, *acpClient, continuationNativeBinding, string) {
	t.Helper()
	t.Setenv("PIDECK_CONTINUATION_CODEX_FIXTURE", mode)
	packet := filepath.Join(t.TempDir(), "packet.json")
	t.Setenv("PIDECK_CONTINUATION_CODEX_PACKET", packet)
	st, _, draft := continuationContextFixture(t)
	m, err := st.readSessionContinuation(draft.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()
	draft.Target.Cwd = cwd
	draft.Request.Images = []remotewire.Image{{Data: []byte{0, 1, 2}, MimeType: "image/png", Name: "current.png"}}
	h, err := st.buildSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := st.prepareContinuationSwitch(context.Background(), m.Revision, h)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := st.acquireContinuationWriter(context.Background(), m.SessionID, []continuationNativeBinding{m.Segments[0].Binding})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lease.Close() })
	client, err := startExternalAgent(cwd, os.Args[0], []string{"-test.run=^TestSessionContinuationCodexProtocolFixture$"}, nil, &codexSession{}, acpHooks{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		client.stop()
		select {
		case <-client.exited:
		case <-time.After(5 * time.Second):
			t.Error("fixture did not exit; native lease cannot be retired safely")
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if _, err := client.initializeContext(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.newSession(cwd); err != nil {
		t.Fatal(err)
	}
	binding := continuationNativeBinding{Driver: codexNativeID, Profile: h.Target.Profile, Cwd: cwd, NativeSessionID: client.codexThreadID()}
	if err := lease.addBinding(ctx, st, binding); err != nil {
		t.Fatal(err)
	}
	ready, err := st.bindContinuationSwitch(ctx, prepared.token(), continuationSegment{ID: h.TargetSegmentID, HandoffID: h.ID, Binding: binding}, ctx.Err)
	if err != nil {
		t.Fatal(err)
	}
	return st, ready, lease, client, binding, packet
}

func waitContinuationCodexAccepted(t *testing.T, st *store, c continuationSwitch) {
	t.Helper()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
		if err == nil && h.Phase == continuationAccepted && h.NativeTurnID == "native-turn" {
			return
		}
		select {
		case <-ticker.C:
		case <-timer.C:
			t.Fatalf("acceptance was not durably observed: %+v, %v", h, err)
		}
	}
}

func TestSessionContinuationCodexAcknowledgesBeforeTerminalAndNeverReplays(t *testing.T) {
	for _, mode := range []string{"completed", "failed", "disconnect", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, client, binding, packet := continuationCodexFixture(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			type outcome struct {
				c      continuationSwitch
				result codexPromptResult
				err    error
			}
			done := make(chan outcome, 1)
			go func() {
				updated, result, err := st.sendContinuationCodex(ctx, c.token(), lease, client, binding, settledContinuationSource(c.Handoff.Generation))
				done <- outcome{updated, result, err}
			}()
			waitContinuationCodexAccepted(t, st, c)
			select {
			case got := <-done:
				t.Fatalf("returned before native terminal: %+v", got)
			default:
			}
			raw, err := os.ReadFile(packet)
			if err != nil {
				t.Fatal(err)
			}
			var sent struct {
				ThreadID string `json:"threadId"`
				Input    []struct {
					Text string `json:"text"`
					URL  string `json:"url"`
				} `json:"input"`
			}
			if err := json.Unmarshal(raw, &sent); err != nil || sent.ThreadID != binding.NativeSessionID || len(sent.Input) != 2 || sent.Input[1].URL != "data:image/png;base64,AAEC" || sent.Input[0].Text != c.Handoff.History+c.Handoff.Request.Text {
				t.Fatalf("frozen packet changed: %s, %v", raw, err)
			}
			if mode == "cancel" {
				cancel()
			} else {
				method := "test/finish"
				if mode == "disconnect" {
					method = "test/disconnect"
				}
				_ = client.callContext(ctx, method, nil, nil, time.Second)
			}
			var got outcome
			select {
			case got = <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("native result did not settle")
			}
			want := continuationCompleted
			if mode == "disconnect" || mode == "cancel" {
				want = continuationAccepted
			}
			if got.c.Handoff.Phase != want || got.result.TurnID != "native-turn" {
				t.Fatalf("result: %+v, %+v, %v", got.c.Handoff, got.result, got.err)
			}
			if (got.err != nil) != (mode != "completed") {
				t.Fatalf("terminal error: %v", got.err)
			}
			if _, _, err := st.sendContinuationCodex(context.Background(), c.token(), lease, client, binding, settledContinuationSource(c.Handoff.Generation)); err == nil {
				t.Fatal("stale request replay was allowed")
			}
		})
	}
}

func TestSessionContinuationCodexUnconfirmedDeliveryIsUnknown(t *testing.T) {
	for _, mode := range []string{"lost-response", "no-id", "mismatch"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, client, binding, _ := continuationCodexFixture(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			got, _, err := st.sendContinuationCodex(ctx, c.token(), lease, client, binding, settledContinuationSource(c.Handoff.Generation))
			if err == nil || got.Handoff.Phase != continuationDeliveryUnknown {
				t.Fatalf("lost acknowledgement = %+v, %v", got.Handoff, err)
			}
			if !client.isClosed() {
				t.Fatal("uncertain connection remains reusable")
			}
			if _, _, err := st.sendContinuationCodex(ctx, c.token(), lease, client, binding, settledContinuationSource(c.Handoff.Generation)); err == nil {
				t.Fatal("unknown delivery replayed")
			}
		})
	}
}

func TestSessionContinuationCodexPreflightDoesNotSend(t *testing.T) {
	for _, mode := range []string{"wrong-thread", "wrong-cwd", "wrong-profile", "source-busy", "cancelled", "closed-lease"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, client, binding, packet := continuationCodexFixture(t, "completed")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			inspect := settledContinuationSource(c.Handoff.Generation)
			switch mode {
			case "wrong-thread":
				binding.NativeSessionID = "other"
			case "wrong-cwd":
				binding.Cwd = filepath.Join(binding.Cwd, "other")
			case "wrong-profile":
				binding.Profile = "other"
			case "source-busy":
				inspect = func(context.Context) (continuationSourceState, error) { return continuationSourceState{}, nil }
			case "cancelled":
				cancel()
			case "closed-lease":
				lease.Close()
			}
			if _, _, err := st.sendContinuationCodex(ctx, c.token(), lease, client, binding, inspect); err == nil {
				t.Fatal("invalid preflight accepted")
			}
			if _, err := os.Stat(packet); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("turn/start was sent: %v", err)
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != continuationTargetReady {
				t.Fatalf("preflight changed delivery: %+v, %v", h, err)
			}
		})
	}
}
