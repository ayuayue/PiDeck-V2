//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionContinuationProjectionOversizeEnvelopeDoesNotCorruptJournal(t *testing.T) {
	st := &store{dir: t.TempDir()}
	if _, err := st.appendContinuationTurn("logical", "s1", continuationProjectionFixture("t1")); err != nil {
		t.Fatal(err)
	}
	path := projectionFile(st, "logical", "s1")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.appendContinuationTurn("logical", "s1", continuationProjectionFixture(strings.Repeat("x", continuationProjectionLineBytes))); err == nil {
		t.Fatal("oversize envelope was appended even though it cannot be scanned")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("oversize envelope changed journal: %v", err)
	}
	if cursor, err := st.appendContinuationTurn("logical", "s1", continuationProjectionFixture("t2")); err != nil || cursor.Sequence != 2 {
		t.Fatalf("valid append after rejection = %+v, %v", cursor, err)
	}
}

func TestSessionContinuationProjectionCannotBeReboundThroughManifest(t *testing.T) {
	for _, mutation := range []string{"rebind", "reorder", "remove"} {
		t.Run(mutation, func(t *testing.T) {
			st := &store{dir: t.TempDir()}
			m := continuationFixture("logical")
			s2 := m.Segments[0]
			s2.ID, s2.Binding.NativeSessionID = "s2", "native-p2"
			m.Segments = append(m.Segments, s2)
			m, err := st.saveSessionContinuation(m)
			if err != nil {
				t.Fatal(err)
			}
			original := continuationProjectionFixture("t1")
			if _, err := st.appendContinuationTurn("logical", "s1", original); err != nil {
				t.Fatal(err)
			}
			switch mutation {
			case "rebind":
				m.Segments[0].Binding.NativeSessionID = "different-native"
			case "reorder":
				m.Segments[0], m.Segments[1] = m.Segments[1], m.Segments[0]
			case "remove":
				m.Segments = m.Segments[:1]
			}
			if _, err := st.saveSessionContinuation(m); err == nil {
				t.Fatal("manifest changed the source or position of an existing projection")
			}
			got, err := st.readSessionContinuation("logical")
			if err != nil || len(got.Segments) != 2 || got.Segments[0].Binding.NativeSessionID != "native-p1" {
				t.Fatalf("original binding changed: %+v, %v", got, err)
			}
			got.Segments[0].Binding.NativePath = "/relocated/native-p1.jsonl"
			s3 := got.Segments[1]
			s3.ID, s3.Binding.NativeSessionID = "s3", "native-p3"
			got.Segments = append(got.Segments, s3)
			if _, err := st.saveSessionContinuation(got); err != nil {
				t.Fatalf("append or native-path relocation was rejected: %v", err)
			}
			page, err := st.readContinuationTurns("logical", "s1", continuationProjectionCursor{}, 1)
			if err != nil || len(page.Turns) != 1 || page.Turns[0].Final != original.Final {
				t.Fatalf("existing projection changed: %+v, %v", page, err)
			}
		})
	}
}

func TestSessionContinuationProjectionRootRejectsExternalSegmentSymlink(t *testing.T) {
	st := &store{dir: t.TempDir()}
	outside := t.TempDir()
	parent := filepath.Join(st.dir, "session-continuations", "logical")
	if err := os.MkdirAll(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(parent, "segments")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := st.appendContinuationTurn("logical", "s1", continuationProjectionFixture("t1")); err == nil {
		t.Fatal("projection escaped its storage root")
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("outside directory changed: %v, %v", entries, err)
	}
}
