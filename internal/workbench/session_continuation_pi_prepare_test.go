//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"example.com/pideck/internal/remotewire"
)

type continuationPiPrepareFixture struct {
	st      *store
	m       sessionContinuation
	binding continuationNativeBinding
	lease   *continuationWriterLease
	draft   continuationHandoff
	wire    *continuationPiWire
	input   *continuationPiSource
	reads   atomic.Int32
}

func newContinuationPiPrepareFixture(t *testing.T, native func(map[string]any)) *continuationPiPrepareFixture {
	t.Helper()
	st, m, binding, lease := continuationPiSyncFixture(t)
	return continuationPiPrepareWireFixture(t, st, m, binding, lease, native)
}

func continuationPiPrepareWireFixture(t *testing.T, st *store, m sessionContinuation, binding continuationNativeBinding,
	lease *continuationWriterLease, native func(map[string]any)) *continuationPiPrepareFixture {
	t.Helper()
	w := newContinuationPiWire(t)
	input, err := w.client.reserveContinuationPi(7, binding.NativeSessionID, binding.NativePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(input.release)
	f := &continuationPiPrepareFixture{st: st, m: m, binding: binding, lease: lease,
		draft: continuationPiSyncDraft(m), wire: w, input: input}
	f.draft.Generation = 7
	f.draft.Request.Images = []remotewire.Image{{Data: []byte{0, 1, 2}, MimeType: "image/png", Name: "original.png"}}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case cmd := <-w.input:
				if cmd["type"] != "get_state" {
					t.Errorf("preparation issued a non-inspection command: %v", cmd["type"])
				}
				f.reads.Add(1)
				state := w.state()
				state["sessionId"], state["sessionFile"] = binding.NativeSessionID, binding.NativePath
				if native != nil {
					native(state)
				}
				w.reply(cmd, state)
			case <-stop:
				return
			}
		}
	}()
	t.Cleanup(func() {
		close(stop)
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("preparation wire did not stop")
		}
	})
	return f
}

func (f *continuationPiPrepareFixture) prepare(inspect func(context.Context) (continuationSourceState, error)) (continuationSwitch, continuationSourceFiles, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return f.st.prepareContinuationPiSwitch(ctx, f.m.Revision, f.draft, f.input, f.lease, continuationContextBudget{}, inspect)
}

func TestSessionContinuationPiPrepareSynchronizesAndFreezesNativeContext(t *testing.T) {
	f := newContinuationPiPrepareFixture(t, nil)
	prefix := continuationPiJournalBytes(t, f.st, f.m)
	appendContinuationNativeRows(t, f.binding.NativePath,
		continuationPiTestEntry("u2", "a1", continuationPiTestMessage("user", "new task")),
		continuationPiTestEntry("a2", "u2", continuationPiTestMessage("assistant", "new answer")),
		continuationPiContextRecord("context_edit", "edit", "a2", map[string]any{"targetId": "u2", "replacement": map[string]any{"content": "edited task"}}))
	nativeBefore, _ := os.ReadFile(f.binding.NativePath)
	c, source, err := f.prepare(settledContinuationSource(7))
	if err != nil {
		t.Fatal(err)
	}
	if c.Handoff.Phase != continuationPrepared || c.Manifest.PendingHandoffID != f.draft.ID || c.Manifest.ActiveSegmentID != "s1" ||
		len(c.Manifest.Segments) != 1 || c.Manifest.Revision != f.m.Revision+2 || source.revision+1 != c.Manifest.Revision ||
		!strings.Contains(c.Handoff.History, "edited task") || strings.Contains(c.Handoff.History, "new task") ||
		!strings.Contains(c.Handoff.History, "new answer") || !reflect.DeepEqual(c.Handoff.Request, f.draft.Request) {
		t.Fatalf("prepared native context/identity: %+v", c)
	}
	if err := source.check(context.Background(), c.Manifest); err != nil {
		t.Fatal(err)
	}
	reopened := &store{dir: f.st.dir}
	history, err := reopened.readContinuationHistory(context.Background(), c.Manifest)
	if err != nil || len(history) != 2 || history[1].Prompt != "new task" || history[1].Final != "new answer" ||
		!bytes.HasPrefix(continuationPiJournalBytes(t, f.st, c.Manifest), prefix) {
		t.Fatalf("ordinary history lost unedited native content: rows=%d err=%v", len(history), err)
	}
	saved, err := reopened.readSessionHandoff(c.Manifest.SessionID, c.Handoff.ID)
	if err != nil || !reflect.DeepEqual(saved, c.Handoff) {
		t.Fatalf("prepared handoff was not durable: %v", err)
	}
	if f.reads.Load() != 4 {
		t.Fatalf("native inspection count = %d", f.reads.Load())
	}
	after, _ := os.ReadFile(f.binding.NativePath)
	if !bytes.Equal(nativeBefore, after) {
		t.Fatal("preparation changed native history")
	}
	if err := f.wire.client.write(map[string]any{"type": "prompt"}); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatal("preparation released native input")
	}
	if _, err := (&store{dir: f.st.dir}).acquireContinuationWriter(context.Background(), c.Manifest.SessionID, []continuationNativeBinding{f.binding}); !errors.Is(err, errContinuationLeaseBusy) {
		t.Fatalf("preparation released native writer: %v", err)
	}
	if _, _, err := f.prepare(settledContinuationSource(7)); err == nil || f.reads.Load() != 4 {
		t.Fatal("repeated preparation inspected or replaced pending transaction")
	}
}

