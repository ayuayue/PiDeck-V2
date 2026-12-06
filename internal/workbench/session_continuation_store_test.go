//go:build !js && !android && !ios

package workbench

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// Store tests can write individual records to model interrupted transactions.
func (s *store) saveSessionHandoff(h continuationHandoff) (continuationHandoff, error) {
	if err := h.validate(); err != nil {
		return h, err
	}
	s.continuationMu.Lock()
	defer s.continuationMu.Unlock()
	lease, err := s.lockContinuationMetadata(context.Background(), h.SessionID)
	if err != nil {
		return h, err
	}
	defer lease.Close()
	root, err := s.continuationRoot(true)
	if err != nil {
		return h, err
	}
	defer root.Close()
	return saveContinuationHandoff(root, h)
}

func continuationFixture(id string) sessionContinuation {
	return sessionContinuation{
		Version: sessionContinuationVersion, SessionID: id, Workspace: "/project",
		ActiveSegmentID: "s1",
		Segments: []continuationSegment{{ID: "s1", Binding: continuationNativeBinding{
			Driver: "pi", Profile: "default-profile", Cwd: "/project", NativeSessionID: "native-p1",
			NativePath: "/native/pi.jsonl",
		}, FirstTurn: "turn-1", LastTurn: "turn-3"}},
	}
}

func handoffFixture(id string) continuationHandoff {
	history := "历史摘录：用户要求保留原文件。\n工具结果（来源 pi）：尚未确认。"
	return continuationHandoff{
		Version: sessionContinuationVersion, SessionID: id, ID: "h1",
		SourceSegmentID: "s1", TargetSegmentID: "s2", Generation: 1,
		Target: continuationBackendSelection{Driver: "codex-native", Profile: "codex-home-scope", Cwd: "/project"},
		Phase:  continuationPrepared, Request: continuationRequest{TurnID: "turn-4", Text: "继续\n不要修改旧记录"},
		History: history, HistoryBytes: len(history), BudgetBytes: 16 << 10,
		Sources: []continuationTurnRef{{SegmentID: "s1", TurnID: "turn-3", NativeTurnID: "entry-3"}},
	}
}

func TestSessionContinuationRoundTripPreservesLegacyFiles(t *testing.T) {
	st, err := newStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(st.sessions, "legacy.jsonl")
	original := []byte("{\"type\":\"session\",\"id\":\"旧会话-1\"}\n")
	if err := os.WriteFile(legacy, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.readSessionContinuation("旧会话-1"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy lookup = %v; want missing manifest", err)
	}
	if got, errs := st.readSessionContinuations(); len(got) != 0 || len(errs) != 0 {
		t.Fatalf("legacy listing = %v, %v", got, errs)
	}
	base := filepath.Join(st.dir, "session-continuations")
	if _, err := os.Stat(base); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("reading legacy data created continuation storage: %v", err)
	}
	m := continuationFixture("旧会话-1")
	m.ContextBoundary = &continuationTurnRef{SegmentID: "s1", TurnID: "turn-2"}
	m.Segments[0].Aliases = []string{"existing-list-id"}
	saved, err := st.saveSessionContinuation(m)
	if err != nil || saved.Revision != 1 || m.Revision != 0 {
		t.Fatalf("first save = %+v, %v; want revision 1 without mutating input", saved, err)
	}
	reopened := &store{dir: st.dir}
	got, err := reopened.readSessionContinuation(m.SessionID)
	if err != nil || !reflect.DeepEqual(got, saved) {
		t.Fatalf("restart = %+v, %v; want %+v", got, err, saved)
	}
	if raw, err := os.ReadFile(legacy); err != nil || string(raw) != string(original) {
		t.Fatalf("legacy file = %q, %v; want unchanged bytes", raw, err)
	}
	info, err := os.Stat(filepath.Join(base, m.SessionID, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("manifest permissions = %o, want 600", info.Mode().Perm())
	}
}

func TestSessionContinuationRejectsInvalidManifest(t *testing.T) {
	cases := map[string]func(*sessionContinuation){
		"missing active":    func(m *sessionContinuation) { m.ActiveSegmentID = "absent" },
		"duplicate segment": func(m *sessionContinuation) { m.Segments = append(m.Segments, m.Segments[0]) },
		"duplicate native": func(m *sessionContinuation) {
			next := m.Segments[0]
			next.ID, next.Binding.NativePath = "s2", "/another-path-to-same-native"
			m.Segments = append(m.Segments, next)
		},
		"missing scope": func(m *sessionContinuation) { m.Segments[0].Binding.Profile = "" },
		"bad boundary": func(m *sessionContinuation) {
			m.ContextBoundary = &continuationTurnRef{SegmentID: "absent", TurnID: "turn-1"}
		},
		"bad handoff": func(m *sessionContinuation) { m.PendingHandoffID = "../handoff" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			st := &store{dir: t.TempDir()}
			m := continuationFixture("logical-1")
			mutate(&m)
			if _, err := st.saveSessionContinuation(m); err == nil {
				t.Fatal("invalid manifest was saved")
			}
			if entries, err := os.ReadDir(st.dir); err != nil || len(entries) != 0 {
				t.Fatalf("invalid manifest changed storage: %v, %v", entries, err)
			}
		})
	}
	st := &store{dir: t.TempDir()}
	m := continuationFixture("logical-1")
	next := m.Segments[0]
	next.ID, next.Binding.Profile = "s2", "other-profile"
	m.Segments = append(m.Segments, next)
	if _, err := st.saveSessionContinuation(m); err != nil {
		t.Fatalf("same native ID under distinct scopes was rejected: %v", err)
	}
}

