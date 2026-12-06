//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/nsgo-dev/nsgo/ui/chat"

	"example.com/pideck/internal/remotewire"
)

// Native-aware runtime entry: display journals remain unchanged. Source input
// reservations and writer leases are still required by the transaction owner.
// buildSessionHandoff is the projection-only builder, not sufficient for pi
// sources whose native model context may have been compacted or edited.
func (st *store) buildNativeSessionHandoff(ctx context.Context, sessionID string, revision uint64, draft continuationHandoff, budget continuationContextBudget) (continuationHandoff, continuationSourceFiles, error) {
	var empty continuationSourceFiles
	m, err := st.readSessionContinuation(sessionID)
	if err != nil {
		return draft, empty, err
	}
	if m.Revision != revision || draft.SessionID != sessionID {
		return draft, empty, errContinuationConflict
	}
	root, err := st.continuationRoot(false)
	if err != nil {
		return draft, empty, err
	}
	defer root.Close()
	source, err := captureContinuationSource(ctx, m, root)
	if err != nil {
		return draft, empty, err
	}
	history, err := st.readContinuationHistory(ctx, m)
	if err != nil {
		return draft, empty, err
	}
	// Validate the application's inclusive boundary against the full journal
	// before pi's own context projection removes any earlier messages.
	eligible, err := continuationContextSources(ctx, m, history)
	if err != nil {
		return draft, empty, err
	}
	allowed := map[continuationTurnRef]bool{}
	for _, t := range eligible {
		allowed[continuationTurnRef{SegmentID: t.continuationSource.SegmentID, TurnID: t.continuationSource.TurnID}] = true
	}
	ranks := map[string]int{}
	for i, segment := range m.Segments {
		ranks[segment.ID] = i
	}
	var contextTurns []turn
	items := map[continuationTurnRef]continuationContextTurn{}
	active := false
	for i, segment := range m.Segments {
		if active {
			break
		}
		if source.files[i].path == "" {
			continue
		}
		active = segment.ID == m.ActiveSegmentID
		var saved []turn
		for _, t := range history {
			if t.continuationSource.SegmentID == segment.ID {
				saved = append(saved, t)
			}
		}
		if segment.Binding.Driver != "pi" {
			for _, t := range saved {
				if allowed[continuationTurnRef{SegmentID: segment.ID, TurnID: t.continuationSource.TurnID}] {
					contextTurns = append(contextTurns, t)
				}
			}
			continue
		}
		var handoff *continuationHandoff
		if segment.HandoffID != "" {
			h, err := st.readSessionHandoff(sessionID, segment.HandoffID)
			if err != nil {
				return draft, empty, err
			}
			if h.TargetSegmentID != segment.ID || h.Phase != continuationCompleted {
				return draft, empty, errContinuationConflict
			}
			handoff = &h
		}
		projected, err := reconcileContinuationPiContext(ctx, segment, saved, m.ContextBoundary, handoff)
		if err != nil {
			return draft, empty, fmt.Errorf("pi context segment %s: %w", segment.ID, err)
		}
		// Native entries are correlated to the original request or checkpoint.
		// A logical boundary is applied in original branch order, not in the
		// reordered [summary, retained messages] model-context order.
		for _, entry := range projected {
			if m.ContextBoundary != nil && (ranks[segment.ID] < ranks[m.ContextBoundary.SegmentID] || !entry.allowedByBoundary) {
				continue
			}
			t, item := continuationPiHandoffItem(m, segment, entry.continuationPiContextEntry)
			contextTurns = append(contextTurns, t)
			items[*t.continuationSource] = item
		}
	}
	// The boundary was checked on the complete journal above. Native context
	// may intentionally omit the boundary request; do not fall back to it.
	contextManifest := m
	contextManifest.ContextBoundary = nil
	result, err := buildContinuationContextItems(ctx, contextManifest, contextTurns, draft, budget, m.ContextBoundary, func(t turn) continuationContextTurn {
		if item, ok := items[*t.continuationSource]; ok {
			return item
		}
		return excerptContinuationTurn(m, t)
	})
	if err != nil {
		return draft, empty, err
	}
	if err := source.checkWithRoot(ctx, m, root); err != nil {
		return draft, empty, err
	}
	current, err := st.readSessionContinuation(sessionID)
	if err != nil {
		return draft, empty, err
	}
	if current.Revision != revision {
		return draft, empty, errContinuationConflict
	}
	return result, source, nil
}

type continuationPiReconciledEntry struct {
	continuationPiContextEntry
	allowedByBoundary bool
}

