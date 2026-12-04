//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionContinuationPiAdoptRejectsIncompleteOrUnsupportedHistory(t *testing.T) {
	for _, scenario := range []string{"partial tail", "bad json", "bad utf8", "bad header id", "bad cwd", "future version",
		"invalid timestamp", "duplicate id", "missing parent", "forward parent", "invalid parent", "extra header", "unknown entry",
		"compaction", "context edit", "branch summary", "custom message", "unknown role", "unknown content", "bad content",
		"bad image", "unfinished request", "unfinished tool", "orphan result", "assistant without prompt"} {
		t.Run(scenario, func(t *testing.T) {
			user := continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "任务"))
			reply := continuationPiTestEntry("a1", "u1", continuationPiTestMessage("assistant", "回复"))
			entries := []map[string]any{user, reply}
			switch scenario {
			case "duplicate id":
				reply["id"] = "u1"
			case "missing parent":
				delete(reply, "parentId")
			case "forward parent":
				reply["parentId"] = "not-yet-present"
			case "invalid parent":
				reply["parentId"] = 9
			case "extra header":
				reply["type"] = "session"
			case "unknown entry", "compaction", "context edit", "branch summary", "custom message":
				reply["type"] = map[string]string{"unknown entry": "future_context", "compaction": "compaction", "context edit": "context_edit",
					"branch summary": "branch_summary", "custom message": "custom_message"}[scenario]
			case "unknown role":
				reply["message"] = continuationPiTestMessage("future_role", "content")
			case "unknown content":
				reply["message"] = map[string]any{"role": "assistant", "content": []map[string]any{{"type": "future_content"}}}
			case "bad content":
				reply["message"] = map[string]any{"role": "assistant", "content": nil}
			case "bad image":
				user["message"] = map[string]any{"role": "user", "content": []map[string]any{{"type": "image", "data": "not-base64", "mimeType": "image/png"}}}
			case "unfinished request":
				entries = entries[:1]
			case "unfinished tool":
				reply["message"] = map[string]any{"role": "assistant", "content": []map[string]any{{"type": "toolCall", "id": "call", "name": "bash", "arguments": map[string]any{}}}}
			case "orphan result":
				message := continuationPiTestMessage("toolResult", "unknown work")
				message["toolCallId"] = "missing"
				reply["message"] = message
			case "assistant without prompt":
				reply["parentId"] = nil
				entries = entries[1:]
			case "invalid timestamp":
				reply["timestamp"] = "invalid"
			}
			st, binding, raw := continuationPiImportFixture(t, entries...)
			switch scenario {
			case "partial tail":
				raw = raw[:len(raw)-1]
			case "bad json":
				raw = append(raw, []byte("not-json\n")...)
			case "bad utf8":
				raw = append(raw, 0xff, '\n')
			case "bad header id":
				binding.NativeSessionID = "another-session"
			case "bad cwd":
				binding.Cwd = t.TempDir()
			case "future version":
				raw = bytes.Replace(raw, []byte(`"version":3`), []byte(`"version":99`), 1)
			}
			if err := os.WriteFile(binding.NativePath, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			lease := continuationPiImportLease(t, st, "logical", binding)
			if _, _, err := st.adoptContinuationPi(context.Background(), "logical", "s1", binding, lease); err == nil {
				t.Fatal("unsafe native history was converted")
			}
			manifests, failed := st.readSessionContinuationEntries()
			if len(manifests) != 0 || len(failed) != 0 {
				t.Fatal("failed conversion reserved an incomplete logical session")
			}
			after, err := os.ReadFile(binding.NativePath)
			if err != nil || !bytes.Equal(after, raw) {
				t.Fatal("rejected conversion modified native data")
			}
			assertContinuationPiStagingEmpty(t, st)
		})
	}
}

