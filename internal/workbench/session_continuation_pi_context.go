//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// SourceID always names the original entry, including after content edits.
// This is model-context data, not a replacement for the full display journal.
type continuationPiContextEntry struct {
	SourceID string
	Message  piMessage
}

// readContinuationPiContext does not publish or mutate a display projection.
// A caller must still reconcile this context with the persisted journal before
// building a handoff; it is not permission to bypass adoption's context gate.
func readContinuationPiContext(ctx context.Context, binding continuationNativeBinding) ([]continuationPiContextEntry, continuationNativeFile, error) {
	branch, before, err := readContinuationPiBranch(ctx, binding)
	if err != nil {
		return nil, continuationNativeFile{}, err
	}
	projected, err := projectContinuationPiContext(ctx, branch)
	if err != nil {
		return nil, continuationNativeFile{}, err
	}
	if err := checkContinuationPiFile(ctx, binding.NativePath, before); err != nil {
		return nil, continuationNativeFile{}, err
	}
	return projected, before, nil
}

// The caller supplies an already verified active ancestry, not all disk rows.
// Mirrors pi's buildContextEntries/buildSessionProjection selection. Unsupported
// instructions and content fail closed rather than reviving summarized history.
func projectContinuationPiContext(ctx context.Context, branch []continuationPiEntry) ([]continuationPiContextEntry, error) {
	indices := make(map[string]int, len(branch))
	latest := -1
	for i, entry := range branch {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if entry.ID == "" {
			return nil, errors.New("pi context entry has no native identity")
		}
		if _, exists := indices[entry.ID]; exists {
			return nil, errors.New("pi context contains duplicate native identities")
		}
		indices[entry.ID] = i
		if entry.Type == "compaction" {
			latest = i
		}
	}
	selected := branch
	if latest >= 0 {
		checkpoint := branch[latest]
		first, ok := indices[checkpoint.FirstKeptEntryID]
		// pi uses the compaction's own ID when no earlier entries are kept.
		if !ok || first > latest {
			return nil, errors.New("pi compaction has an invalid retained boundary")
		}
		selected = []continuationPiEntry{checkpoint}
		for _, entry := range branch[first:latest] {
			if entry.Type == "message" {
				var message piMessage
				if err := json.Unmarshal(entry.Message, &message); err != nil {
					return nil, err
				}
				if message.Role == "system" {
					continue // pi excludes older system messages from the kept range.
				}
			}
			selected = append(selected, entry)
		}
		selected = append(selected, branch[latest+1:]...)
	}
	edits := map[string]continuationPiEntry{}
	for _, entry := range selected {
		if entry.Type != "context_edit" {
			continue
		}
		if err := validateContinuationPiContextEdit(entry, indices); err != nil {
			return nil, err
		}
		edits[entry.TargetID] = entry // Last retained edit wins, as in pi.
	}
	var projected []continuationPiContextEntry
	for i, entry := range selected {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if entry.Type == "compaction" && (latest < 0 || i > 0) {
			continue // Older checkpoints retained by ID do not contribute again.
		}
		message, contributes, err := continuationPiContextMessage(entry)
		if err != nil {
			return nil, err
		}
		if !contributes {
			continue
		}
		if edit, ok := edits[entry.ID]; ok {
			if bytes.Equal(bytes.TrimSpace(edit.Replacement), []byte("null")) {
				continue
			}
			if message.Role == "user" || message.Role == "assistant" || message.Role == "toolResult" || message.Role == "custom" {
				var replacement struct {
					Content json.RawMessage `json:"content"`
				}
				_ = json.Unmarshal(edit.Replacement, &replacement)
				message.Content = slices.Clone(replacement.Content)
				var text string
				if (message.Role == "assistant" || message.Role == "toolResult") && json.Unmarshal(message.Content, &text) == nil {
					message.Content, _ = json.Marshal([]piContent{{Type: "text", Text: text}})
				}
			}
		}
		if message.Role == "user" || message.Role == "assistant" || message.Role == "toolResult" || message.Role == "custom" {
			check := message
			if check.Role == "custom" {
				check.Role = "user"
			}
			if err := validateContinuationPiContent(check); err != nil {
				return nil, err
			}
		}
		projected = append(projected, continuationPiContextEntry{SourceID: entry.ID, Message: message})
	}
	return projected, nil
}

func validateContinuationPiContextEdit(entry continuationPiEntry, indices map[string]int) error {
	target, ok := indices[entry.TargetID]
	if !ok || target >= indices[entry.ID] || !json.Valid(entry.Replacement) {
		return errors.New("pi context edit has an invalid target or replacement")
	}
	if !bytes.Equal(bytes.TrimSpace(entry.Replacement), []byte("null")) {
		var replacement struct {
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(entry.Replacement, &replacement) != nil || len(replacement.Content) == 0 || bytes.Equal(bytes.TrimSpace(replacement.Content), []byte("null")) {
			return errors.New("pi context edit has no replacement content")
		}
	}
	return nil
}

func continuationPiContextMessage(entry continuationPiEntry) (piMessage, bool, error) {
	at, err := time.Parse(time.RFC3339Nano, entry.Timestamp)
	if err != nil {
		return piMessage{}, false, errors.New("pi context has an invalid timestamp")
	}
	m := piMessage{EntryID: entry.ID, Timestamp: at.UnixMilli()}
	switch entry.Type {
	case "model_change", "thinking_level_change", "label", "session_info", "usage", "custom", "context_edit":
		return m, false, nil
	case "message":
		if err := json.Unmarshal(entry.Message, &m); err != nil {
			return m, false, err
		}
		m.Content = slices.Clone(m.Content)
		if m.Role != "user" && m.Role != "assistant" && m.Role != "toolResult" {
			return m, false, fmt.Errorf("unsupported pi context message role %q", m.Role)
		}
	case "compaction":
		if entry.Summary == "" || entry.TokensBefore < 0 || (len(entry.SystemMessage) != 0 && !bytes.Equal(bytes.TrimSpace(entry.SystemMessage), []byte("null"))) {
			return m, false, errors.New("pi compaction has invalid summary or unsupported system instructions")
		}
		m.Role, m.Summary, m.TokensBefore = "compactionSummary", entry.Summary, entry.TokensBefore
	case "branch_summary":
		if entry.Summary == "" {
			return m, false, nil // Empty branch summaries do not enter native context.
		}
		if entry.FromID == "" {
			return m, false, errors.New("pi branch summary has no source identity")
		}
		m.Role, m.Summary, m.BranchSummaryFrm = "branchSummary", entry.Summary, entry.FromID
	case "custom_message":
		if entry.CustomType == "" {
			return m, false, errors.New("pi custom context message has no type")
		}
		m.Role, m.CustomType, m.Display = "custom", entry.CustomType, entry.Display
		m.Content = slices.Clone(entry.Content)
	default:
		return m, false, fmt.Errorf("unsupported pi context entry %q", entry.Type)
	}
	return m, true, nil
}