// Original messages and already committed display notes must still match.
// Newly appended context notes can contribute model context without replacing
// an older journal snapshot; full message changes still require synchronization.
func reconcileContinuationPiContext(ctx context.Context, segment continuationSegment, saved []turn, boundary *continuationTurnRef, handoff *continuationHandoff) ([]continuationPiReconciledEntry, error) {
	branch, before, err := readContinuationPiBranch(ctx, segment.Binding)
	if err != nil {
		return nil, err
	}
	fullDisplay, err := continuationPiDisplayHistory(ctx, branch)
	if err != nil {
		return nil, err
	}
	if handoff != nil {
		fullDisplay, err = continuationPiHandoffTurns(*handoff, fullDisplay)
		if err != nil {
			return nil, err
		}
	}
	savedIDs := make(map[string]bool, len(saved))
	for _, t := range saved {
		if t.continuationSource == nil {
			return nil, errors.New("pi display journal has no native provenance")
		}
		savedIDs[t.continuationSource.TurnID] = true
	}
	var full []turn
	for _, t := range fullDisplay {
		if !t.System || savedIDs[t.ID] {
			full = append(full, t)
		}
	}
	if len(full) != len(saved) {
		return nil, errors.New("pi native messages differ from the committed display journal; refresh required")
	}
	for i, t := range full {
		view := saved[i]
		if view.continuationSource == nil || view.continuationSource.TurnID != t.ID {
			return nil, errors.New("pi native request identity differs from the display journal")
		}
		view.ID = t.ID
		a, _ := json.Marshal(snapshotContinuationTurn(t))
		b, err := json.Marshal(snapshotContinuationTurn(view))
		if err != nil || !slices.Equal(a, b) {
			return nil, errors.New("pi native content differs from the committed display journal; refresh required")
		}
	}
	projected, err := projectContinuationPiContext(ctx, branch)
	if err != nil {
		return nil, err
	}
	if err := checkContinuationPiFile(ctx, segment.Binding.NativePath, before); err != nil {
		return nil, err
	}
	indices := map[string]int{}
	for i, entry := range branch {
		indices[entry.ID] = i
	}
	first := -1
	if boundary != nil && boundary.SegmentID == segment.ID {
		var ok bool
		boundaryID := boundary.TurnID
		if handoff != nil && boundaryID == handoff.Request.TurnID {
			boundaryID = handoff.NativeTurnID
		}
		first, ok = indices[boundaryID]
		if !ok {
			return nil, errors.New("pi logical context boundary has no native entry")
		}
	}
	result := make([]continuationPiReconciledEntry, 0, len(projected))
	for _, entry := range projected {
		allowed := first < 0 || indices[entry.SourceID] >= first
		// Summaries can quote text before a logical fresh-context boundary.
		// Without coverage metadata, omit them rather than reintroduce it.
		if first >= 0 && (entry.Message.Role == "compactionSummary" || entry.Message.Role == "branchSummary") {
			allowed = false
		}
		result = append(result, continuationPiReconciledEntry{continuationPiContextEntry: entry, allowedByBoundary: allowed})
	}
	return result, nil
}

func continuationPiHandoffItem(m sessionContinuation, segment continuationSegment, entry continuationPiContextEntry) (turn, continuationContextTurn) {
	message := entry.Message
	ref := continuationTurnRef{SegmentID: segment.ID, TurnID: entry.SourceID, NativeTurnID: entry.SourceID}
	t := turn{ID: entry.SourceID, continuationSource: &ref, Status: chat.Completed}
	switch message.Role {
	case "user":
		t.Prompt = message.text()
	case "assistant":
		t.Final = message.text()
		if message.StopReason == "error" {
			t.Status = chat.Failed
		} else if message.StopReason == "aborted" {
			t.Status = chat.Cancelled
		}
	case "toolResult":
		status := chat.Completed
		if message.IsError {
			status = chat.Failed
		}
		t.Steps = []turnStep{{Tools: []toolRun{{Name: message.ToolName, Status: status, IsError: message.IsError, Output: message.text()}}}}
	}
	for _, block := range message.blocks() {
		if block.Type == "image" {
			t.Images = append(t.Images, remotewire.Image{Name: "historical native image"})
		}
	}
	item := excerptContinuationTurn(m, t)
	item.NativeRole = message.Role
	if message.Role == "user" || (message.Role == "assistant" && len(message.toolCalls()) > 0) {
		item.Outcome = "context_only"
	}
	switch message.Role {
	case "compactionSummary", "branchSummary", "custom":
		text := message.Summary
		if message.Role == "custom" {
			text = message.text()
		}
		item.Context, item.Excerpted = continuationExcerpt(text, 3500)
		item.Outcome, item.ContextFrom, item.CustomType = "context_only", message.BranchSummaryFrm, message.CustomType
	}
	return t, item
}
