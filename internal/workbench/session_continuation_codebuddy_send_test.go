//go:build !js && !android && !ios

package workbench

import (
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

func continuationCodeBuddySendFixture(t *testing.T, mode string) (*store, continuationSwitch, *continuationCodeBuddyRuntime, string, string) {
	t.Helper()
	st, c, lease, plan, source, commands := continuationCodeBuddyStartFixture(t, "prompt", func(h *continuationHandoff) {
		if mode != "no-images" {
			h.Request.Images = []remotewire.Image{{Data: []byte{0, 1, 2}, MimeType: "image/png", Name: "first.png"}, {Data: []byte{3, 4}, Name: "default.png"}}
		}
	})
	claim, _ := json.Marshal(map[string]string{"Store": st.dir, "Session": c.Manifest.SessionID, "Handoff": c.Handoff.ID})
	if err := os.WriteFile(filepath.Join(filepath.Dir(commands), "claim.json"), claim, 0600); err != nil {
		t.Fatal(err)
	}
	plan.command.Env = append(plan.command.Env, "PIDECK_CODEBUDDY_SEND_FIXTURE="+mode)
	plan.environment = append(plan.environment, "PIDECK_CODEBUDDY_SEND_FIXTURE="+mode)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	run, ready, err := st.startContinuationCodeBuddy(ctx, c.token(), lease, plan, source, settledContinuationSource(c.Handoff.Generation))
	cleanupContinuationCodeBuddyRuntime(t, run)
	if err != nil {
		t.Fatal(err)
	}
	return st, ready, run, filepath.Join(filepath.Dir(commands), "prompt.json"), commands
}

func TestSessionContinuationCodeBuddySendAcceptsOnlyNativeReceipt(t *testing.T) {
	for _, mode := range []string{"receipt", "no-images", "wrapped", "image-paths", "wrapped-paths"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, packet, commands := continuationCodeBuddySendFixture(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			got, err := run.send(ctx, c.token(), settledContinuationSource(c.Handoff.Generation))
			if err != nil || got.Handoff.Phase != continuationAccepted || got.Handoff.NativeTurnID != "native-user-entry" {
				t.Fatalf("native acknowledgement = %+v, %v", got.Handoff, err)
			}
			fresh, err := newStore(st.dir)
			if err != nil {
				t.Fatal(err)
			}
			h, err := fresh.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != continuationAccepted || h.NativeTurnID != "native-user-entry" {
				t.Fatalf("receipt not durable: %+v, %v", h, err)
			}
			m, err := fresh.readSessionContinuation(c.Manifest.SessionID)
			if err != nil || m.PendingHandoffID != h.ID || m.Segments[1].FirstTurn != "" {
				t.Fatalf("receipt invented terminal projection: %+v, %v", m, err)
			}
			var frame struct {
				Params struct {
					SessionID string           `json:"sessionId"`
					Prompt    []map[string]any `json:"prompt"`
				} `json:"params"`
			}
			raw, err := os.ReadFile(packet)
			if err != nil || json.Unmarshal(raw, &frame) != nil || frame.Params.SessionID != run.binding.NativeSessionID ||
				len(frame.Params.Prompt) != 1+len(h.Request.Images) || frame.Params.Prompt[0]["text"] != h.History+h.Request.Text {
				t.Fatalf("wrong frozen input: %s, %v", raw, err)
			}
			if _, err := run.send(ctx, c.token(), settledContinuationSource(c.Handoff.Generation)); err == nil {
				t.Fatal("stale sending token was replayed")
			}
			if _, err := run.send(ctx, got.token(), settledContinuationSource(c.Handoff.Generation)); err == nil {
				t.Fatal("accepted request was replayed")
			}
			if err := run.client.notify("session/cancel", nil); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatalf("receipt released input ownership: %v", err)
			}
			log, err := os.ReadFile(commands)
			if err != nil || strings.Count(string(log), "session/prompt\n") != 1 {
				t.Fatalf("unexpected replay: %q, %v", log, err)
			}
		})
	}
}
