//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestSessionContinuationPiSyncSaveReturnsDurableState(t *testing.T) {
	for _, history := range []string{"empty-segment", "appended", "saved-prefix", "model-only"} {
		for _, exhausted := range []bool{true, false} {
			mode := "unchanged"
			if exhausted {
				mode = "revision-exhausted"
			}
			t.Run(history+"/"+mode, func(t *testing.T) {
				ctx := context.Background()
				var entries []map[string]any
				if history == "empty-segment" {
					entries = []map[string]any{continuationPiContextRecord("label", "state", "", map[string]any{})}
				}
				st, binding, _ := continuationPiImportFixture(t, entries...)
				lease := continuationPiImportLease(t, st, "logical", binding)
				m, _, err := st.adoptContinuationPi(ctx, "logical", "s1", binding, lease)
				if err != nil {
					t.Fatal(err)
				}
				first, last, model, count := "u1", "u2", "new-model", 2
				if history == "model-only" {
					m.Segments[0].Model = ""
					last, model, count = "u1", "test-model", 1
				} else {
					parent := "a1"
					if history == "empty-segment" {
						parent, first, count = "state", "u2", 1
					}
					reply := continuationPiTestMessage("assistant", "new native answer")
					reply["model"] = model
					appendContinuationNativeRows(t, binding.NativePath,
						continuationPiTestEntry("u2", parent, continuationPiTestMessage("user", "new native request")),
						continuationPiTestEntry("a2", "u2", reply))
				}
				if history == "saved-prefix" {
					turns, _, err := readContinuationPiHistory(ctx, binding)
					if err != nil || len(turns) != 2 {
						t.Fatalf("native prefix fixture: turns=%d err=%v", len(turns), err)
					}
					if _, err := st.appendContinuationTurn(m.SessionID, "s1", turns[1]); err != nil {
						t.Fatal(err)
					}
				}
				if exhausted {
					m.Revision = ^uint64(0)
				}
				// Seed valid metadata boundaries without changing production
				// save behavior or inventing native completion evidence.
				if exhausted || history == "model-only" {
					root, err := st.continuationRoot(false)
					if err != nil {
						t.Fatal(err)
					}
					err = writeContinuationRecord(root, filepath.Join(m.SessionID, "manifest.json"), m)
					closeErr := root.Close()
					if err != nil || closeErr != nil {
						t.Fatalf("seed synchronization metadata: %v, %v", err, closeErr)
					}
				}
				readFile := func(path string) []byte {
					t.Helper()
					raw, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					return raw
				}
				manifestPath := filepath.Join(st.dir, "session-continuations", m.SessionID, "manifest.json")
				manifestBefore, nativeBefore := readFile(manifestPath), readFile(binding.NativePath)
				journalBefore := continuationPiJournalBytes(t, st, m)
				want := m
				if !exhausted {
					want.Revision++
					want.Segments = slices.Clone(m.Segments)
					want.Segments[0].FirstTurn, want.Segments[0].LastTurn, want.Segments[0].Model = first, last, model
				}
				got, source, syncErr := st.syncContinuationPi(ctx, m.SessionID, m.Revision, lease)
				checkResult := func(got sessionContinuation, source continuationSourceFiles, err error) {
					t.Helper()
					if exhausted {
						if err == nil || err.Error() != "continuation revision exhausted" {
							t.Fatalf("sync missed manifest save rejection: %v", err)
						}
						if !reflect.DeepEqual(source, continuationSourceFiles{}) || !bytes.Equal(manifestBefore, readFile(manifestPath)) {
							t.Fatal("failed synchronization published metadata or a usable source")
						}
					} else if err != nil || source.revision != got.Revision || source.check(ctx, got) != nil {
						t.Fatalf("successful synchronization lost its source: %v", err)
					}
					stored, readErr := (&store{dir: st.dir}).readSessionContinuation(m.SessionID)
					if readErr != nil || !reflect.DeepEqual(stored, want) {
						t.Fatalf("durable synchronization state changed: %v", readErr)
					}
					if !reflect.DeepEqual(got, stored) {
						t.Fatalf("sync returned unsaved segment references/model: got=%+v durable=%+v", got.Segments, stored.Segments)
					}
				}
				checkResult(got, source, syncErr)
				journal := continuationPiJournalBytes(t, st, m)
				if !bytes.HasPrefix(journal, journalBefore) || ((history == "saved-prefix" || history == "model-only") && !bytes.Equal(journal, journalBefore)) {
					t.Fatal("synchronization rewrote a saved display prefix")
				}
				page, err := (&store{dir: st.dir}).readContinuationTurns(m.SessionID, "s1", continuationProjectionCursor{}, continuationPageTurns)
				if err != nil || len(page.Turns) != count {
					t.Fatalf("durable journal rows=%d want=%d err=%v", len(page.Turns), count, err)
				}
				manifest := readFile(manifestPath)
				retried, retriedSource, err := (&store{dir: st.dir}).syncContinuationPi(ctx, m.SessionID, want.Revision, lease)
				checkResult(retried, retriedSource, err)
				if !bytes.Equal(journal, continuationPiJournalBytes(t, st, m)) || !bytes.Equal(manifest, readFile(manifestPath)) || !bytes.Equal(nativeBefore, readFile(binding.NativePath)) {
					t.Fatal("explicit synchronization retry rewrote metadata, journal or native history")
				}
			})
		}
	}
}
