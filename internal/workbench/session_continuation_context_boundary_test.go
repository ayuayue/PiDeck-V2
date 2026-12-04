//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/ui/chat"

	"example.com/pideck/internal/remotewire"
)

func TestSessionContinuationContextBoundaryIsInclusiveAndDoesNotReviveEarlierSegments(t *testing.T) {
	st, m, draft := continuationContextFixture(t,
		turn{ID: "old", Prompt: "FORGOTTEN", Status: chat.Completed},
		turn{ID: "boundary", Prompt: "NEW TASK", Status: chat.Completed},
	)
	m.Segments = append(m.Segments, continuationSegment{ID: "s2", Binding: continuationNativeBinding{
		Driver: "codex-native", Profile: "codex-profile", Cwd: m.Workspace, NativeSessionID: "native-c1",
	}})
	m.ActiveSegmentID = "s2"
	if _, err := st.appendContinuationTurn(m.SessionID, "s2", turn{ID: "old", Prompt: "LATEST", Status: chat.Completed}); err != nil {
		t.Fatal(err)
	}
	m.ContextBoundary = &continuationTurnRef{SegmentID: "s1", TurnID: "boundary"}
	var err error
	m, err = st.saveSessionContinuation(m)
	if err != nil {
		t.Fatal(err)
	}
	draft.SourceSegmentID, draft.TargetSegmentID = "s2", "s3"
	draft.Target.Driver = "pi"
	h, err := st.buildSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
	if err != nil {
		t.Fatal(err)
	}
	items := decodeContinuationContext(t, h.History)
	if strings.Contains(h.History, "FORGOTTEN") || len(items) != 2 || items[0].User != "NEW TASK" || items[1].Driver != "codex-native" ||
		items[1].User != "LATEST" || len(h.Omitted) != 0 || items[1].Source.SegmentID != "s2" {
		t.Fatalf("boundary/segment identity not respected: %+v", items)
	}
	// A recorded boundary must never silently fall back to the oldest turn.
	m.ContextBoundary.TurnID = "absent"
	m, err = st.saveSessionContinuation(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.buildSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{}); err == nil {
		t.Fatal("missing context boundary revived pre-boundary history")
	}
}

func TestSessionContinuationContextRejectsInvalidSourcesAndDrafts(t *testing.T) {
	m := continuationFixture("context-session")
	draft := handoffFixture(m.SessionID)
	draft.History, draft.HistoryBytes, draft.Sources = "", 0, nil
	ref := continuationTurnRef{SegmentID: "s1", TurnID: "t1", NativeTurnID: "native-1"}
	valid := turn{ID: "logical-t1", continuationSource: &ref, Prompt: "valid", Status: chat.Completed}
	cases := []struct {
		name   string
		change func(*sessionContinuation, *[]turn, *continuationHandoff)
	}{
		{"missing provenance", func(_ *sessionContinuation, ts *[]turn, _ *continuationHandoff) { (*ts)[0].continuationSource = nil }},
		{"unknown segment", func(_ *sessionContinuation, ts *[]turn, _ *continuationHandoff) {
			(*ts)[0].continuationSource = &continuationTurnRef{SegmentID: "absent", TurnID: "t1"}
		}},
		{"running turn", func(_ *sessionContinuation, ts *[]turn, _ *continuationHandoff) { (*ts)[0].Status = chat.Running }},
		{"duplicate source", func(_ *sessionContinuation, ts *[]turn, _ *continuationHandoff) { *ts = append(*ts, (*ts)[0]) }},
		{"boundary native mismatch", func(m *sessionContinuation, _ *[]turn, _ *continuationHandoff) {
			m.ContextBoundary = &continuationTurnRef{SegmentID: "s1", TurnID: "t1", NativeTurnID: "different"}
		}},
		{"invalid utf8", func(_ *sessionContinuation, ts *[]turn, _ *continuationHandoff) {
			(*ts)[0].Prompt = string([]byte{255})
		}},
		{"not fresh", func(_ *sessionContinuation, _ *[]turn, h *continuationHandoff) { h.Revision = 1 }},
		{"old payload", func(_ *sessionContinuation, _ *[]turn, h *continuationHandoff) { h.History = "already prepared" }},
		{"wrong phase", func(_ *sessionContinuation, _ *[]turn, h *continuationHandoff) { h.Phase = continuationDeliveryUnknown }},
		{"wrong session", func(_ *sessionContinuation, _ *[]turn, h *continuationHandoff) { h.SessionID = "other" }},
		{"wrong source", func(_ *sessionContinuation, _ *[]turn, h *continuationHandoff) { h.SourceSegmentID = "s0" }},
		{"reuse target", func(_ *sessionContinuation, _ *[]turn, h *continuationHandoff) { h.TargetSegmentID = "s1" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			localM, localDraft, history := m, draft, []turn{valid}
			tc.change(&localM, &history, &localDraft)
			if _, err := buildContinuationContext(context.Background(), localM, history, localDraft, continuationContextBudget{}); err == nil {
				t.Fatal("invalid context or draft accepted")
			}
		})
	}
}

