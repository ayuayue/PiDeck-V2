//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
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
