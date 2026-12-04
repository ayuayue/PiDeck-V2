//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"

	"example.com/pideck/internal/remotewire"
)

const continuationHistoryBudget = 16 << 10

// PromptBytes is an optional adapter-supplied byte capacity, not a token count.
// ReservedBytes accounts for target instructions, workspace and attachments;
// a sender must validate those estimates against the actual target capability.
type continuationContextBudget struct {
	HistoryBytes  int
	PromptBytes   int
	ReservedBytes int
}

// buildSessionHandoff only reads committed projections; runtime pi sources must
// use buildNativeSessionHandoff to honor native compaction and context edits.
// The owner must recheck the manifest revision before persisting or sending.
func (s *store) buildSessionHandoff(ctx context.Context, sessionID string, revision uint64, draft continuationHandoff, budget continuationContextBudget) (continuationHandoff, error) {
	if err := ctx.Err(); err != nil {
		return draft, err
	}
	m, err := s.readSessionContinuation(sessionID)
	if err != nil {
		return draft, err
	}
	if m.Revision != revision || draft.SessionID != sessionID {
		return draft, errContinuationConflict
	}
	history, err := s.readContinuationHistory(ctx, m)
	if err != nil {
		return draft, err
	}
	result, err := buildContinuationContext(ctx, m, history, draft, budget)
	if err != nil {
		return draft, err
	}
	current, err := s.readSessionContinuation(sessionID)
	if err != nil {
		return draft, err
	}
	if current.Revision != revision {
		return draft, errContinuationConflict
	}
	return result, nil
}

func buildContinuationContext(ctx context.Context, m sessionContinuation, history []turn, h continuationHandoff, budget continuationContextBudget) (continuationHandoff, error) {
	return buildContinuationContextItems(ctx, m, history, h, budget, m.ContextBoundary, func(t turn) continuationContextTurn {
		return excerptContinuationTurn(m, t)
	})
}

func buildContinuationContextItems(ctx context.Context, m sessionContinuation, history []turn, h continuationHandoff, budget continuationContextBudget, renderBoundary *continuationTurnRef, excerpt func(turn) continuationContextTurn) (continuationHandoff, error) {
	if err := ctx.Err(); err != nil {
		return h, err
	}
	if err := m.validate(); err != nil {
		return h, err
	}
	if h.Revision != 0 || h.Phase != continuationPrepared || h.SourceSegmentID != m.ActiveSegmentID || h.SessionID != m.SessionID ||
		h.History != "" || h.HistoryHash != "" || h.PromptHash != "" || len(h.Sources)+len(h.Omitted) != 0 || h.NativeTurnID != "" {
		return h, errors.New("handoff context requires a fresh prepared draft for the active segment")
	}
	for _, segment := range m.Segments {
		if segment.ID == h.TargetSegmentID {
			return h, errors.New("handoff target must be a new native segment")
		}
	}
	if budget.HistoryBytes < 0 || budget.PromptBytes < 0 || budget.ReservedBytes < 0 {
		return h, errors.New("invalid handoff context capacity")
	}
	h.BudgetBytes = continuationHistoryBudget
	if budget.HistoryBytes > 0 {
		h.BudgetBytes = min(h.BudgetBytes, budget.HistoryBytes)
	}
	h.HistoryBytes = 0
	if err := h.validate(); err != nil {
		return h, err
	}
	if budget.PromptBytes > 0 && (budget.ReservedBytes > budget.PromptBytes ||
		continuationEncodedBytes(h.Request.Text) > budget.PromptBytes-budget.ReservedBytes) {
		return h, errors.New("current request exceeds handoff prompt capacity")
	}
	sources, err := continuationContextSources(ctx, m, history)
	if err != nil {
		return h, err
	}
	selected := make(map[int]continuationContextTurn)
	// Keep the first task, then favor recent constraints and outcomes. Emission
	// always follows transcript order, independently of selection priority.
	order := make([]int, 0, len(sources))
	for i, source := range sources {
		if !source.System && source.Prompt != "" {
			order = append(order, i)
			break
		}
	}
	for i := len(sources) - 1; i >= 0; i-- {
		if len(order) == 0 || i != order[0] {
			order = append(order, i)
		}
	}
	fits := func() (string, bool) {
		text := renderContinuationContext(renderBoundary, selected, len(sources))
		return text, continuationEncodedBytes(text) <= h.BudgetBytes && (budget.PromptBytes == 0 ||
			continuationEncodedBytes(text+h.Request.Text) <= budget.PromptBytes-budget.ReservedBytes)
	}
	if _, ok := fits(); !ok {
		return h, errors.New("handoff capacity cannot fit context provenance and omission notice")
	}
	for _, i := range order {
		if err := ctx.Err(); err != nil {
			return h, err
		}
		if sources[i].System {
			continue
		}
		item := excerpt(sources[i])
		selected[i] = item
		if _, ok := fits(); ok {
			continue
		}
		// Retry a smaller, explicitly marked excerpt so a single long first
		// request cannot consume the entire handoff budget.
		selected[i] = shortenContinuationContext(item)
		if _, ok := fits(); !ok {
			delete(selected, i)
		}
	}
	h.History, _ = fits()
	h.HistoryBytes = len(h.History)
	h.Sources, h.Omitted = nil, nil
	for i, source := range sources {
		ref := *source.continuationSource
		if _, ok := selected[i]; !ok {
			h.Omitted = append(h.Omitted, ref)
		} else {
			h.Sources = append(h.Sources, ref)
		}
	}
	h.Request.Images = slices.Clone(h.Request.Images)
	for i := range h.Request.Images {
		h.Request.Images[i].Data = slices.Clone(h.Request.Images[i].Data)
	}
	h.HistoryHash = continuationContentHash([]byte(h.History))
	// Hash the inline handoff payload and attachments, not only the request.
	h.PromptHash, err = continuationPromptHash(h)
	if err != nil {
		return h, err
	}
	return h, h.validate()
}