func TestSessionContinuationPiPrepareFreezesAttachmentsBeforeInspection(t *testing.T) {
	f := newContinuationPiPrepareFixture(t, nil)
	calls := 0
	inspect := func(ctx context.Context) (continuationSourceState, error) {
		calls++
		if calls == 1 {
			f.draft.Request.Images[0].Data[0] = 9
			f.draft.Request.Images[0].Name = "changed.png"
		}
		return settledContinuationSource(7)(ctx)
	}
	c, _, err := f.prepare(inspect)
	if err != nil || c.Handoff.Request.Images[0].Name != "original.png" || !bytes.Equal(c.Handoff.Request.Images[0].Data, []byte{0, 1, 2}) {
		t.Fatalf("caller changed frozen request during inspection: %v", err)
	}
}

func TestSessionContinuationPiPrepareAfterUnsentCancellation(t *testing.T) {
	for _, hasFile := range []bool{false, true} {
		t.Run(map[bool]string{false: "missing native file", true: "preserved native file"}[hasFile], func(t *testing.T) {
			ctx := context.Background()
			f := newContinuationPiPrepareFixture(t, nil)
			f.draft.Target.Driver = "pi"
			f.draft.Request.Text = "old unsent request"
			c, _, err := f.prepare(settledContinuationSource(7))
			if err != nil {
				t.Fatal(err)
			}
			target := continuationSegment{ID: c.Handoff.TargetSegmentID, HandoffID: c.Handoff.ID,
				Binding: continuationNativeBinding{Driver: "pi", Profile: c.Handoff.Target.Profile, Cwd: c.Handoff.Target.Cwd,
					NativeSessionID: "abandoned-pi", NativePath: filepath.Join(t.TempDir(), "abandoned.jsonl")}}
			const abandonedNative = "abandoned native content\n"
			if hasFile {
				if err := os.WriteFile(target.Binding.NativePath, []byte(abandonedNative), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			c = mustBindContinuationSwitch(t, f.st, c, target)
			cancelled := mustAdvanceContinuationSwitch(t, f.st, c, continuationFailed, "")
			f.m = cancelled.Manifest
			f.draft.ID, f.draft.TargetSegmentID = "h2", "s3"
			f.draft.Request.TurnID, f.draft.Request.Text = "next-turn", "explicit new request"
			appendContinuationNativeRows(t, f.binding.NativePath,
				continuationPiTestEntry("u2", "a1", continuationPiTestMessage("user", "post-cancel question")),
				continuationPiTestEntry("a2", "u2", continuationPiTestMessage("assistant", "post-cancel answer")))
			nativeBefore, err := os.ReadFile(f.binding.NativePath)
			if err != nil {
				t.Fatal(err)
			}
			next, source, err := f.prepare(settledContinuationSource(7))
			if err != nil {
				t.Fatalf("fresh preparation after bound unsent cancellation: %v", err)
			}
			if next.Manifest.ActiveSegmentID != "s1" || next.Manifest.PendingHandoffID != "h2" ||
				len(next.Manifest.Segments) != 2 || !reflect.DeepEqual(next.Manifest.Segments[1], target) || next.Manifest.Segments[0].LastTurn != "u2" ||
				next.Handoff.Request.Text != f.draft.Request.Text || !strings.Contains(next.Handoff.History, "post-cancel answer") ||
				strings.Contains(next.Handoff.History, "old unsent request") || strings.Contains(next.Handoff.History, "abandoned native content") {
				t.Fatalf("new handoff lost source history or reused cancelled data: %+v", next)
			}
			freshTarget := target
			freshTarget.ID, freshTarget.HandoffID = "s3", "h2"
			freshTarget.Binding.NativeSessionID = "fresh-pi"
			freshTarget.Binding.NativePath = filepath.Join(t.TempDir(), "fresh.jsonl")
			bound, err := f.st.bindContinuationSwitch(ctx, next.token(), freshTarget, func() error { return f.st.checkContinuationSource(ctx, source, next.Manifest) })
			if err != nil || f.st.checkContinuationSource(ctx, source, bound.Manifest) != nil || len(bound.Manifest.Segments) != 3 || !reflect.DeepEqual(bound.Manifest.Segments[1], target) {
				t.Fatalf("new target could not bind without disturbing the abandoned segment: %v", err)
			}
			old, err := f.st.readSessionHandoff(f.m.SessionID, cancelled.Handoff.ID)
			if err != nil || !reflect.DeepEqual(old, cancelled.Handoff) {
				t.Fatalf("cancelled handoff changed: %v", err)
			}
			abandoned, err := os.ReadFile(target.Binding.NativePath)
			if (hasFile && (err != nil || string(abandoned) != abandonedNative)) || (!hasFile && !errors.Is(err, os.ErrNotExist)) {
				t.Fatalf("abandoned target file changed: %q, %v", abandoned, err)
			}
			if after, err := os.ReadFile(f.binding.NativePath); err != nil || !bytes.Equal(after, nativeBefore) {
				t.Fatalf("source transcript changed: %v", err)
			}
		})
	}
}

func TestSessionContinuationPiPrepareRejectsUnprovenUnsentTarget(t *testing.T) {
	for _, evidence := range []string{"no handoff", "projection exists"} {
		t.Run(evidence, func(t *testing.T) {
			ctx := context.Background()
			f := newContinuationPiPrepareFixture(t, nil)
			c, _, err := f.prepare(settledContinuationSource(7))
			if err != nil {
				t.Fatal(err)
			}
			target := continuationSegment{ID: c.Handoff.TargetSegmentID, HandoffID: c.Handoff.ID,
				Binding: continuationNativeBinding{Driver: c.Handoff.Target.Driver, Profile: c.Handoff.Target.Profile,
					Cwd: c.Handoff.Target.Cwd, NativeSessionID: "abandoned", NativePath: filepath.Join(t.TempDir(), "target.jsonl")}}
			if err := os.WriteFile(target.Binding.NativePath, []byte("{}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			c = mustBindContinuationSwitch(t, f.st, c, target)
			f.m = mustAdvanceContinuationSwitch(t, f.st, c, continuationFailed, "").Manifest
			switch evidence {
			case "no handoff":
				f.m.Segments[1].HandoffID = ""
				f.m, err = f.st.saveSessionContinuation(f.m)
			case "projection exists":
				root, openErr := f.st.continuationRoot(false)
				if openErr != nil {
					t.Fatal(openErr)
				}
				defer root.Close()
				path := continuationProjectionPath(f.m.SessionID, target.ID)
				if err := root.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				err = root.WriteFile(path, []byte("projection evidence\n"), 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
			f.draft.ID, f.draft.TargetSegmentID = "h2", "s3"
			appendContinuationNativeRows(t, f.binding.NativePath,
				continuationPiTestEntry("u2", "a1", continuationPiTestMessage("user", "still not synchronized")))
			journal := continuationPiJournalBytes(t, f.st, f.m)
			if _, _, err := f.st.syncContinuationPi(ctx, f.m.SessionID, f.m.Revision, f.lease); !errors.Is(err, errContinuationConflict) {
				t.Fatalf("source synchronization skipped contradictory target metadata: %v", err)
			}
			if _, _, err := f.prepare(settledContinuationSource(7)); !errors.Is(err, errContinuationConflict) {
				t.Fatalf("preparation skipped contradictory target metadata: %v", err)
			}
			m, err := f.st.readSessionContinuation(f.m.SessionID)
			if err != nil || !reflect.DeepEqual(m, f.m) || !bytes.Equal(continuationPiJournalBytes(t, f.st, m), journal) {
				t.Fatalf("rejected preparation changed source metadata or journal: %v", err)
			}
			if _, err := f.st.readSessionHandoff(f.m.SessionID, f.draft.ID); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("rejected preparation wrote a fresh handoff: %v", err)
			}
		})
	}
}

func TestSessionContinuationPiPrepareRechecksUnsentTarget(t *testing.T) {
	for _, evidence := range []string{"missing handoff", "new projection"} {
		t.Run(evidence, func(t *testing.T) {
			f := newContinuationPiPrepareFixture(t, nil)
			c, _, err := f.prepare(settledContinuationSource(7))
			if err != nil {
				t.Fatal(err)
			}
			target := continuationSegment{ID: c.Handoff.TargetSegmentID, HandoffID: c.Handoff.ID,
				Binding: continuationNativeBinding{Driver: c.Handoff.Target.Driver, Profile: c.Handoff.Target.Profile,
					Cwd: c.Handoff.Target.Cwd, NativeSessionID: "abandoned", NativePath: filepath.Join(t.TempDir(), "target.jsonl")}}
			c = mustBindContinuationSwitch(t, f.st, c, target)
			f.m = mustAdvanceContinuationSwitch(t, f.st, c, continuationFailed, "").Manifest
			f.draft.ID, f.draft.TargetSegmentID = "h2", "s3"
			root, err := f.st.continuationRoot(false)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			mutated := false
			inspect := func(ctx context.Context) (continuationSourceState, error) {
				if f.st.continuationMu.TryLock() {
					f.st.continuationMu.Unlock()
				} else if !mutated {
					mutated = true
					if evidence == "missing handoff" {
						if err := root.Remove(filepath.Join(f.m.SessionID, "handoffs", target.HandoffID+".json")); err != nil {
							return continuationSourceState{}, err
						}
					} else {
						path := continuationProjectionPath(f.m.SessionID, target.ID)
						if err := root.MkdirAll(filepath.Dir(path), 0o700); err != nil {
							return continuationSourceState{}, err
						}
						if err := root.WriteFile(path, []byte("unexpected projection\n"), 0o600); err != nil {
							return continuationSourceState{}, err
						}
					}
				}
				return settledContinuationSource(7)(ctx)
			}
			_, _, err = f.prepare(inspect)
			if !mutated {
				t.Fatalf("fixture did not invalidate the captured evidence: %v", err)
			}
			if _, readErr := f.st.readSessionHandoff(f.m.SessionID, f.draft.ID); !errors.Is(readErr, os.ErrNotExist) {
				t.Fatalf("wrote a new handoff after losing cancellation evidence: preparation %v, read %v", err, readErr)
			}
			if !errors.Is(err, errContinuationSourceChanged) {
				t.Fatalf("preparation did not reject changed cancellation evidence: %v", err)
			}
			m, err := f.st.readSessionContinuation(f.m.SessionID)
			if err != nil || !reflect.DeepEqual(f.m, m) {
				t.Fatalf("rejected switch changed the manifest: %v", err)
			}
		})
	}
}

func TestSessionContinuationPiPrepareKeepsUnprovenBackgroundBlocked(t *testing.T) {
	f := newContinuationPiPrepareFixture(t, nil)
	_, _, err := f.prepare(f.input.inspect)
	if !errors.Is(err, errContinuationSourceBusy) || f.reads.Load() != 1 {
		t.Fatalf("get_state became background proof: %v", err)
	}
	m, _ := f.st.readSessionContinuation(f.m.SessionID)
	if m.Revision != f.m.Revision || m.PendingHandoffID != "" {
		t.Fatal("blocked source published a transaction")
	}
	if _, err := f.st.readSessionHandoff(f.m.SessionID, f.draft.ID); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("blocked source persisted handoff")
	}
}
