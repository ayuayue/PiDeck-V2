//go:build !js && !android && !ios

package workbench

import (
	"slices"
	"strings"

	"example.com/pideck/internal/remotewire"
)

// A request owns its page and a compact copy of the delegation inputs. UI
// updates may replace any turn, step or tool after this capture returns.
// Image bytes and subagent metadata retain the same immutable owners as exports.
type remoteTranscriptSnapshot struct {
	page       []turn
	start      int
	turnIDs    []string
	delegation []turn
}

func snapshotRemoteTranscript(turns []turn, before int) remoteTranscriptSnapshot {
	start, end := remotePageRange(turns, before)
	snapshot := remoteTranscriptSnapshot{
		page: cloneTranscriptTurns(turns[start:end]), start: start,
		turnIDs: make([]string, len(turns)),
	}
	// Keep only what delegations reads, rather than copying every ordinary
	// step and tool. ID order preserves absolute navigation and the last
	// turn remains present even when only live tools refer to it.
	for i, source := range turns {
		snapshot.turnIDs[i] = source.ID
		t := turn{ID: source.ID}
		if remoteDelegationEnvelope(source.Prompt) {
			t.Prompt = source.Prompt
		}
		for _, step := range source.Steps {
			var kept turnStep
			if step.Note != "" && remoteDelegationEnvelope(step.Text) {
				kept.Note, kept.Text = step.Note, step.Text
			}
			if len(step.Subagents) > 0 {
				kept.Text = step.Text
				kept.Subagents = slices.Clone(step.Subagents)
			}
			for _, run := range step.Tools {
				if run.CallID != "" && (run.Action == "子代理" || run.Action == "工作流") {
					kept.Tools = append(kept.Tools, run)
				}
			}
			if kept.Note != "" || len(kept.Subagents) > 0 || len(kept.Tools) > 0 {
				t.Steps = append(t.Steps, kept)
			}
		}
		if t.Prompt != "" || len(t.Steps) > 0 || i == len(turns)-1 {
			snapshot.delegation = append(snapshot.delegation, t)
		}
	}
	return snapshot
}

// This is only a cheap envelope filter; delegationNotice remains the parser
// and owns ID validation and status semantics outside the UI capture.
func remoteDelegationEnvelope(text string) bool {
	text = strings.TrimSpace(text)
	return strings.HasPrefix(text, "<task-notification>") ||
		strings.HasPrefix(text, "[acp_delegate completed]") ||
		strings.HasPrefix(text, "[acp_delegate FAILED")
}

func (snapshot remoteTranscriptSnapshot) messages() ([]remotewire.Message, int, bool) {
	return remotePageMessages(snapshot.page, snapshot.start)
}

func (snapshot remoteTranscriptSnapshot) delegations(live []toolRun) []remotewire.Delegation {
	entries := delegations(snapshot.delegation, live)
	// Only visible task source IDs need navigation. Keep the full ID scan
	// so an ordinary later turn with the same ID still wins, as before.
	indices := make(map[string]int)
	for _, entry := range entries {
		indices[entry.turnID] = 0
	}
	if len(indices) > 0 {
		for i, id := range snapshot.turnIDs {
			if _, needed := indices[id]; needed {
				indices[id] = i
			}
		}
	}
	return remoteDelegationMessages(entries, indices)
}