func continuationPromptHash(h continuationHandoff) (string, error) {
	prompt, err := json.Marshal(struct {
		Text   string             `json:"text"`
		Images []remotewire.Image `json:"images"`
	}{Text: h.History + h.Request.Text, Images: h.Request.Images})
	if err != nil {
		return "", err
	}
	return continuationContentHash(prompt), nil
}

func continuationContextSources(ctx context.Context, m sessionContinuation, history []turn) ([]turn, error) {
	ranks := make(map[string]int, len(m.Segments))
	for i, segment := range m.Segments {
		ranks[segment.ID] = i
	}
	active := ranks[m.ActiveSegmentID]
	boundaryFound := m.ContextBoundary == nil
	lastRank := -1
	seen := make(map[continuationTurnRef]bool, len(history))
	var sources []turn
	for _, t := range history {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ref := t.continuationSource
		if ref == nil || ref.TurnID == "" {
			return nil, errors.New("handoff history lacks persisted native provenance")
		}
		rank, ok := ranks[ref.SegmentID]
		key := continuationTurnRef{SegmentID: ref.SegmentID, TurnID: ref.TurnID}
		if !ok || rank < lastRank || seen[key] || t.running() {
			return nil, errors.New("handoff history has invalid ordering, duplicate identity or an unfinished turn")
		}
		seen[key], lastRank = true, rank
		if rank > active {
			continue
		}
		if !boundaryFound {
			b := m.ContextBoundary
			if b.SegmentID != ref.SegmentID || b.TurnID != ref.TurnID {
				continue
			}
			if b.NativeTurnID != "" && b.NativeTurnID != ref.NativeTurnID {
				return nil, errors.New("handoff context boundary native identity mismatch")
			}
			boundaryFound = true
		}
		if !utf8.ValidString(t.Prompt) || !utf8.ValidString(t.Final) {
			return nil, errors.New("invalid UTF-8 in handoff history")
		}
		sources = append(sources, t)
	}
	if !boundaryFound {
		return nil, fmt.Errorf("handoff context boundary is missing: %s/%s", m.ContextBoundary.SegmentID, m.ContextBoundary.TurnID)
	}
	return sources, nil
}

func continuationEncodedBytes(text string) int {
	raw, _ := json.Marshal(text)
	return len(raw)
}
