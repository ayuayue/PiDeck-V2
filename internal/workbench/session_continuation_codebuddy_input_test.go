//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"example.com/pideck/internal/remotewire"
)

func TestSessionContinuationCodeBuddyInputOwnsActualStartupAndClaim(t *testing.T) {
	st, c, lease, plan, source, commands := continuationCodeBuddyStartFixture(t, "prompt", func(h *continuationHandoff) {
		h.Request.Images = []remotewire.Image{{Data: []byte{1, 2}, Name: "keep.png"}}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	run, ready, err := st.startContinuationCodeBuddy(ctx, c.token(), lease, plan, source, settledContinuationSource(c.Handoff.Generation))
	cleanupContinuationCodeBuddyRuntime(t, run)
	if err != nil || run.input == nil || run.input.binding != run.binding || run.input.generation != ready.Handoff.Generation {
		t.Fatalf("startup reservation = %+v, %v", run, err)
	}
	if _, err := run.client.prompt(run.binding.NativeSessionID, "bypass"); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("ordinary startup prompt bypassed reservation: %v", err)
	}
	claim, _ := json.Marshal(map[string]string{"Store": st.dir, "Session": c.Manifest.SessionID, "Handoff": c.Handoff.ID})
	if err := os.WriteFile(filepath.Join(filepath.Dir(commands), "claim.json"), claim, 0600); err != nil {
		t.Fatal(err)
	}
	nativeBefore, err := os.ReadFile(run.binding.NativePath)
	if err != nil {
		t.Fatal(err)
	}
	var claimed continuationSwitch
	reason, err := run.client.promptContinuationACP(ctx, run.input, ready.Handoff, func() error {
		var err error
		claimed, err = st.claimContinuationSend(ctx, ready.token(), lease, settledContinuationSource(c.Handoff.Generation))
		return err
	})
	if err != nil || reason != "end_turn" || claimed.Handoff.Phase != continuationSending {
		t.Fatalf("one-shot transport = %q, %+v, %v", reason, claimed.Handoff, err)
	}
	// The fixture rejects the frame unless sending is already readable from a
	// separate store. A stop reason still cannot substitute for native receipt.
	saved, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
	if err != nil || saved.Phase != continuationSending || saved.NativeTurnID != "" {
		t.Fatalf("transport invented native acceptance: %+v, %v", saved, err)
	}
	if _, err := run.client.promptContinuationACP(ctx, run.input, saved, func() error { t.Error("replayed durable claim"); return nil }); err == nil {
		t.Fatal("one-shot input was replayed")
	}
	if err := run.client.notify("session/cancel", nil); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("ordinary notification crossed retained fence: %v", err)
	}
	raw, err := os.ReadFile(commands)
	if err != nil || string(raw) != "initialize\nsession/new\nsession/prompt\n" {
		t.Fatalf("input was retried or bypassed: %s, %v", raw, err)
	}
	var frame struct {
		Params struct {
			SessionID string           `json:"sessionId"`
			Prompt    []map[string]any `json:"prompt"`
		} `json:"params"`
	}
	raw, err = os.ReadFile(filepath.Join(filepath.Dir(commands), "prompt.json"))
	if err != nil || json.Unmarshal(raw, &frame) != nil || frame.Params.SessionID != run.binding.NativeSessionID || len(frame.Params.Prompt) != 2 ||
		frame.Params.Prompt[0]["text"] != saved.History+saved.Request.Text || frame.Params.Prompt[1]["data"] != "AQI=" {
		t.Fatalf("wrong target or frozen payload: %s, %v", raw, err)
	}
	nativeAfter, _ := os.ReadFile(run.binding.NativePath)
	if string(nativeBefore) != string(nativeAfter) {
		t.Fatal("transport rewrote native history")
	}
	m, err := st.readSessionContinuation(c.Manifest.SessionID)
	if err != nil || m.PendingHandoffID != c.Handoff.ID {
		t.Fatal("transport cleared pending handoff")
	}
	for _, segment := range m.Segments {
		other, err := st.acquireContinuationWriter(ctx, "other-owner", []continuationNativeBinding{segment.Binding})
		if other != nil {
			_ = other.Close()
		}
		if !errors.Is(err, errContinuationLeaseBusy) {
			t.Fatalf("lost writer ownership: %v", err)
		}
	}
}
