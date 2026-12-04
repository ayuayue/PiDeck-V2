//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSessionContinuationPiSyncRejectsChangedOrUnownedHistory(t *testing.T) {
	for _, scenario := range []string{"stale revision", "zero revision", "nil lease", "closed lease", "wrong logical owner", "wrong root", "pending switch", "non-pi active", "non-latest active", "missing manifest reference", "missing journal", "partial journal", "damaged journal", "missing native", "partial native", "changed reply", "different branch", "unfinished request", "unsupported context", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			st, m, binding, lease := continuationPiSyncFixture(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			revision := m.Revision
			journalPath := filepath.Join(st.dir, "session-continuations", continuationProjectionPath(m.SessionID, "s1"))
			switch scenario {
			case "stale revision":
				revision++
			case "zero revision":
				revision = 0
			case "nil lease":
				lease = nil
			case "closed lease":
				lease.Close()
			case "wrong logical owner":
				lease = &continuationWriterLease{sessionID: "other"}
			case "wrong root":
				lease = continuationPiImportLease(t, &store{dir: t.TempDir()}, m.SessionID, binding)
			case "pending switch":
				h, _, err := st.buildNativeSessionHandoff(ctx, m.SessionID, m.Revision, continuationPiSyncDraft(m), continuationContextBudget{})
				if err != nil {
					t.Fatal(err)
				}
				c, err := st.prepareContinuationSwitch(ctx, m.Revision, h)
				if err != nil {
					t.Fatal(err)
				}
				m, revision = c.Manifest, c.Manifest.Revision
			case "non-pi active", "non-latest active", "missing manifest reference":
				if scenario == "missing manifest reference" {
					m.Segments[0].LastTurn = "missing"
				} else {
					other := binding
					other.Driver, other.NativeSessionID = "codex-native", "other-native"
					m.Segments = append(m.Segments, continuationSegment{ID: "s2", Binding: other})
					if scenario == "non-pi active" {
						m.ActiveSegmentID = "s2"
					}
				}
				var err error
				m, err = st.saveSessionContinuation(m)
				if err != nil {
					t.Fatal(err)
				}
				revision = m.Revision
			case "missing journal":
				if err := os.Remove(journalPath); err != nil {
					t.Fatal(err)
				}
			case "partial journal", "damaged journal":
				raw := continuationPiJournalBytes(t, st, m)
				if scenario == "partial journal" {
					raw = append(raw, '{')
				} else {
					raw = bytes.Replace(raw, []byte("原生回复"), []byte("损坏回复"), 1)
				}
				if err := os.WriteFile(journalPath, raw, 0o600); err != nil {
					t.Fatal(err)
				}
			case "missing native":
				if err := os.Remove(binding.NativePath); err != nil {
					t.Fatal(err)
				}
			case "partial native", "changed reply":
				raw, err := os.ReadFile(binding.NativePath)
				if err != nil {
					t.Fatal(err)
				}
				if scenario == "partial native" {
					raw = append(raw, '{')
				} else {
					raw = bytes.Replace(raw, []byte("原生回复"), []byte("改变回复"), 1)
				}
				if err := os.WriteFile(binding.NativePath, raw, 0o600); err != nil {
					t.Fatal(err)
				}
			case "different branch":
				appendContinuationNativeRows(t, binding.NativePath, continuationPiTestEntry("a2", "u1", continuationPiTestMessage("assistant", "different branch")))
			case "unfinished request":
				appendContinuationNativeRows(t, binding.NativePath, continuationPiTestEntry("u2", "a1", continuationPiTestMessage("user", "unfinished")))
			case "unsupported context":
				appendContinuationNativeRows(t, binding.NativePath, continuationPiContextRecord("future_context", "x", "a1", map[string]any{}))
			case "cancel":
				cancel()
			}
			manifestPath := filepath.Join(st.dir, "session-continuations", m.SessionID, "manifest.json")
			manifestBefore, err := os.ReadFile(manifestPath)
			if err != nil {
				t.Fatal(err)
			}
			journalBefore := continuationPiJournalBytes(t, st, m)
			_, source, err := st.syncContinuationPi(ctx, m.SessionID, revision, lease)
			if err == nil || len(source.files) != 0 {
				t.Fatal("invalid/unowned history was synchronized or returned a usable observation")
			}
			manifestAfter, err := os.ReadFile(manifestPath)
			if err != nil || !bytes.Equal(manifestBefore, manifestAfter) || !bytes.Equal(journalBefore, continuationPiJournalBytes(t, st, m)) {
				t.Fatal("rejected synchronization changed manifest or committed journal")
			}
		})
	}
}

func TestSessionContinuationPiSyncRejectsChangedCommittedNotes(t *testing.T) {
	for _, scenario := range []string{"changed", "hidden", "reordered"} {
		t.Run(scenario, func(t *testing.T) {
			st, binding, _ := continuationPiImportFixture(t,
				continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "task")),
				continuationPiTestEntry("a1", "u1", continuationPiTestMessage("assistant", "answer")),
				continuationPiContextRecord("custom_message", "v1", "a1", map[string]any{"customType": "note", "content": "visible note", "display": true}),
				continuationPiContextRecord("custom_message", "v2", "v1", map[string]any{"customType": "note", "content": "second note", "display": true}))
			lease := continuationPiImportLease(t, st, "logical", binding)
			m, _, err := st.adoptContinuationPi(context.Background(), "logical", "s1", binding, lease)
			if err != nil {
				t.Fatal(err)
			}
			before := continuationPiJournalBytes(t, st, m)
			raw, err := os.ReadFile(binding.NativePath)
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "changed":
				raw = bytes.Replace(raw, []byte("visible note"), []byte("changed note"), 1)
			case "hidden":
				raw = bytes.Replace(raw, []byte(`"display":true`), []byte(`"display":false`), 1)
			case "reordered":
				// Swap two committed note rows without changing their content.
				lines := bytes.Split(bytes.TrimSpace(raw), []byte{'\n'})
				second := bytes.Replace(lines[4], []byte(`"parentId":"v1"`), []byte(`"parentId":"a1"`), 1)
				first := bytes.Replace(lines[3], []byte(`"parentId":"a1"`), []byte(`"parentId":"v2"`), 1)
				raw = bytes.Join([][]byte{lines[0], lines[1], lines[2], second, first, nil}, []byte{'\n'})
			}
			if err := os.WriteFile(binding.NativePath, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, _, err := st.syncContinuationPi(context.Background(), m.SessionID, m.Revision, lease); err == nil || !bytes.Equal(before, continuationPiJournalBytes(t, st, m)) {
				t.Fatal("committed note was replaced, hidden or reordered")
			}
		})
	}
}
