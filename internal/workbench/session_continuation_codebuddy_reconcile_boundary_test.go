//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSessionContinuationCodeBuddyRecoveryRequiresScopeOwnerAndRetirement(t *testing.T) {
	for _, mode := range []string{"stale-token", "wrong-generation", "cancelled", "nil-plan", "nil-writer", "closed-writer", "source-only-writer", "foreign-root", "wrong-selection", "changed-profile", "outside-project", "subagent-id", "target-ready", "missing-proof", "sender-live"} {
		t.Run(mode, func(t *testing.T) {
			var change []func(*continuationNativeBinding)
			if mode == "outside-project" {
				path := filepath.Join(t.TempDir(), "elsewhere.jsonl")
				change = append(change, func(b *continuationNativeBinding) { b.NativePath = path })
			} else if mode == "subagent-id" {
				change = append(change, func(b *continuationNativeBinding) {
					b.NativeSessionID = "agent-child"
					b.NativePath = filepath.Join(filepath.Dir(b.NativePath), b.NativeSessionID+".jsonl")
				})
			}
			st, c, lease, plan, commands := continuationCodeBuddyRecoveryFixture(t, mode, change...)
			token := c.token()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			proof := stoppedContinuationCodeBuddyFixture
			switch mode {
			case "stale-token":
				token.ManifestRevision++
			case "wrong-generation":
				token.Generation++
			case "cancelled":
				cancel()
			case "nil-plan":
				plan = nil
			case "nil-writer":
				lease = nil
			case "closed-writer":
				lease.Close()
			case "source-only-writer":
				lease.Close()
				var err error
				lease, err = st.acquireContinuationWriter(ctx, c.Manifest.SessionID, []continuationNativeBinding{c.Manifest.Segments[0].Binding})
				if err != nil {
					t.Fatal(err)
				}
				defer lease.Close()
			case "foreign-root":
				_, _, other, _, _ := continuationCodeBuddyRecoveryFixture(t, "normal")
				lease = other
			case "wrong-selection":
				plan.selection.Profile = "another-profile"
			case "changed-profile":
				plan.command.Env = append(plan.command.Env, "CODEBUDDY_CONFIG_DIR="+t.TempDir())
			case "missing-proof":
				proof = nil
			case "sender-live":
				proof = func(context.Context) error { return errContinuationSourceBusy }
			}
			if _, err := st.reconcileContinuationCodeBuddy(ctx, token, lease, plan, proof); err == nil {
				t.Fatal("recovery accepted missing scope, ownership or retirement proof")
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			m, manifestErr := st.readSessionContinuation(c.Manifest.SessionID)
			if err != nil || manifestErr != nil || h.Revision != c.Handoff.Revision || h.Phase != c.Handoff.Phase || m.Revision != c.Manifest.Revision {
				t.Fatal("invalid preflight changed durable state")
			}
			if _, err := os.Stat(commands); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("invalid preflight launched CodeBuddy")
			}
		})
	}
}