func TestSessionContinuationContextRejectsStaleRevisionAndCancellation(t *testing.T) {
	st, m, draft := continuationContextFixture(t, turn{ID: "t1", Prompt: "saved", Status: chat.Completed})
	if _, err := st.buildSessionHandoff(context.Background(), m.SessionID, m.Revision+1, draft, continuationContextBudget{}); !errors.Is(err, errContinuationConflict) {
		t.Fatalf("stale revision = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := st.buildSessionHandoff(ctx, m.SessionID, m.Revision, draft, continuationContextBudget{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled read = %v", err)
	}
	if _, err := buildContinuationContext(ctx, m, nil, draft, continuationContextBudget{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled empty context = %v", err)
	}
}

func TestSessionContinuationContextEmptyAndSystemOnlyHistory(t *testing.T) {
	for _, systemOnly := range []bool{false, true} {
		var turns []turn
		if systemOnly {
			turns = []turn{{ID: "system", Prompt: "PRIVATE SYSTEM PROMPT", System: true, Status: chat.Completed}}
		}
		st, m, draft := continuationContextFixture(t, turns...)
		h, err := st.buildSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
		if err != nil {
			t.Fatal(err)
		}
		if len(decodeContinuationContext(t, h.History)) != 0 || len(h.Sources) != 0 || len(h.Omitted) != len(turns) || strings.Contains(h.History, "PRIVATE SYSTEM PROMPT") {
			t.Fatalf("invented dialogue or leaked system history: %s", h.History)
		}
	}
}

func TestSessionContinuationContextDoesNotMutateProjectionAndHashesActualInputs(t *testing.T) {
	st, m, draft := continuationContextFixture(t, turn{ID: "t1", Prompt: strings.Repeat("long saved history", 1000), Status: chat.Completed})
	before, err := st.readContinuationHistory(context.Background(), m)
	if err != nil {
		t.Fatal(err)
	}
	first, err := st.buildSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
	if err != nil {
		t.Fatal(err)
	}
	draft.Request.Text += " changed request"
	second, err := st.buildSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
	if err != nil {
		t.Fatal(err)
	}
	if second.HistoryHash != first.HistoryHash || second.PromptHash == first.PromptHash || first.HistoryHash != continuationContentHash([]byte(first.History)) {
		t.Fatal("hashes do not distinguish history from the exact new request")
	}
	draft.Request.Images = append(draft.Request.Images, remotewire.Image{Data: []byte{1}})
	withImage, err := st.buildSessionHandoff(context.Background(), m.SessionID, m.Revision, draft, continuationContextBudget{})
	if err != nil || withImage.HistoryHash != second.HistoryHash || withImage.PromptHash == second.PromptHash {
		t.Fatalf("attachment missing from prompt fingerprint: %v", err)
	}
	after, err := st.readContinuationHistory(context.Background(), m)
	if err != nil || !reflect.DeepEqual(before, after) || len(after[0].Prompt) != len(strings.Repeat("long saved history", 1000)) {
		t.Fatal("context excerpts changed persisted display history")
	}
}
