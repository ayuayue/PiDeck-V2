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

// No old sender is launched. The files model durable evidence left by an
// exited owner; a fresh store acquires both writers, not just the target.
func continuationCodeBuddyRecoveryFixture(t *testing.T, mode string, change ...func(*continuationNativeBinding)) (*store, continuationSwitch, *continuationWriterLease, *continuationCodeBuddyPlan, string) {
	t.Helper()
	st, c, old, plan, _, commands := continuationCodeBuddyStartFixture(t, "empty", func(h *continuationHandoff) {
		h.Request.Images = []remotewire.Image{{Data: []byte{0, 1, 2}, MimeType: "image/png", Name: "first.png"}, {Data: []byte{3, 4}, Name: "default.png"}}
	})
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	dir, err := plan.projectDirectory()
	if err != nil {
		t.Fatal(err)
	}
	binding := continuationNativeBinding{Driver: "acp", Preset: "codebuddy", Profile: plan.selection.Profile, Cwd: plan.selection.Cwd,
		NativeSessionID: "recovered-codebuddy", NativePath: filepath.Join(dir, "recovered-codebuddy.jsonl")}
	for _, fn := range change {
		fn(&binding)
	}
	c = mustBindContinuationSwitch(t, st, c, continuationSegment{ID: c.Handoff.TargetSegmentID, HandoffID: c.Handoff.ID, Binding: binding})
	if mode != "target-ready" {
		c = mustAdvanceContinuationSwitch(t, st, c, continuationSending, "")
	}
	content := []map[string]any{{"type": "input_text", "text": c.Handoff.History + c.Handoff.Request.Text}}
	for _, image := range c.Handoff.Request.Images {
		id, mime := continuationContentHash(image.Data), image.MimeType
		if mime == "" {
			mime = "image/png"
		}
		path := filepath.Join(plan.home, "blobs", id[:2], id+".png")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, image.Data, 0600); err != nil {
			t.Fatal(err)
		}
		content = append(content, map[string]any{"type": "image_blob_ref", "blob_id": id, "mime": mime, "size": len(image.Data), "blob_path": path})
	}
	rows := []map[string]any{{"type": "message", "role": "user", "id": "native-user-entry", "sessionId": binding.NativeSessionID,
		"cwd": binding.Cwd, "timestamp": int64(1796428800000), "content": content,
		"providerData": map[string]any{"conversationRequestId": "conversation-request", "rootRequestId": "root-request"}}}
	if mode != "user-only" {
		rows = append(rows, continuationCodeBuddyProjectionFixtureRows(binding.NativeSessionID, binding.Cwd, mode)...)
	}
	var raw bytes.Buffer
	for _, row := range rows {
		if err := json.NewEncoder(&raw).Encode(row); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(binding.NativePath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binding.NativePath, raw.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	st = &store{dir: st.dir}
	lease := mustContinuationWriter(t, st, c)
	t.Cleanup(func() { _ = lease.Close() })
	return st, c, lease, plan, commands
}

// The static fixture above never created a sender; this is not an OS probe.
func stoppedContinuationCodeBuddyFixture(ctx context.Context) error { return ctx.Err() }

func TestSessionContinuationCodeBuddyRecoveryRestoresWithoutNativeWrites(t *testing.T) {
	for _, mode := range []string{"sending", "unknown", "accepted", "projection-large", "projection-error", "projection-cancelled", "projection-stop-max_tokens", "projection-stop-max_turn_requests", "projection-stop-refusal"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, plan, commands := continuationCodeBuddyRecoveryFixture(t, mode)
			if mode == "unknown" {
				c = mustAdvanceContinuationSwitch(t, st, c, continuationDeliveryUnknown, "")
			} else if mode == "accepted" {
				c = mustAdvanceContinuationSwitch(t, st, c, continuationAccepted, "native-user-entry")
			}
			binding := c.Manifest.Segments[1].Binding
			before, _ := os.ReadFile(binding.NativePath)
			got, err := st.reconcileContinuationCodeBuddy(context.Background(), c.token(), lease, plan, stoppedContinuationCodeBuddyFixture)
			if err != nil || got.Handoff.Phase != continuationCompleted || got.Manifest.PendingHandoffID != "" || got.Handoff.NativeTurnID != "native-user-entry" {
				t.Fatalf("offline recovery = %+v, %v", got, err)
			}
			history, err := (&store{dir: st.dir}).readContinuationHistory(context.Background(), got.Manifest)
			if err != nil || len(history) != 1 {
				t.Fatalf("ordinary reload = %+v, %v", history, err)
			}
			row, want := history[0], chat.Completed
			if mode == "projection-cancelled" {
				want = chat.Cancelled
			} else if mode == "projection-error" {
				want = chat.Failed
				if !strings.Contains(row.Err, "native_failure") {
					t.Fatal("native error lost")
				}
			}
			output := "whole tool output"
			if mode == "projection-large" {
				output = strings.Repeat("\n完整工具输出 ", 30000)
			}
			if row.Status != want || row.Prompt != c.Handoff.Request.Text || !reflect.DeepEqual(row.Images, c.Handoff.Request.Images) ||
				row.Final != "answer\n完整回复" || len(row.Steps) != 4 || row.Steps[0].Thinking != "complete private reasoning" ||
				row.Steps[2].Tools[0].Output != output || row.continuationSource.NativeTurnID != "native-user-entry" {
				t.Fatal("recovery lost original content, terminal state or native source")
			}
			after, _ := os.ReadFile(binding.NativePath)
			if !bytes.Equal(before, after) || plan.command.Process != nil {
				t.Fatal("offline recovery wrote native history or started the command")
			}
			if _, err := os.Stat(commands); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("offline recovery sent a native command")
			}
			if _, err := st.reconcileContinuationCodeBuddy(context.Background(), c.token(), lease, plan, stoppedContinuationCodeBuddyFixture); err == nil {
				t.Fatal("recovery reused a stale token")
			}
			for _, b := range []continuationNativeBinding{c.Manifest.Segments[0].Binding, binding} {
				if other, err := st.acquireContinuationWriter(context.Background(), "other-owner", []continuationNativeBinding{b}); err == nil {
					other.Close()
					t.Fatal("recovery released a native writer")
				}
			}
		})
	}
}

func TestSessionContinuationCodeBuddyRecoveryAfterObservedSenderExit(t *testing.T) {
	st, c, run, commands := continuationCodeBuddyProjectionFixture(t, "projection-normal")
	proof := func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		select {
		case <-run.client.exited:
			return nil
		default:
			return errContinuationSourceBusy
		}
	}
	if _, err := st.reconcileContinuationCodeBuddy(context.Background(), c.token(), run.lease, run.plan, proof); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("live sender was reconciled: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := run.stop(ctx); err != nil {
		t.Fatal(err)
	}
	if err := run.lease.Close(); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(commands)
	st = &store{dir: st.dir}
	lease := mustContinuationWriter(t, st, c)
	defer lease.Close()
	got, err := st.reconcileContinuationCodeBuddy(ctx, c.token(), lease, run.plan, proof)
	if err != nil || got.Handoff.Phase != continuationCompleted {
		t.Fatalf("observed retirement recovery = %+v, %v", got, err)
	}
	after, _ := os.ReadFile(commands)
	if !bytes.Equal(before, after) || bytes.Count(after, []byte("session/prompt\n")) != 1 {
		t.Fatal("offline recovery replayed input or started a reader")
	}
}
