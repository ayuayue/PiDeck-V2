//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestSessionContinuationRetainedSnapshotAllowsSourceAppend(t *testing.T) {
	st, binding, raw := continuationPiImportFixture(t)
	lease := continuationPiImportLease(t, st, "logical", binding)
	m, strict, err := st.adoptContinuationPi(context.Background(), "logical", "s1", binding, lease)
	if err != nil {
		t.Fatal(err)
	}
	proof := &continuationRetainedSource{sessionID: m.SessionID, segmentID: "s1", generation: 7, binding: binding}
	draft := continuationHandoff{Version: sessionContinuationVersion, SessionID: m.SessionID, ID: "h1",
		SourceSegmentID: "s1", TargetSegmentID: "s2", Generation: 7, Phase: continuationPrepared,
		Target:  continuationBackendSelection{Driver: codexNativeID, Profile: "target-home", Cwd: binding.Cwd},
		Request: continuationRequest{TurnID: "next", Text: "continue"}}
	c, source, err := st.prepareRetainedContinuation(context.Background(), m.Revision, draft, lease, proof, continuationContextBudget{})
	if err != nil {
		t.Fatal(err)
	}
	state, err := proof.inspect(context.Background())
	if err != nil || state.BackgroundKnown || state.check(7) != nil {
		t.Fatalf("retention fabricated background evidence or rejected its owner: %+v %v", state, err)
	}
	state.retained = nil
	if !errors.Is(state.check(7), errContinuationSourceBusy) {
		t.Fatal("unowned unknown background was accepted")
	}
	if err := os.WriteFile(binding.NativePath, append(raw, []byte("{}\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	if err := strict.check(context.Background(), m); !errors.Is(err, errContinuationSourceChanged) {
		t.Fatal("strict source no longer detects append", err)
	}
	if err := source.check(context.Background(), c.Manifest); err != nil {
		t.Fatal("retained append rejected", err)
	}
	if _, err := st.appendContinuationTurn(m.SessionID, "s1", turn{ID: "late", Prompt: "late source", Final: "owned by source", Status: chat.Completed}); err != nil {
		t.Fatal(err)
	}
	saved, err := st.readSessionHandoff(m.SessionID, c.Handoff.ID)
	if err != nil || saved.History != c.Handoff.History || saved.Request.Text != "continue" {
		t.Fatal("late result changed frozen request", err)
	}
	changed := c.Manifest
	changed.Segments = append([]continuationSegment(nil), changed.Segments...)
	changed.Segments[0].Binding.NativeSessionID = "replacement"
	if source.check(context.Background(), changed) == nil {
		t.Fatal("replaced native binding accepted")
	}
	proof.retired.Store(true)
	if source.check(context.Background(), c.Manifest) == nil {
		t.Fatal("retired owner accepted")
	}
}

func TestSessionContinuationRetainedInitialProjectionDoesNotRaceNativeAppend(t *testing.T) {
	st, binding, raw := continuationPiImportFixture(t)
	lease := continuationPiImportLease(t, st, "logical", binding)
	proof := &continuationRetainedSource{sessionID: "logical", segmentID: "s1", generation: 7, binding: binding}
	snapshot := []turn{{ID: "display-before-switch", Prompt: "committed application request", Final: "committed application answer", Status: chat.Completed}}
	checks := 0
	check := func() error {
		checks++
		if checks == 2 {
			return os.WriteFile(binding.NativePath, append(raw, []byte("{}\n")...), 0600)
		}
		return proof.check(7)
	}
	m, source, err := st.adoptContinuationPiProjection(context.Background(), "logical", "s1", binding, lease, check, proof, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if checks < 2 || source.check(context.Background(), m) != nil {
		t.Fatal("retained adoption rejected a native append or skipped its publication check")
	}
	history, err := st.readContinuationHistory(context.Background(), m)
	if err != nil || len(history) != 1 || history[0].Prompt != snapshot[0].Prompt || history[0].Final != snapshot[0].Final {
		t.Fatalf("native tail replaced or duplicated the committed snapshot: %+v, %v", history, err)
	}
}

func TestSessionContinuationRetainedRejectsWrongOwner(t *testing.T) {
	st, binding, _ := continuationPiImportFixture(t)
	lease := continuationPiImportLease(t, st, "logical", binding)
	m, _, err := st.adoptContinuationPi(context.Background(), "logical", "s1", binding, lease)
	if err != nil {
		t.Fatal(err)
	}
	proof := &continuationRetainedSource{sessionID: m.SessionID, segmentID: "s1", generation: 7, binding: binding}
	for _, generation := range []uint64{0, 6, 8} {
		if proof.check(generation) == nil {
			t.Fatal("stale generation accepted")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := proof.inspect(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	draft := continuationHandoff{SessionID: "different", SourceSegmentID: "s1", Generation: 7,
		Target: continuationBackendSelection{Driver: codexNativeID}}
	if _, _, err := st.prepareRetainedContinuation(context.Background(), m.Revision, draft, lease, proof, continuationContextBudget{}); err == nil {
		t.Fatal("foreign logical owner accepted")
	}
}
