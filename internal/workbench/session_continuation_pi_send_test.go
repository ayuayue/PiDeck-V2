//go:build !js && !android && !ios

package workbench

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"example.com/pideck/internal/remotewire"
)

func TestSessionContinuationPiSendProtocolFixture(t *testing.T) {
	mode := os.Getenv("PIDECK_PI_SEND_FIXTURE")
	if mode == "" {
		return
	}
	path, id := os.Getenv("PIDECK_PI_START_NATIVE_PATH"), os.Getenv("PIDECK_PI_START_NATIVE_ID")
	log, err := os.OpenFile(os.Getenv("PIDECK_PI_START_COMMANDS"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	out := json.NewEncoder(os.Stdout)
	scan := bufio.NewScanner(os.Stdin)
	scan.Buffer(make([]byte, 4096), 1<<20)
	states := 0
	for scan.Scan() {
		var cmd struct {
			Type    string           `json:"type"`
			ID      string           `json:"id"`
			Message string           `json:"message"`
			Images  []map[string]any `json:"images"`
		}
		if json.Unmarshal(scan.Bytes(), &cmd) != nil {
			t.Fatal("invalid request")
		}
		if _, err := log.WriteString(cmd.Type + "\n"); err != nil {
			t.Fatal(err)
		}
		reply := map[string]any{"type": "response", "id": cmd.ID, "command": cmd.Type, "success": true}
		switch cmd.Type {
		case "get_state":
			states++
			state := map[string]any{"sessionId": id, "sessionFile": path, "messageCount": 0,
				"isStreaming": false, "isCompacting": false, "pendingMessageCount": 0}
			continuationPiFixtureModel(state, states)
			if states > 2 && mode == "busy-before-send" {
				state["isStreaming"] = true
			}
			reply["data"] = state
		case "prompt":
			st, err := newStore(os.Getenv("PIDECK_PI_SEND_STORE"))
			if err != nil {
				t.Fatal(err)
			}
			h, err := st.readSessionHandoff(os.Getenv("PIDECK_PI_SEND_SESSION"), os.Getenv("PIDECK_PI_SEND_HANDOFF"))
			if err != nil || h.Phase != continuationSending {
				t.Fatalf("prompt preceded durable sending: %+v, %v", h, err)
			}
			if mode == "ack-save-failed" {
				held, err := st.lockContinuationMetadata(context.Background(), h.SessionID)
				if err != nil {
					t.Fatal(err)
				}
				defer held.Close()
			}
			if err := os.WriteFile(os.Getenv("PIDECK_PI_SEND_PACKET"), scan.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			if mode == "disconnect" {
				os.Exit(0)
			}
			if mode == "hang" {
				continue
			}
			reply["data"] = map[string]any{"disposition": "started"}
			switch mode {
			case "queued", "handled":
				reply["data"] = map[string]any{"disposition": mode}
			case "missing-disposition":
				reply["data"] = map[string]any{}
			case "wrong-command":
				reply["command"] = "get_state"
			case "rejected":
				reply["success"] = false
			case "wrong-response":
				reply["id"] = "foreign-request"
			case "malformed":
				os.Stdout.WriteString("{broken\n")
			}
			if mode != "end-first" {
				out.Encode(reply)
			}
			if mode == "duplicate-response" {
				out.Encode(reply)
			}
			if mode == "ack-only" {
				continue
			}
			cwd, _ := os.Getwd()
			content := []map[string]any{{"type": "text", "text": cmd.Message}}
			content = append(content, cmd.Images...)
			if mode == "rewritten" {
				content[0]["text"] = "extension rewrote the prompt"
			}
			if mode == "missing-image" {
				content = content[:1]
			}
			if mode == "wrong-image" {
				content[1]["data"] = "b3RoZXI="
			}
			if mode == "wrong-mime" {
				content[1]["mimeType"] = "image/jpeg"
			}
			if mode == "wrong-header" {
				id = "wrong-native"
			}
			if mode != "no-native" {
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				file, err := os.Create(path)
				if err != nil {
					t.Fatal(err)
				}
				native := json.NewEncoder(file)
				native.Encode(map[string]any{"type": "session", "version": 3, "id": id, "cwd": cwd, "timestamp": "2026-12-05T00:00:00Z"})
				user := map[string]any{"type": "message", "id": "native-user-entry", "parentId": nil,
					"timestamp": "2026-12-05T00:00:01Z", "message": map[string]any{"role": "user", "content": content}}
				if mode != "no-user" {
					native.Encode(user)
				}
				if mode == "two-users" {
					user["id"], user["parentId"] = "duplicate-user", "native-user-entry"
					native.Encode(user)
				}
				if mode == "partial-native" {
					file.WriteString("{partial")
				}
				file.Close()
			}
			// The native file intentionally has no assistant terminal. Receipt
			// must not be confused with completion of its display projection.
			out.Encode(map[string]any{"type": "agent_end"})
			if mode == "end-first" {
				out.Encode(reply)
			}
			continue
		default:
			t.Fatalf("unexpected input: %s", cmd.Type)
		}
		out.Encode(reply)
	}
	os.Exit(0)
}

func continuationPiSendFixture(t *testing.T, mode string, change ...func(*continuationPiPlan)) (*store, continuationSwitch, *continuationPiRuntime, string, string) {
	t.Helper()
	st, c, lease, plan, source, _, commands := continuationPiStartFixture(t, "empty", func(h *continuationHandoff) {
		h.Request.Images = []remotewire.Image{{Data: []byte{0, 1, 2}, MimeType: "image/png", Name: "first.png"}, {Data: []byte{3, 4}, Name: "default.png"}}
		if mode == "no-images" {
			h.Request.Images = nil
		}
	})
	packet := filepath.Join(filepath.Dir(commands), "packet.json")
	plan.command.Args[1] = "-test.run=^TestSessionContinuationPiSendProtocolFixture$"
	plan.command.Env = append(plan.command.Env, "PIDECK_PI_SEND_FIXTURE="+mode, "PIDECK_PI_SEND_STORE="+st.dir,
		"PIDECK_PI_SEND_SESSION="+c.Manifest.SessionID, "PIDECK_PI_SEND_HANDOFF="+c.Handoff.ID, "PIDECK_PI_SEND_PACKET="+packet)
	for _, apply := range change {
		apply(plan)
	}
	plan, err := scopedContinuationPiPlan(plan.command, plan.sessions, plan.nativeID)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	run, ready, err := st.startContinuationPi(ctx, c.token(), lease, plan, source, settledContinuationSource(c.Handoff.Generation))
	cleanupContinuationPiRuntime(t, run)
	if err != nil {
		t.Fatal(err)
	}
	return st, ready, run, packet, commands
}

func TestSessionContinuationPiSendAcknowledgesNativeEntryAndNeverReplays(t *testing.T) {
	for _, mode := range []string{"started", "end-first", "no-images"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, packet, commands := continuationPiSendFixture(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			got, err := run.send(ctx, c.token(), settledContinuationSource(c.Handoff.Generation))
			if err != nil || got.Handoff.Phase != continuationAccepted || got.Handoff.NativeTurnID != "native-user-entry" {
				t.Fatalf("native receipt = %+v, %v", got, err)
			}
			var sent struct {
				Message string           `json:"message"`
				Images  []map[string]any `json:"images"`
			}
			raw, err := os.ReadFile(packet)
			if err != nil || json.Unmarshal(raw, &sent) != nil || sent.Message != c.Handoff.History+c.Handoff.Request.Text || len(sent.Images) != len(c.Handoff.Request.Images) {
				t.Fatalf("frozen packet = %s, %v", raw, err)
			}
			if len(sent.Images) != 0 && sent.Images[1]["mimeType"] != "image/png" || len(sent.Images) == 0 && strings.Contains(string(raw), `"images"`) {
				t.Fatalf("image encoding = %s", raw)
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != continuationAccepted || h.NativeTurnID != "native-user-entry" {
				t.Fatalf("persisted receipt = %+v, %v", h, err)
			}
			m, err := st.readSessionContinuation(c.Manifest.SessionID)
			if err != nil || m.PendingHandoffID != h.ID || m.Segments[1].FirstTurn != "" {
				t.Fatalf("receipt prematurely completed projection: %+v, %v", m, err)
			}
			if _, err := run.send(ctx, c.token(), settledContinuationSource(c.Handoff.Generation)); err == nil {
				t.Fatal("replayed stale token")
			}
			if _, err := run.send(ctx, got.token(), settledContinuationSource(c.Handoff.Generation)); err == nil {
				t.Fatal("accepted handoff became sendable")
			}
			run.input.release()
			if err := run.client.write(map[string]any{"type": "prompt"}); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatalf("late release opened the prompt fence: %v", err)
			}
			log, err := os.ReadFile(commands)
			if err != nil || strings.Count(string(log), "prompt\n") != 1 {
				t.Fatalf("prompt count = %q, %v", log, err)
			}
		})
	}
}