func TestSessionContinuationCodeBuddyRecoveryKeepsAmbiguousReceiptUnknown(t *testing.T) {
	for _, mode := range []string{"missing-file", "partial-file", "invalid-utf8", "wrong-session", "wrong-cwd", "changed-request", "wrong-image", "missing-blob", "duplicate-user", "duplicate-id", "no-user", "unknown-record"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, plan, _ := continuationCodeBuddyRecoveryFixture(t, "normal")
			path := c.Manifest.Segments[1].Binding.NativePath
			switch mode {
			case "missing-file":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "partial-file", "invalid-utf8":
				raw, _ := os.ReadFile(path)
				tail := []byte("{partial")
				if mode == "invalid-utf8" {
					tail = []byte{255, '\n'}
				}
				if err := os.WriteFile(path, append(raw, tail...), 0600); err != nil {
					t.Fatal(err)
				}
			case "wrong-image", "missing-blob":
				id := continuationContentHash(c.Handoff.Request.Images[0].Data)
				blob := filepath.Join(plan.home, "blobs", id[:2], id+".png")
				if mode == "missing-blob" {
					if err := os.Remove(blob); err != nil {
						t.Fatal(err)
					}
				} else if err := os.WriteFile(blob, []byte{9, 8, 7}, 0600); err != nil {
					t.Fatal(err)
				}
			default:
				rewriteContinuationCodeBuddyProjection(t, path, func(r []map[string]any) []map[string]any {
					switch mode {
					case "wrong-session":
						r[6]["sessionId"] = "foreign"
					case "wrong-cwd":
						r[0]["cwd"] = t.TempDir()
					case "changed-request":
						r[0]["content"] = []map[string]any{{"type": "input_text", "text": "rewritten"}}
					case "duplicate-user":
						raw, _ := json.Marshal(r[0])
						var duplicate map[string]any
						_ = json.Unmarshal(raw, &duplicate)
						duplicate["id"] = "another-user"
						r = append(r, duplicate)
					case "duplicate-id":
						r[6]["id"] = r[0]["id"]
					case "no-user":
						r = r[1:]
					case "unknown-record":
						r[6]["type"] = "future-record"
					}
					return r
				})
			}
			before, _ := os.ReadFile(path)
			got, err := st.reconcileContinuationCodeBuddy(context.Background(), c.token(), lease, plan, stoppedContinuationCodeBuddyFixture)
			if err == nil || got.Handoff.Phase != continuationDeliveryUnknown || got.Handoff.NativeTurnID != "" {
				t.Fatalf("ambiguous receipt = %+v, %v", got.Handoff, err)
			}
			h, _ := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			m, _ := st.readSessionContinuation(c.Manifest.SessionID)
			if h.Phase != continuationDeliveryUnknown || m.PendingHandoffID != h.ID || m.Segments[1].FirstTurn != "" {
				t.Fatal("ambiguous input was completed or made replayable")
			}
			after, _ := os.ReadFile(path)
			if !bytes.Equal(before, after) {
				t.Fatal("recovery changed native evidence")
			}
		})
	}
}

func TestSessionContinuationCodeBuddyRecoveryReceiptDoesNotProveTerminal(t *testing.T) {
	for _, mode := range []string{"user-only", "no-terminal", "unknown-stop", "foreign-request", "foreign-root", "branch", "unresolved-tool", "supplemental-tool", "different-confirmed-id"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, plan, _ := continuationCodeBuddyRecoveryFixture(t, mode)
			if mode == "different-confirmed-id" {
				c = mustAdvanceContinuationSwitch(t, st, c, continuationAccepted, "another-user-entry")
			} else if mode != "user-only" {
				rewriteContinuationCodeBuddyProjection(t, c.Manifest.Segments[1].Binding.NativePath, func(r []map[string]any) []map[string]any {
					switch mode {
					case "no-terminal":
						r = r[:6]
					case "unknown-stop":
						r[6]["stopReason"] = "future-stop"
					case "foreign-request":
						r[6]["requestId"] = "foreign"
					case "foreign-root":
						r[6]["rootRequestId"] = "foreign"
					case "branch":
						r[5]["parentId"] = "reasoning"
					case "unresolved-tool":
						r[4]["status"] = "in_progress"
					case "supplemental-tool":
						r[4]["providerData"] = map[string]any{"toolResult": "additional output"}
					}
					return r
				})
			}
			got, err := st.reconcileContinuationCodeBuddy(context.Background(), c.token(), lease, plan, stoppedContinuationCodeBuddyFixture)
			if err == nil || got.Handoff.Phase != continuationAccepted || got.Manifest.PendingHandoffID == "" {
				t.Fatalf("incomplete terminal = %+v, %v", got.Handoff, err)
			}
			wantID := "native-user-entry"
			if mode == "different-confirmed-id" {
				wantID = "another-user-entry"
			}
			if got.Handoff.NativeTurnID != wantID {
				t.Fatal("recovery changed a confirmed native identity")
			}
			path := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(c.Manifest.SessionID, c.Handoff.TargetSegmentID))
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("incomplete task acquired a terminal snapshot")
			}
			if _, err := st.reconcileContinuationCodeBuddy(context.Background(), got.token(), lease, plan, stoppedContinuationCodeBuddyFixture); err == nil {
				t.Fatal("rechecking incomplete history cleared pending")
			}
		})
	}
}
