//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionContinuationPiInitialPrepareRetainsImportForExplicitRetry(t *testing.T) {
	for _, mode := range []string{"after-import", "after-sync", "capacity", "partial-journal"} {
		t.Run(mode, func(t *testing.T) {
			f := newContinuationPiInitialPrepareFixture(t, nil)
			calls := 0
			budget := continuationContextBudget{}
			if mode == "capacity" {
				budget.PromptBytes = 1
			}
			journalPath := filepath.Join(f.st.dir, "session-continuations", continuationProjectionPath("logical", "s1"))
			inspect := func(ctx context.Context) (continuationSourceState, error) {
				calls++
				state, err := settledContinuationSource(7)(ctx)
				if calls == 3 {
					switch mode {
					case "after-import":
						state.PendingNotices = 1
					case "after-sync":
						appendContinuationNativeRows(t, f.binding.NativePath,
							continuationPiTestEntry("u2", "a1", continuationPiTestMessage("user", "new task")),
							continuationPiTestEntry("a2", "u2", continuationPiTestMessage("assistant", "new answer")))
					case "partial-journal":
						raw, readErr := os.ReadFile(journalPath)
						if readErr != nil {
							t.Fatal(readErr)
						}
						if writeErr := os.WriteFile(journalPath, append(raw, []byte("{partial")...), 0o600); writeErr != nil {
							t.Fatal(writeErr)
						}
					}
				} else if calls == 4 && mode == "after-sync" {
					state.PendingNotices = 1
				}
				return state, err
			}
			c, _, err := f.st.prepareInitialContinuationPiSwitch(context.Background(), f.draft, f.binding, f.input, f.lease, budget, inspect)
			if err == nil || c.Manifest.SessionID != "logical" || c.Manifest.PendingHandoffID != "" {
				t.Fatalf("failed preparation hid or damaged import: %v", err)
			}
			m, err := (&store{dir: f.st.dir}).readSessionContinuation("logical")
			wantRevision, wantRows := uint64(1), 1
			if mode == "after-sync" {
				wantRevision, wantRows = 2, 2
			}
			if err != nil || m.Revision != wantRevision || c.Manifest.Revision != m.Revision {
				t.Fatalf("returned import did not reflect committed synchronization: %v", err)
			}
			journal := continuationPiJournalBytes(t, f.st, m)
			if mode != "partial-journal" {
				history, err := (&store{dir: f.st.dir}).readContinuationHistory(context.Background(), m)
				if err != nil || len(history) != wantRows || history[0].Final != "原生回复" || (wantRows == 2 && history[1].Final != "new answer") {
					t.Fatalf("failure hid valid imported history: %v", err)
				}
			}
			if _, err := f.st.readSessionHandoff("logical", "h1"); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("failed initial preparation saved handoff")
			}
			f.m = m
			_, _, err = f.prepare(settledContinuationSource(7))
			if (mode == "partial-journal") != (err != nil) || !bytes.Equal(journal, continuationPiJournalBytes(t, f.st, m)) {
				t.Fatalf("retry rewrote imported evidence: %v", err)
			}
			assertContinuationPiStagingEmpty(t, f.st)
		})
	}
}

func TestSessionContinuationPiInitialPrepareDoesNotOverwriteCatalog(t *testing.T) {
	for _, mode := range []string{"corrupt-catalog", "owned-native"} {
		t.Run(mode, func(t *testing.T) {
			f := newContinuationPiInitialPrepareFixture(t, nil)
			var path string
			if mode == "corrupt-catalog" {
				path = filepath.Join(f.st.dir, "session-continuations", "logical", "manifest.json")
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("broken catalog"), 0o600); err != nil {
					t.Fatal(err)
				}
			} else {
				other := continuationFixture("other")
				other.Workspace, other.Segments[0].Binding = f.binding.Cwd, f.binding
				if _, err := f.st.saveSessionContinuation(other); err != nil {
					t.Fatal(err)
				}
				path = filepath.Join(f.st.dir, "session-continuations", "other", "manifest.json")
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := f.prepareInitial(settledContinuationSource(7)); err == nil {
				t.Fatal("initial preparation overwrote existing catalog ownership")
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("rejected initial preparation modified catalog")
			}
			assertContinuationPiStagingEmpty(t, f.st)
		})
	}
}

func TestSessionContinuationPiInitialPrepareImportsLargeDisplaySnapshot(t *testing.T) {
	text := strings.Repeat("完整历史内容\n", 30000)
	f := newContinuationPiInitialPrepareFixture(t, nil,
		continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "large request")),
		continuationPiTestEntry("a1", "u1", continuationPiTestMessage("assistant", text)))
	c, _, err := f.prepareInitial(settledContinuationSource(7))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(f.binding.NativePath); err != nil { // Only this test's native fixture.
		t.Fatal(err)
	}
	history, err := (&store{dir: f.st.dir}).readContinuationHistory(context.Background(), c.Manifest)
	if err != nil || len(history) != 1 || history[0].Final != text {
		t.Fatalf("first import lost independent full display snapshot: %v", err)
	}
}

func TestSessionContinuationPiAdoptRequiresExplicitPublicationCheck(t *testing.T) {
	f := newContinuationPiInitialPrepareFixture(t, nil)
	if _, _, err := f.st.adoptContinuationPiWithCheck(context.Background(), "logical", "s1", f.binding, f.lease, nil); err == nil {
		t.Fatal("checked import accepted missing publication guard")
	}
	assertContinuationPiInitialUnpublished(t, f)
}
