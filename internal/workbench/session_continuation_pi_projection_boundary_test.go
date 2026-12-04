//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSessionContinuationPiProjectionRejectsUnverifiedCompletion(t *testing.T) {
	for _, mode := range []string{"no-terminal", "tool-in-progress", "unresolved-tool", "unknown-stop", "unknown-role", "unknown-context",
		"second-user", "wrong-receipt", "changed-request", "missing-native", "partial-native", "stale-token", "cancelled",
		"released-input", "invalid-prompt", "unverified-prompt", "wrong-generation", "scope-changed", "wrong-binding", "closed-writer"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, _ := continuationPiProjectionFixture(t, "")
			ctx := context.Background()
			token := c.token()
			if mode != "no-terminal" && mode != "tool-in-progress" && mode != "unresolved-tool" && mode != "unknown-stop" {
				appendContinuationPiProjectionEntries(t, run.binding.NativePath,
					continuationPiProjectionMessage("native-final", "native-user-entry", "assistant", "stop", map[string]any{"type": "text", "text": "final"}))
			}
			switch mode {
			case "tool-in-progress", "unresolved-tool":
				appendContinuationPiProjectionEntries(t, run.binding.NativePath,
					continuationPiProjectionMessage("tool-call", "native-user-entry", "assistant", "toolUse", map[string]any{"type": "toolCall", "id": "unfinished", "name": "read", "arguments": map[string]any{}}))
				if mode == "unresolved-tool" {
					appendContinuationPiProjectionEntries(t, run.binding.NativePath,
						continuationPiProjectionMessage("native-final", "tool-call", "assistant", "stop", map[string]any{"type": "text", "text": "not complete"}))
				}
			case "unknown-stop":
				appendContinuationPiProjectionEntries(t, run.binding.NativePath,
					continuationPiProjectionMessage("native-final", "native-user-entry", "assistant", "future", map[string]any{"type": "text", "text": "unknown"}))
			case "unknown-role":
				appendContinuationPiProjectionEntries(t, run.binding.NativePath,
					continuationPiProjectionMessage("unknown", "native-final", "future-role", "", map[string]any{"type": "text", "text": "unknown"}))
			case "unknown-context":
				appendContinuationPiProjectionEntries(t, run.binding.NativePath, map[string]any{"type": "future-context", "id": "unknown", "parentId": "native-final"})
			case "second-user":
				appendContinuationPiProjectionEntries(t, run.binding.NativePath,
					continuationPiProjectionMessage("second-user", "native-final", "user", "", map[string]any{"type": "text", "text": "another request"}))
			case "wrong-receipt":
				raw, err := os.ReadFile(run.binding.NativePath)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(run.binding.NativePath, bytes.ReplaceAll(raw, []byte("native-user-entry"), []byte("another-native-entry")), 0600); err != nil {
					t.Fatal(err)
				}
			case "changed-request":
				raw, err := os.ReadFile(run.binding.NativePath)
				if err != nil {
					t.Fatal(err)
				}
				oldText, _ := json.Marshal(c.Handoff.History + c.Handoff.Request.Text)
				changed := bytes.Replace(raw, oldText, []byte(`"different request"`), 1)
				if bytes.Equal(raw, changed) {
					t.Fatal("request mutation fixture did not match")
				}
				if err := os.WriteFile(run.binding.NativePath, changed, 0600); err != nil {
					t.Fatal(err)
				}
			case "missing-native":
				if err := os.Remove(run.binding.NativePath); err != nil {
					t.Fatal(err)
				}
			case "partial-native":
				file, err := os.OpenFile(run.binding.NativePath, os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					t.Fatal(err)
				}
				_, err = file.WriteString("{\"type\":")
				_ = file.Close()
				if err != nil {
					t.Fatal(err)
				}
			case "stale-token":
				token.HandoffRevision++
			case "cancelled":
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = cancelled
			case "released-input":
				run.input.release()
			case "invalid-prompt":
				run.client.dispatch([]byte(`{"type":"response","id":"foreign","command":"prompt","success":true}`))
			case "unverified-prompt":
				run.client.mu.Lock()
				run.client.continuationPrompt.verified = false
				run.client.mu.Unlock()
			case "wrong-generation":
				token.Generation++
			case "scope-changed":
				run.plan.command.Env = append(run.plan.command.Env, "PI_CODING_AGENT_DIR="+t.TempDir())
			case "wrong-binding":
				run.binding.NativeSessionID = "foreign"
			case "closed-writer":
				if err := run.lease.Close(); err != nil {
					t.Fatal(err)
				}
			}
			beforeM, err := st.readSessionContinuation(c.Manifest.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			beforeH, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := run.complete(ctx, token); err == nil {
				t.Fatal("unverified terminal projection was committed")
			}
			afterM, err := st.readSessionContinuation(c.Manifest.SessionID)
			if err != nil || !reflect.DeepEqual(beforeM, afterM) {
				t.Fatal("rejected completion changed manifest")
			}
			afterH, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || !reflect.DeepEqual(beforeH, afterH) || afterH.Phase != continuationAccepted {
				t.Fatal("rejected completion changed accepted receipt")
			}
			path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("unverified completion created a journal")
			}
			if mode != "closed-writer" {
				other, err := (&store{dir: st.dir}).acquireContinuationWriter(context.Background(), c.Manifest.SessionID, []continuationNativeBinding{run.binding})
				if err == nil {
					_ = other.Close()
					t.Fatal("failed completion released native ownership")
				}
			}
		})
	}
}