func TestSessionContinuationPiAdoptScopeAndCatalogProtection(t *testing.T) {
	for _, scenario := range []string{"closed lease", "wrong lease", "remote", "wrong driver", "relative path", "cancelled", "existing corrupt directory", "native already owned"} {
		t.Run(scenario, func(t *testing.T) {
			st, binding, _ := continuationPiImportFixture(t)
			lease := continuationPiImportLease(t, st, "logical", binding)
			ctx := context.Background()
			switch scenario {
			case "closed lease":
				lease.Close()
			case "wrong lease":
				st = &store{dir: t.TempDir()}
			case "remote":
				binding.Target = "remote-host"
			case "wrong driver":
				binding.Driver = "codex-native"
			case "relative path":
				binding.NativePath = "native.jsonl"
			case "cancelled":
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = cancelled
			case "existing corrupt directory":
				path := filepath.Join(st.dir, "session-continuations", "logical")
				if err := os.MkdirAll(path, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(path, "manifest.json"), []byte("broken"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "native already owned":
				other := continuationFixture("other")
				other.Workspace = binding.Cwd
				other.Segments[0].Binding = binding
				if _, err := st.saveSessionContinuation(other); err != nil {
					t.Fatal(err)
				}
			}
			if _, _, err := st.adoptContinuationPi(ctx, "logical", "s1", binding, lease); err == nil {
				t.Fatal("unsafe conversion was accepted")
			}
			assertContinuationPiStagingEmpty(t, st)
		})
	}
}

// A deterministic cancellation at the final source recheck exercises rollback
// after staging, without sleeping or exposing a production fault-injection hook.
type continuationPiCancelOnStage struct {
	context.Context
	dir string
}

func (ctx continuationPiCancelOnStage) Err() error {
	entries, _ := os.ReadDir(filepath.Join(ctx.dir, "session-continuation-staging"))
	for _, entry := range entries {
		if _, err := os.Stat(filepath.Join(ctx.dir, "session-continuation-staging", entry.Name(), "logical", "manifest.json")); err == nil {
			return context.Canceled
		}
	}
	return nil
}

func TestSessionContinuationPiAdoptStagingFailureIsNotPublished(t *testing.T) {
	st, binding, _ := continuationPiImportFixture(t)
	lease := continuationPiImportLease(t, st, "logical", binding)
	ctx := continuationPiCancelOnStage{Context: context.Background(), dir: st.dir}
	if _, _, err := st.adoptContinuationPi(ctx, "logical", "s1", binding, lease); !errors.Is(err, context.Canceled) {
		t.Fatalf("staging cancellation: %v", err)
	}
	manifests, failed := st.readSessionContinuationEntries()
	if len(manifests) != 0 || len(failed) != 0 {
		t.Fatal("staging failure leaked into startup catalog")
	}
	assertContinuationPiStagingEmpty(t, st)
	if _, _, err := st.adoptContinuationPi(context.Background(), "logical", "s1", binding, lease); err != nil {
		t.Fatalf("clean retry after unpublished failure: %v", err)
	}
}

func TestSessionContinuationPiHistoryEmptyAndMetadataOnly(t *testing.T) {
	metadata := map[string]any{"type": "session_info", "id": "info", "parentId": nil, "timestamp": continuationPiTestTime, "name": "native title"}
	st, binding, _ := continuationPiImportFixture(t, metadata)
	lease := continuationPiImportLease(t, st, "logical", binding)
	m, _, err := st.adoptContinuationPi(context.Background(), "logical", "s1", binding, lease)
	if err != nil {
		t.Fatal(err)
	}
	history, err := st.readContinuationHistory(context.Background(), m)
	if err != nil || len(history) != 0 || m.Segments[0].FirstTurn != "" {
		t.Fatalf("metadata-only conversion: %v", err)
	}
}

func TestSessionContinuationPiHistoryDoesNotReadAnAbandonedUnsupportedContext(t *testing.T) {
	old := continuationPiTestEntry("old", "u1", nil)
	old["type"] = "compaction"
	_, binding, _ := continuationPiImportFixture(t,
		continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "任务")), old,
		continuationPiTestEntry("new", "u1", continuationPiTestMessage("assistant", "新分支")))
	history, _, err := readContinuationPiHistory(context.Background(), binding)
	if err != nil || len(history) != 1 || !strings.Contains(history[0].Final, "新分支") {
		t.Fatalf("abandoned context polluted the active branch: %v", err)
	}
	// The strict reader must also reject a JSON-null message on the active path.
	raw, _ := json.Marshal(continuationPiTestEntry("null", "new", nil))
	file, err := os.OpenFile(binding.NativePath, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := file.Write(append(raw, '\n'))
	if err := errors.Join(writeErr, file.Close()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readContinuationPiHistory(context.Background(), binding); err == nil {
		t.Fatal("null native message was silently omitted")
	}
}
