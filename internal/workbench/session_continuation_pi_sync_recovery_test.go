//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionContinuationPiSyncResumesDurablePrefixAfterWriteFailure(t *testing.T) {
	st, m, binding, lease := continuationPiSyncFixture(t)
	prefix := continuationPiJournalBytes(t, st, m)
	large := strings.Repeat("complete native answer\n", 20000)
	appendContinuationNativeRows(t, binding.NativePath,
		continuationPiTestEntry("u2", "a1", continuationPiTestMessage("user", "second task")),
		continuationPiTestEntry("a2", "u2", continuationPiTestMessage("assistant", "second answer")),
		continuationPiTestEntry("u3", "a2", continuationPiTestMessage("user", "third task")),
		continuationPiTestEntry("a3", "u3", continuationPiTestMessage("assistant", large)))
	native, _, err := readContinuationPiHistory(context.Background(), binding)
	if err != nil {
		t.Fatal(err)
	}
	_, record, err := continuationTurnRecord(m.SessionID, "s1", native[2])
	if err != nil || !record.External {
		t.Fatal("fixture did not require an external blob")
	}
	blob := filepath.Join(st.dir, "session-continuations", continuationBlobPath(m.SessionID, record.Hash))
	if err := os.MkdirAll(filepath.Dir(blob), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blob, []byte("damaged blob"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, source, err := st.syncContinuationPi(context.Background(), m.SessionID, m.Revision, lease); err == nil || len(source.files) != 0 {
		t.Fatal("blob write failure returned success/a usable source")
	}
	persisted, err := st.readSessionContinuation(m.SessionID)
	if err != nil || persisted.Revision != m.Revision || persisted.Segments[0].LastTurn != "u1" {
		t.Fatalf("failed append published manifest references: %v", err)
	}
	partial := continuationPiJournalBytes(t, st, m)
	page, err := st.readContinuationTurns(m.SessionID, "s1", continuationProjectionCursor{}, continuationPageTurns)
	if err != nil || len(page.Turns) != 2 || !bytes.HasPrefix(partial, prefix) {
		t.Fatalf("completed prefix was lost after append failure: rows=%d err=%v", len(page.Turns), err)
	}
	if _, _, err := st.buildNativeSessionHandoff(context.Background(), m.SessionID, m.Revision, continuationPiSyncDraft(m), continuationContextBudget{}); err == nil {
		t.Fatal("incomplete synchronization produced a handoff")
	}
	// Remove only the corrupt test artifact. Production never repairs or
	// deletes a conflicting blob; recovery resumes once its cause is resolved.
	if err := os.Remove(blob); err != nil {
		t.Fatal(err)
	}
	reopened := &store{dir: st.dir}
	next, source, err := reopened.syncContinuationPi(context.Background(), m.SessionID, m.Revision, lease)
	if err != nil || next.Revision != m.Revision+1 || next.Segments[0].LastTurn != "u3" || source.check(context.Background(), next) != nil ||
		!bytes.HasPrefix(continuationPiJournalBytes(t, reopened, next), partial) {
		t.Fatalf("verified durable prefix did not resume: %v", err)
	}
	history, err := reopened.readContinuationHistory(context.Background(), next)
	if err != nil || len(history) != 3 || history[2].Final != large {
		t.Fatalf("recovered blob/history: rows=%d err=%v", len(history), err)
	}
}

func TestSessionContinuationPiSyncFinishesManifestAfterAllRowsAlreadySaved(t *testing.T) {
	st, m, binding, lease := continuationPiSyncFixture(t)
	appendContinuationNativeRows(t, binding.NativePath,
		continuationPiTestEntry("u2", "a1", continuationPiTestMessage("user", "next task")),
		continuationPiTestEntry("a2", "u2", continuationPiTestMessage("assistant", "next answer")))
	native, _, err := readContinuationPiHistory(context.Background(), binding)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a crash after the journal sync but before manifest publication.
	if _, err := st.appendContinuationTurn(m.SessionID, "s1", native[1]); err != nil {
		t.Fatal(err)
	}
	before := continuationPiJournalBytes(t, st, m)
	next, _, err := (&store{dir: st.dir}).syncContinuationPi(context.Background(), m.SessionID, m.Revision, lease)
	if err != nil || next.Revision != m.Revision+1 || next.Segments[0].LastTurn != "u2" || !bytes.Equal(before, continuationPiJournalBytes(t, st, next)) {
		t.Fatalf("metadata-only recovery rewrote/duplicated rows: %v", err)
	}
}

func TestSessionContinuationPiSyncDoesNotRecreateMissingCommittedBlob(t *testing.T) {
	st, binding, _ := continuationPiImportFixture(t,
		continuationPiTestEntry("u1", "", continuationPiTestMessage("user", "task")),
		continuationPiTestEntry("a1", "u1", continuationPiTestMessage("assistant", strings.Repeat("large answer\n", 30000))))
	lease := continuationPiImportLease(t, st, "logical", binding)
	m, _, err := st.adoptContinuationPi(context.Background(), "logical", "s1", binding, lease)
	if err != nil {
		t.Fatal(err)
	}
	root, err := st.continuationRoot(false)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	raw := bytes.TrimSpace(continuationPiJournalBytes(t, st, m))
	record, err := decodeContinuationProjectionRecord(raw)
	if err != nil || !record.External {
		t.Fatal("fixture did not create a blob")
	}
	blob := continuationBlobPath(m.SessionID, record.Hash)
	if err := root.Remove(blob); err != nil {
		t.Fatal(err)
	}
	appendContinuationNativeRows(t, binding.NativePath,
		continuationPiTestEntry("u2", "a1", continuationPiTestMessage("user", "new task")),
		continuationPiTestEntry("a2", "u2", continuationPiTestMessage("assistant", "new answer")))
	before := continuationPiJournalBytes(t, st, m)
	if _, _, err := st.syncContinuationPi(context.Background(), m.SessionID, m.Revision, lease); err == nil || !bytes.Equal(before, continuationPiJournalBytes(t, st, m)) {
		t.Fatal("missing committed evidence was silently recreated")
	}
	if _, err := root.Stat(blob); !os.IsNotExist(err) {
		t.Fatal("synchronization recreated the missing committed blob")
	}
}
