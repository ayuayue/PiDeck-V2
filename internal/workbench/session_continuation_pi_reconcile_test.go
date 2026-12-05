//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/ui/chat"

	"example.com/pideck/internal/remotewire"
)

// No sender is started here. The durable sending marker and native file model
// a previous owner that has exited; recovery gets a fresh store and both locks.
func continuationPiRecoveryFixture(t *testing.T) (*store, continuationSwitch, *continuationWriterLease, *continuationPiPlan) {
	t.Helper()
	st, c, old, plan, _, _, _ := continuationPiStartFixture(t, "empty", func(h *continuationHandoff) {
		h.Request.Images = []remotewire.Image{{Data: []byte{0, 1, 2}, MimeType: "image/png", Name: "original.png"}, {Data: []byte{3, 4}, Name: "default.png"}}
	})
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	binding := continuationNativeBinding{Driver: "pi", Profile: plan.selection.Profile, Cwd: plan.selection.Cwd,
		NativeSessionID: "recovered-native-id", NativePath: filepath.Join(plan.sessions, "recovered.jsonl")}
	c = mustBindContinuationSwitch(t, st, c, continuationSegment{ID: c.Handoff.TargetSegmentID, HandoffID: c.Handoff.ID, Binding: binding})
	c = mustAdvanceContinuationSwitch(t, st, c, continuationSending, "")
	var native bytes.Buffer
	enc := json.NewEncoder(&native)
	if err := enc.Encode(map[string]any{"type": "session", "version": 3, "id": binding.NativeSessionID, "cwd": binding.Cwd, "timestamp": "2026-12-05T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	content := append([]map[string]any{{"type": "text", "text": c.Handoff.History + c.Handoff.Request.Text}}, encodeImages(c.Handoff.Request.Images)...)
	user := continuationPiProjectionMessage("native-user-entry", "", "user", "", content...)
	user["parentId"], user["timestamp"] = nil, "2026-12-05T00:00:01Z"
	if err := enc.Encode(user); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(plan.sessions, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binding.NativePath, native.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	st = &store{dir: st.dir}
	lease := mustContinuationWriter(t, st, c)
	t.Cleanup(func() { _ = lease.Close() })
	return st, c, lease, plan
}

// Static fixtures have never started a sender. This is not an OS exit probe.
func stoppedContinuationPiFixture(ctx context.Context) error { return ctx.Err() }

func TestSessionContinuationPiRecoveryRestoresTerminalHistoryWithoutNativeWrites(t *testing.T) {
	cases := []struct {
		phase continuationHandoffPhase
		stop  string
		want  chat.Status
	}{
		{continuationSending, "stop", chat.Completed},
		{continuationDeliveryUnknown, "length", chat.Completed},
		{continuationAccepted, "error", chat.Failed},
		{continuationAccepted, "aborted", chat.Cancelled},
	}
	for _, tc := range cases {
		t.Run(string(tc.phase)+"-"+tc.stop, func(t *testing.T) {
			st, c, lease, plan := continuationPiRecoveryFixture(t)
			if tc.phase != continuationSending {
				id := ""
				if tc.phase == continuationAccepted {
					id = "native-user-entry"
				}
				c = mustAdvanceContinuationSwitch(t, st, c, tc.phase, id)
			}
			binding := c.Manifest.Segments[1].Binding
			large := strings.Repeat("完整原生回复\n", 30000)
			final := continuationPiProjectionMessage("native-final", "native-user-entry", "assistant", tc.stop,
				map[string]any{"type": "thinking", "thinking": "saved reasoning"}, map[string]any{"type": "text", "text": large})
			final["message"].(map[string]any)["errorMessage"] = "native failure"
			appendContinuationPiProjectionEntries(t, binding.NativePath, final,
				map[string]any{"type": "custom_message", "id": "note", "parentId": "native-final", "customType": "notice", "display": true, "content": "native notice"})
			before, _ := os.ReadFile(binding.NativePath)
			got, err := st.reconcileContinuationPi(context.Background(), c.token(), lease, plan, stoppedContinuationPiFixture)
			if err != nil || got.Handoff.Phase != continuationCompleted || got.Manifest.PendingHandoffID != "" || got.Handoff.NativeTurnID != "native-user-entry" {
				t.Fatalf("recovery = %+v, %v", got, err)
			}
			reopened := &store{dir: st.dir}
			history, err := reopened.readContinuationHistory(context.Background(), got.Manifest)
			if err != nil || len(history) != 2 {
				t.Fatalf("restored history = %+v, %v", history, err)
			}
			first := history[0]
			if first.Status != tc.want || first.Prompt != c.Handoff.Request.Text || first.Final != large ||
				!reflect.DeepEqual(first.Images, c.Handoff.Request.Images) || first.continuationSource.NativeTurnID != "native-user-entry" ||
				first.Steps[0].Thinking != "saved reasoning" || history[1].Steps[0].Text != "native notice" {
				t.Fatal("recovery lost original request, attachments, complete reply or native source")
			}
			if tc.stop == "error" && first.Err != "native failure" {
				t.Fatal("native failure reason lost")
			}
			after, err := os.ReadFile(binding.NativePath)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("recovery modified native history")
			}
			for _, key := range []string{"PIDECK_PI_START_LAUNCH", "PIDECK_PI_START_COMMANDS"} {
				if _, err := os.Stat(continuationChildEnv(plan.command.Env, key)); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("offline recovery started pi")
				}
			}
			if _, err := st.reconcileContinuationPi(context.Background(), c.token(), lease, plan, stoppedContinuationPiFixture); err == nil {
				t.Fatal("reused stale recovery token")
			}
			if _, err := st.acquireContinuationWriter(context.Background(), "another-owner", []continuationNativeBinding{binding}); err == nil {
				t.Fatal("recovery released native ownership")
			}
		})
	}
}

func TestSessionContinuationPiRecoveryAfterObservedSenderExit(t *testing.T) {
	st, c, run, commands := continuationPiProjectionFixture(t, "stop")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if _, err := st.acquireContinuationWriter(ctx, c.Manifest.SessionID, []continuationNativeBinding{run.binding}); err == nil {
		t.Fatal("live sender allowed ownership takeover")
	}
	if _, err := st.reconcileContinuationPi(ctx, c.token(), run.lease, run.plan, run.senderStopped); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("live sender allowed offline recovery: %v", err)
	}
	h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
	if err != nil || h.Revision != c.Handoff.Revision {
		t.Fatal("live sender check changed persistent state", err)
	}
	if err := run.retire(ctx); err != nil {
		t.Fatal(err)
	}
	if err := run.lease.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(commands)
	if err != nil {
		t.Fatal(err)
	}
	st = &store{dir: st.dir}
	lease := mustContinuationWriter(t, st, c)
	defer lease.Close()
	got, err := st.reconcileContinuationPi(ctx, c.token(), lease, run.plan, run.senderStopped)
	if err != nil || got.Handoff.Phase != continuationCompleted {
		t.Fatalf("offline recovery after sender exit = %+v, %v", got, err)
	}
	after, err := os.ReadFile(commands)
	if err != nil || !bytes.Equal(before, after) || strings.Count(string(after), "prompt\n") != 1 {
		t.Fatal("offline recovery wrote commands or replayed prompt")
	}
}