func TestSessionContinuationRejectsUnsafePaths(t *testing.T) {
	st := &store{dir: t.TempDir()}
	for _, id := range []string{"", ".", "..", "../outside", `..\outside`, "/absolute", `C:\absolute`, "a:b", "a ", "x.", "CON", "nul.json", "LPT1", string([]byte{0xff}), strings.Repeat("a", 201)} {
		t.Run(id, func(t *testing.T) {
			m := continuationFixture(id)
			if _, err := st.saveSessionContinuation(m); err == nil {
				t.Fatal("unsafe identity was saved")
			}
			if _, err := st.readSessionContinuation(id); err == nil {
				t.Fatal("unsafe identity was read")
			}
			if _, err := st.readSessionHandoff("logical-1", id); err == nil {
				t.Fatal("unsafe handoff path was read")
			}
		})
	}
	if entries, err := os.ReadDir(st.dir); err != nil || len(entries) != 0 {
		t.Fatalf("invalid paths changed storage: %v, %v", entries, err)
	}
}

func TestSessionContinuationProtectsUnreadableManifest(t *testing.T) {
	for _, raw := range []string{
		`{"version":2,"future":"preserve"}`,
		`{"version":1,`,
		`{"version":0}`,
	} {
		t.Run(raw, func(t *testing.T) {
			st := &store{dir: t.TempDir()}
			path := filepath.Join(st.dir, "session-continuations", "logical-1", "manifest.json")
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := st.readSessionContinuation("logical-1"); err == nil {
				t.Fatal("unreadable manifest was accepted")
			}
			if _, err := st.saveSessionContinuation(continuationFixture("logical-1")); err == nil {
				t.Fatal("unreadable manifest was overwritten")
			} else if strings.Contains(raw, `"version":2`) && !errors.Is(err, errContinuationVersion) {
				t.Fatalf("future version = %v; want unsupported version", err)
			}
			got, err := os.ReadFile(path)
			if err != nil || string(got) != raw {
				t.Fatalf("original manifest changed: %q, %v", got, err)
			}
			if _, err := st.saveSessionContinuation(continuationFixture("logical-2")); err != nil {
				t.Fatal(err)
			}
			manifests, failures := st.readSessionContinuations()
			if len(manifests) != 1 || manifests[0].SessionID != "logical-2" || len(failures) != 1 {
				t.Fatalf("partial listing = %+v, %v", manifests, failures)
			}
		})
	}
}

