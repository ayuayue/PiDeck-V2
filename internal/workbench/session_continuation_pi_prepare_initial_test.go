//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func newContinuationPiInitialPrepareFixture(t *testing.T, native func(map[string]any), entries ...map[string]any) *continuationPiPrepareFixture {
	t.Helper()
	st, binding, _ := continuationPiImportFixture(t, entries...)
	lease := continuationPiImportLease(t, st, "logical", binding)
	return continuationPiPrepareWireFixture(t, st, sessionContinuation{SessionID: "logical", Workspace: binding.Cwd}, binding, lease, native)
}

func (f *continuationPiPrepareFixture) prepareInitial(inspect func(context.Context) (continuationSourceState, error)) (continuationSwitch, continuationSourceFiles, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return f.st.prepareInitialContinuationPiSwitch(ctx, f.draft, f.binding, f.input, f.lease, continuationContextBudget{}, inspect)
}

func TestSessionContinuationPiInitialPrepareImportsThenPrepares(t *testing.T) {
	for _, mode := range []string{"plain", "edited-context", "empty"} {
		t.Run(mode, func(t *testing.T) {
			var entries []map[string]any
			if mode == "empty" {
				entries = []map[string]any{continuationPiContextRecord("label", "label", "", map[string]any{})}
			}
			f := newContinuationPiInitialPrepareFixture(t, nil, entries...)
			if mode == "edited-context" {
				appendContinuationNativeRows(t, f.binding.NativePath,
					continuationPiContextRecord("compaction", "c1", "a1", map[string]any{"summary": "checkpoint", "firstKeptEntryId": "u1"}),
					continuationPiContextRecord("context_edit", "e1", "c1", map[string]any{"targetId": "u1", "replacement": map[string]any{"content": "edited native task"}}),
					continuationPiContextRecord("custom_message", "h1", "e1", map[string]any{"customType": "note", "content": "hidden model context", "display": false}))
			}
			before, _ := os.ReadFile(f.binding.NativePath)
			c, source, err := f.prepareInitial(settledContinuationSource(7))
			if err != nil {
				t.Fatal(err)
			}
			if c.Manifest.SessionID != "logical" || c.Manifest.Revision != 2 || c.Manifest.PendingHandoffID != "h1" ||
				c.Manifest.ActiveSegmentID != "s1" || len(c.Manifest.Segments) != 1 || c.Handoff.Phase != continuationPrepared ||
				!reflect.DeepEqual(c.Handoff.Request, f.draft.Request) || source.revision != 1 || f.reads.Load() != 6 ||
				!reflect.DeepEqual(c.Manifest.Segments[0].Aliases, []string{f.binding.NativeSessionID}) {
				t.Fatalf("first switch lost identity, request or import: %+v", c)
			}
			if err := source.check(context.Background(), c.Manifest); err != nil {
				t.Fatal(err)
			}
			reopened := &store{dir: f.st.dir}
			history, err := reopened.readContinuationHistory(context.Background(), c.Manifest)
			want := 1
			if mode == "edited-context" {
				want = 2 // Full display includes the original compaction note.
			} else if mode == "empty" {
				want = 0
			}
			if err != nil || len(history) != want || (want > 0 && (history[0].Prompt != "原始任务" || history[0].Final != "原生回复")) {
				t.Fatalf("ordinary reopen lost original history: rows=%d err=%v", len(history), err)
			}
			if mode == "edited-context" && (!strings.Contains(c.Handoff.History, "edited native task") ||
				!strings.Contains(c.Handoff.History, "hidden model context") || strings.Contains(c.Handoff.History, "原始任务")) {
				t.Fatal("first switch ignored edited native context")
			}
			saved, err := reopened.readSessionHandoff("logical", "h1")
			if err != nil || !reflect.DeepEqual(saved, c.Handoff) {
				t.Fatalf("first handoff was not durable: %v", err)
			}
			after, _ := os.ReadFile(f.binding.NativePath)
			if !bytes.Equal(before, after) {
				t.Fatal("first preparation changed native session")
			}
			if err := f.wire.client.write(map[string]any{"type": "prompt"}); !errors.Is(err, errContinuationSourceBusy) {
				t.Fatal("first preparation released input")
			}
			if _, err := reopened.acquireContinuationWriter(context.Background(), "logical", []continuationNativeBinding{f.binding}); !errors.Is(err, errContinuationLeaseBusy) {
				t.Fatalf("first preparation released writer: %v", err)
			}
			journal := continuationPiJournalBytes(t, f.st, c.Manifest)
			if _, _, err := f.prepareInitial(settledContinuationSource(7)); !errors.Is(err, errContinuationConflict) ||
				!bytes.Equal(journal, continuationPiJournalBytes(t, f.st, c.Manifest)) {
				t.Fatalf("first-switch replay overwrote imported history: %v", err)
			}
			assertContinuationPiStagingEmpty(t, f.st)
		})
	}
}

func TestSessionContinuationPiInitialPrepareFreezesBeforeAdoption(t *testing.T) {
	f := newContinuationPiInitialPrepareFixture(t, nil)
	calls := 0
	inspect := func(ctx context.Context) (continuationSourceState, error) {
		calls++
		if calls == 1 {
			f.draft.Request.Images[0].Data[0] = 9
			f.draft.Request.Images[0].Name = "changed.png"
		}
		return settledContinuationSource(7)(ctx)
	}
	c, _, err := f.prepareInitial(inspect)
	if err != nil || c.Handoff.Request.Images[0].Name != "original.png" || !bytes.Equal(c.Handoff.Request.Images[0].Data, []byte{0, 1, 2}) {
		t.Fatalf("adoption yielded before freezing attachments: %v", err)
	}
}
