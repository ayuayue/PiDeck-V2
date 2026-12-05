//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func rewriteContinuationCodeBuddyProjection(t *testing.T, path string, change func([]map[string]any) []map[string]any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte{'\n'}) {
		var row map[string]any
		if err := json.Unmarshal(line, &row); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
	var out bytes.Buffer
	for _, row := range change(rows) {
		if err := json.NewEncoder(&out).Encode(row); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, out.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestSessionContinuationCodeBuddyProjectionRejectsUnprovenTerminal(t *testing.T) {
	cases := map[string]func([]map[string]any) []map[string]any{
		"no-terminal":     func(r []map[string]any) []map[string]any { return r[:6] },
		"no-user-request": func(r []map[string]any) []map[string]any { delete(r[0], "providerData"); return r },
		"wrong-user":      func(r []map[string]any) []map[string]any { r[0]["id"] = "foreign-user"; return r },
		"changed-request": func(r []map[string]any) []map[string]any { r[0]["content"] = "changed"; return r },
		"foreign-session": func(r []map[string]any) []map[string]any { r[6]["sessionId"] = "foreign"; return r },
		"foreign-request": func(r []map[string]any) []map[string]any { r[6]["requestId"] = "foreign"; return r },
		"foreign-root":    func(r []map[string]any) []map[string]any { r[6]["rootRequestId"] = "foreign"; return r },
		"foreign-content-request": func(r []map[string]any) []map[string]any {
			r[5]["providerData"] = map[string]any{"conversationRequestId": "foreign"}
			return r
		},
		"parent-gap":          func(r []map[string]any) []map[string]any { r[6]["parentId"] = "call"; return r },
		"branch":              func(r []map[string]any) []map[string]any { r[5]["parentId"] = "reasoning"; return r },
		"missing-id":          func(r []map[string]any) []map[string]any { delete(r[2], "id"); return r },
		"duplicate-id":        func(r []map[string]any) []map[string]any { r[5]["id"] = "prelude"; return r },
		"missing-time":        func(r []map[string]any) []map[string]any { delete(r[6], "timestamp"); return r },
		"early-end":           func(r []map[string]any) []map[string]any { r[6]["timestamp"] = 1; return r },
		"stop-disagrees":      func(r []map[string]any) []map[string]any { r[6]["stopReason"] = "cancelled"; return r },
		"unknown-stop":        func(r []map[string]any) []map[string]any { r[6]["stopReason"] = "future-stop"; return r },
		"not-native-terminal": func(r []map[string]any) []map[string]any { delete(r[6], "providerData"); return r },
		"late-work": func(r []map[string]any) []map[string]any {
			r[5]["parentId"] = "terminal"
			return append(r[:5], r[6], r[5])
		},
		"unknown-content": func(r []map[string]any) []map[string]any {
			r[5]["content"] = []map[string]any{{"type": "image", "data": "AAA="}}
			return r
		},
		"unknown-record": func(r []map[string]any) []map[string]any { r[1]["type"] = "context-edit"; return r },
		"injected-content": func(r []map[string]any) []map[string]any {
			r[5]["providerData"] = map[string]any{"skipRun": true}
			return r
		},
		"missing-call":    func(r []map[string]any) []map[string]any { r[4]["callId"] = "foreign-call"; return r },
		"bad-arguments":   func(r []map[string]any) []map[string]any { r[3]["arguments"] = "{bad"; return r },
		"unfinished-tool": func(r []map[string]any) []map[string]any { r[4]["status"] = "in_progress"; return r },
		"unresolved-tool": func(r []map[string]any) []map[string]any { r[5]["parentId"] = "call"; return append(r[:4], r[5:]...) },
		"supplemental-tool-content": func(r []map[string]any) []map[string]any {
			r[4]["providerData"] = map[string]any{"toolResult": map[string]any{"error": true, "content": "additional error"}}
			return r
		},
		"unknown-tool-output": func(r []map[string]any) []map[string]any {
			r[4]["output"] = map[string]any{"future": "output"}
			return r
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			st, c, run, _ := continuationCodeBuddyProjectionFixture(t, "projection-normal")
			rewriteContinuationCodeBuddyProjection(t, run.binding.NativePath, change)
			if _, err := run.complete(context.Background(), c.token()); err == nil {
				t.Fatal("unproven terminal was published")
			}
			h, err := (&store{dir: st.dir}).readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != continuationAccepted {
				t.Fatal("failure cleared accepted receipt")
			}
			path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("unproven native content was saved")
			}
		})
	}
}

func TestSessionContinuationCodeBuddyProjectionRequiresLiveProof(t *testing.T) {
	for _, mode := range []string{"nil-runtime", "wrong-generation", "wrong-binding", "invalid-input", "no-response", "no-stop", "cancelled", "wrong-writer"} {
		t.Run(mode, func(t *testing.T) {
			st, c, run, _ := continuationCodeBuddyProjectionFixture(t, "projection-normal")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			token := c.token()
			switch mode {
			case "nil-runtime":
				run = nil
			case "wrong-generation":
				token.Generation++
			case "wrong-binding":
				run.binding.NativeSessionID = "foreign"
			case "invalid-input":
				run.client.mu.Lock()
				run.input.reject()
				run.client.mu.Unlock()
			case "no-response":
				run.client.mu.Lock()
				run.input.replied = false
				run.client.mu.Unlock()
			case "no-stop":
				run.stopReason = ""
			case "cancelled":
				cancel()
			case "wrong-writer":
				run.lease.bindings = nil
			}
			if _, err := run.complete(ctx, token); err == nil {
				t.Fatal("completion accepted missing live ownership")
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			if err != nil || h.Phase != continuationAccepted {
				t.Fatal("preflight changed durable receipt")
			}
		})
	}
}
