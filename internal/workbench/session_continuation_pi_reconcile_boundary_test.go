//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
)

func TestSessionContinuationPiRecoveryRequiresExactScopeTokenAndWriter(t *testing.T) {
	for _, mode := range []string{"stale-token", "cancelled", "nil-plan", "nil-writer", "closed-writer", "source-only-writer", "foreign-root", "wrong-selection", "changed-profile", "outside-sessions", "target-ready"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, plan := continuationPiRecoveryFixture(t)
			token := c.token()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch mode {
			case "stale-token":
				token.ManifestRevision++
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
				other, _, otherLease, _ := continuationPiRecoveryFixture(t)
				if other.dir == st.dir {
					t.Fatal("fixture reused store")
				}
				lease = otherLease
			case "wrong-selection":
				plan.selection.Profile = "different-profile"
			case "changed-profile":
				plan.command.Env = append(plan.command.Env, "PI_CODING_AGENT_DIR="+t.TempDir())
			case "outside-sessions":
				plan.sessions = t.TempDir()
			case "target-ready":
				// Bind another fresh fixture but leave it unsent.
				lease.Close()
				var old *continuationWriterLease
				st, c, old, plan, _, _, _ = continuationPiStartFixture(t, "empty")
				old.Close()
				binding := continuationNativeBinding{Driver: "pi", Profile: plan.selection.Profile, Cwd: plan.selection.Cwd,
					NativeSessionID: "empty-target", NativePath: continuationChildEnv(plan.command.Env, "PIDECK_PI_START_NATIVE_PATH")}
				c = mustBindContinuationSwitch(t, st, c, continuationSegment{ID: c.Handoff.TargetSegmentID, HandoffID: c.Handoff.ID, Binding: binding})
				lease = mustContinuationWriter(t, st, c)
				defer lease.Close()
				token = c.token()
			}
			if _, err := st.reconcileContinuationPi(ctx, token, lease, plan, stoppedContinuationPiFixture); err == nil {
				t.Fatal("invalid recovery accepted")
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			m, manifestErr := st.readSessionContinuation(c.Manifest.SessionID)
			if err != nil || manifestErr != nil || h.Revision != c.Handoff.Revision || h.Phase != c.Handoff.Phase || m.Revision != c.Manifest.Revision {
				t.Fatal("invalid preflight changed persistent state")
			}
		})
	}
}

func TestSessionContinuationPiRecoveryKeepsAmbiguousInputUnknown(t *testing.T) {
	for _, mode := range []string{"missing-file", "partial-file", "wrong-header", "wrong-cwd", "changed-request", "changed-image", "duplicate-user", "no-user"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, plan := continuationPiRecoveryFixture(t)
			path := c.Manifest.Segments[1].Binding.NativePath
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "missing-file":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "duplicate-user":
				appendContinuationPiProjectionEntries(t, path,
					continuationPiProjectionMessage("second-user", "native-user-entry", "user", "", map[string]any{"type": "text", "text": "other input"}))
			default:
				switch mode {
				case "partial-file":
					raw = append(raw, '{')
				case "wrong-header":
					raw = bytes.Replace(raw, []byte("recovered-native-id"), []byte("other-native-id"), 1)
				case "wrong-cwd":
					cwd, _ := json.Marshal(c.Manifest.Segments[1].Binding.Cwd)
					raw = bytes.Replace(raw, cwd, []byte(`"different-cwd"`), 1)
				case "changed-request":
					prompt, _ := json.Marshal(c.Handoff.History + c.Handoff.Request.Text)
					raw = bytes.Replace(raw, prompt, []byte(`"extension rewrite"`), 1)
				case "changed-image":
					raw = bytes.Replace(raw, []byte("AAEC"), []byte("AwQF"), 1)
				case "no-user":
					raw = raw[:bytes.IndexByte(raw, '\n')+1]
				}
				if err := os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			before, _ := os.ReadFile(path)
			got, err := st.reconcileContinuationPi(context.Background(), c.token(), lease, plan, stoppedContinuationPiFixture)
			if err == nil || got.Handoff.Phase != continuationDeliveryUnknown || got.Handoff.NativeTurnID != "" {
				t.Fatalf("ambiguous input = %+v, %v", got, err)
			}
			h, err := st.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
			m, manifestErr := st.readSessionContinuation(c.Manifest.SessionID)
			if err != nil || manifestErr != nil || h.Phase != continuationDeliveryUnknown || m.PendingHandoffID != h.ID || m.Segments[1].FirstTurn != "" {
				t.Fatal("ambiguous native input was completed or made replayable")
			}
			after, _ := os.ReadFile(path)
			if !bytes.Equal(before, after) {
				t.Fatal("recovery repaired native data")
			}
		})
	}
}

func TestSessionContinuationPiRecoveryReceiptDoesNotProveCompletion(t *testing.T) {
	for _, mode := range []string{"user-only", "tool-in-progress", "unknown-role", "unknown-context", "unknown-stop", "different-confirmed-id"} {
		t.Run(mode, func(t *testing.T) {
			st, c, lease, plan := continuationPiRecoveryFixture(t)
			entry := continuationPiProjectionMessage("native-final", "native-user-entry", "assistant", "stop", map[string]any{"type": "text", "text": "native reply"})
			switch mode {
			case "tool-in-progress":
				entry = continuationPiProjectionMessage("tool-call", "native-user-entry", "assistant", "toolUse",
					map[string]any{"type": "toolCall", "id": "tool", "name": "read", "arguments": map[string]any{}})
			case "unknown-role":
				entry["message"].(map[string]any)["role"] = "future-role"
			case "unknown-context":
				entry = map[string]any{"type": "future-context", "id": "unknown", "parentId": "native-user-entry"}
			case "unknown-stop":
				entry["message"].(map[string]any)["stopReason"] = "future-stop"
			case "different-confirmed-id":
				c = mustAdvanceContinuationSwitch(t, st, c, continuationAccepted, "another-native-entry")
			}
			if mode != "user-only" {
				appendContinuationPiProjectionEntries(t, c.Manifest.Segments[1].Binding.NativePath, entry)
			}
			got, err := st.reconcileContinuationPi(context.Background(), c.token(), lease, plan, stoppedContinuationPiFixture)
			if err == nil || got.Handoff.Phase != continuationAccepted || got.Manifest.PendingHandoffID == "" {
				t.Fatalf("incomplete history = %+v, %v", got, err)
			}
			wantID := "native-user-entry"
			if mode == "different-confirmed-id" {
				wantID = "another-native-entry"
			}
			if got.Handoff.NativeTurnID != wantID {
				t.Fatal("recovery changed confirmed native identity")
			}
			page, err := st.readContinuationTurns(c.Manifest.SessionID, c.Handoff.TargetSegmentID, continuationProjectionCursor{}, 10)
			if err != nil && !errors.Is(err, os.ErrNotExist) || len(page.Turns) != 0 {
				t.Fatal("incomplete native task got a terminal display snapshot")
			}
			// A fresh token can recheck storage but never returns to a send phase.
			if _, err := st.reconcileContinuationPi(context.Background(), got.token(), lease, plan, stoppedContinuationPiFixture); err == nil {
				t.Fatal("recheck silently cleared unresolved native task")
			}
		})
	}
}