func TestSessionContinuationRejectsForeignOrUnknownManifestFields(t *testing.T) {
	for _, change := range []func(map[string]any){
		func(m map[string]any) { m["sessionId"] = "foreign" },
		func(m map[string]any) { m["futureField"] = "preserve" },
		func(m map[string]any) { m["revision"] = 0 },
	} {
		st := &store{dir: t.TempDir()}
		saved, err := st.saveSessionContinuation(continuationFixture("logical-1"))
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(st.dir, "session-continuations", saved.SessionID, "manifest.json")
		raw, _ := os.ReadFile(path)
		var fields map[string]any
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		change(fields)
		raw, _ = json.Marshal(fields)
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := st.saveSessionContinuation(saved); err == nil {
			t.Fatal("foreign or unrecognized metadata was overwritten")
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != string(raw) {
			t.Fatalf("protected metadata changed: %q, %v", got, err)
		}
	}
}

func TestSessionContinuationRevisionRejectsConcurrentStaleWriters(t *testing.T) {
	st := &store{dir: t.TempDir()}
	m, err := st.saveSessionContinuation(continuationFixture("logical-1"))
	if err != nil {
		t.Fatal(err)
	}
	const writers = 8
	var wg sync.WaitGroup
	results := make(chan error, writers)
	for range writers {
		wg.Go(func() {
			_, err := st.saveSessionContinuation(m)
			results <- err
		})
	}
	wg.Wait()
	close(results)
	successes, conflicts := 0, 0
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, errContinuationConflict):
			conflicts++
		default:
			t.Fatal(err)
		}
	}
	if successes != 1 || conflicts != writers-1 {
		t.Fatalf("writers: %d succeeded, %d conflicted", successes, conflicts)
	}
	if got, err := st.readSessionContinuation(m.SessionID); err != nil || got.Revision != 2 {
		t.Fatalf("stored revision = %d, %v; want 2", got.Revision, err)
	}
}

func TestSessionContinuationHandoffCommitOrderAndFrozenPayload(t *testing.T) {
	st := &store{dir: t.TempDir()}
	m := continuationFixture("logical-1")
	m.PendingHandoffID = "h1"
	if _, err := st.saveSessionContinuation(m); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("manifest without handoff = %v; want missing record", err)
	}
	if _, err := st.readSessionContinuation(m.SessionID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed commit published a manifest: %v", err)
	}
	h, err := st.saveSessionHandoff(handoffFixture(m.SessionID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.saveSessionContinuation(m); err != nil {
		t.Fatal(err)
	}
	loaded, err := (&store{dir: st.dir}).readSessionHandoff(m.SessionID, h.ID)
	if err != nil || !reflect.DeepEqual(loaded, h) {
		t.Fatalf("restored handoff = %+v, %v; want %+v", loaded, err, h)
	}
	changed := h
	changed.Request.Text = "different request"
	if _, err := st.saveSessionHandoff(changed); err == nil {
		t.Fatal("frozen request was changed")
	}
	for _, phase := range []continuationHandoffPhase{continuationTargetReady, continuationSending} {
		h.Phase = phase
		h, err = st.saveSessionHandoff(h)
		if err != nil {
			t.Fatal(err)
		}
	}
	h.Phase, h.NativeTurnID = continuationAccepted, "native-turn-4"
	next, err := st.saveSessionHandoff(h)
	if err != nil || next.Revision != 4 {
		t.Fatalf("acknowledgement save = %+v, %v", next, err)
	}
	if _, err := st.saveSessionHandoff(h); !errors.Is(err, errContinuationConflict) {
		t.Fatalf("stale acknowledgement = %v; want revision conflict", err)
	}
}

func TestSessionContinuationHandoffReferencesMatchSegments(t *testing.T) {
	for _, problem := range []string{"source", "target"} {
		t.Run(problem, func(t *testing.T) {
			st := &store{dir: t.TempDir()}
			m := continuationFixture("logical-1")
			h := handoffFixture(m.SessionID)
			target := continuationSegment{ID: "s2", HandoffID: h.ID, Binding: continuationNativeBinding{
				Driver: h.Target.Driver, Profile: h.Target.Profile, Cwd: h.Target.Cwd, NativeSessionID: "native-c1",
			}}
			if problem == "source" {
				h.SourceSegmentID = "absent"
			} else {
				target.Binding.Profile = "different-account"
			}
			if _, err := st.saveSessionHandoff(h); err != nil {
				t.Fatal(err)
			}
			m.Segments = append(m.Segments, target)
			m.ActiveSegmentID = "s2"
			if _, err := st.saveSessionContinuation(m); err == nil {
				t.Fatal("manifest published an inconsistent handoff reference")
			}
			if _, err := st.readSessionContinuation(m.SessionID); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("rejected commit left a manifest: %v", err)
			}
		})
	}
}

