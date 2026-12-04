//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"slices"
)

// Display retains original completed messages and visible native notes. Model
// context is projected separately, so neither compaction nor an edit rewrites
// already displayed conversation data. Hidden extension messages remain native
// context only, as in pi's ordinary display path.
func continuationPiDisplayHistory(ctx context.Context, branch []continuationPiEntry) ([]turn, error) {
	if _, err := projectContinuationPiContext(ctx, branch); err != nil {
		return nil, err
	}
	indices := make(map[string]int, len(branch))
	for i, entry := range branch {
		indices[entry.ID] = i
	}
	var messages []continuationPiEntry
	var notes []turn
	for _, entry := range branch {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		switch entry.Type {
		case "context_edit":
			// Check even discarded edits before accepting the original display.
			if err := validateContinuationPiContextEdit(entry, indices); err != nil {
				return nil, err
			}
			continue
		case "compaction":
			first, ok := indices[entry.FirstKeptEntryID]
			if !ok || first > indices[entry.ID] {
				return nil, errors.New("pi compaction has an invalid retained boundary")
			}
		case "branch_summary", "custom_message":
		default:
			messages = append(messages, entry)
			continue
		}
		message, visible, err := continuationPiContextMessage(entry)
		if err != nil {
			return nil, err
		}
		if message.Role == "custom" {
			check := message
			check.Role = "user"
			if err := validateContinuationPiContent(check); err != nil {
				return nil, err
			}
			visible = message.Display
		}
		if !visible {
			continue
		}
		// Reuse the existing note/subagent display conversion, but assign a
		// stable native identity and keep notes out of user-turn accounting.
		note := turnsFromMessages([]piMessage{message})[0]
		note.ID, note.sourceEntryID = entry.ID, entry.ID
		note.System = true
		note.Noticed = note.Steps[0].Note
		note.Steps[0].ID = entry.ID + "-note"
		note.Images = continuationPiImages(message.blocks())
		notes = append(notes, note)
	}
	originals, err := continuationPiBranchMessages(ctx, messages)
	if err != nil {
		return nil, err
	}
	turns, err := continuationPiHistoryTurns(originals)
	if err != nil {
		return nil, err
	}
	turns = append(turns, notes...)
	slices.SortFunc(turns, func(a, b turn) int { return indices[a.ID] - indices[b.ID] })
	return turns, nil
}