func TestSessionContinuationHandoffRejectsFutureVersionAndBudgetMismatch(t *testing.T) {
	st := &store{dir: t.TempDir()}
	h := handoffFixture("logical-1")
	h.HistoryBytes--
	if _, err := st.saveSessionHandoff(h); err == nil {
		t.Fatal("incorrect UTF-8 byte count was saved")
	}
	h = handoffFixture("logical-1")
	h.BudgetBytes = h.HistoryBytes - 1
	if _, err := st.saveSessionHandoff(h); err == nil {
		t.Fatal("over-budget history was saved")
	}
	h = handoffFixture("logical-1")
	h.Request.Text = string([]byte{0xff})
	if _, err := st.saveSessionHandoff(h); err == nil {
		t.Fatal("invalid UTF-8 request was silently replaced")
	}
	h = handoffFixture("logical-1")
	if _, err := st.saveSessionHandoff(h); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(st.dir, "session-continuations", h.SessionID, "handoffs", h.ID+".json")
	raw := []byte(`{"version":2,"doNotLose":"future handoff"}`)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.saveSessionHandoff(h); !errors.Is(err, errContinuationVersion) {
		t.Fatalf("future handoff update = %v; want unsupported version", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != string(raw) {
		t.Fatalf("future handoff changed: %q, %v", got, err)
	}
}

func TestSessionContinuationRecordSizeLimitNeverTruncates(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := writeContinuationRecord(root, "large.json", strings.Repeat("x", continuationRecordBytes)); err == nil {
		t.Fatal("oversize serialized record was saved")
	}
	if _, err := root.Stat("large.json"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("oversize write left a partial record: %v", err)
	}
	file, err := root.OpenFile("large.json", os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(file.Truncate(continuationRecordBytes+1), file.Close()); err != nil {
		t.Fatal(err)
	}
	var m sessionContinuation
	if err := readContinuationRecord(root, "large.json", &m); err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("oversize read = %v; want explicit size rejection", err)
	}
}

func TestSessionContinuationAtomicFailureCleansTemporaryFile(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.Mkdir("occupied", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("occupied/keep.txt", []byte("preserve"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeContinuationRecord(root, "occupied", continuationFixture("logical-1")); err == nil {
		t.Fatal("atomic publication over a directory succeeded")
	}
	if got, err := root.ReadFile("occupied/keep.txt"); err != nil || string(got) != "preserve" {
		t.Fatalf("existing data changed: %q, %v", got, err)
	}
	dir, err := root.Open(".")
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil || len(entries) != 1 || entries[0].Name() != "occupied" {
		t.Fatalf("failed atomic write left temporary files: %v, %v", entries, err)
	}
}

func TestSessionContinuationExcludedFromSettingsBackup(t *testing.T) {
	st, err := newStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.save(); err != nil {
		t.Fatal(err)
	}
	if _, err := st.saveSessionHandoff(handoffFixture("logical-1")); err != nil {
		t.Fatal(err)
	}
	if _, err := st.saveSessionContinuation(continuationFixture("logical-1")); err != nil {
		t.Fatal(err)
	}
	raw, err := (&app{st: st}).settingsZip()
	if err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	foundConfig := false
	for _, file := range reader.File {
		if strings.HasPrefix(file.Name, "session-continuations/") {
			t.Fatalf("private conversation data leaked into settings backup: %s", file.Name)
		}
		foundConfig = foundConfig || file.Name == "config.json"
	}
	if !foundConfig {
		t.Fatal("test did not export settings")
	}
}

func TestSessionContinuationRootRejectsEscapingSymlink(t *testing.T) {
	st := &store{dir: t.TempDir()}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(st.dir, "session-continuations")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink creation requires Windows privileges: %v", err)
		}
		t.Fatal(err)
	}
	if _, err := st.saveSessionContinuation(continuationFixture("logical-1")); err == nil {
		t.Fatal("write escaped the app data root")
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("outside directory changed: %v, %v", entries, err)
	}
}
