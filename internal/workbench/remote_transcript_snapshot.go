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
	page        []turn
	start       int
	turnCount   int
	turnIndices map[string]int
	delegation  []turn
}

func snapshotRemoteTranscript(turns []turn, before int) remoteTranscriptSnapshot {
	start, end := remotePageRange(turns, before)
	snapshot := snapshotRemoteHistory(turns)
	snapshot.page = cloneTranscriptTurns(turns[start:end])
	snapshot.start = start
	return snapshot
}

func snapshotRemoteHistory(turns []turn) remoteTranscriptSnapshot {
	snapshot := remoteTranscriptSnapshot{
		turnCount: len(turns), turnIndices: make(map[string]int),
	}
	// Select with small indices before allocating the large turn records.
	// Only retained sources are walked again to capture their mutable slices.
	var selected []int
	stepCount, toolCount := 0, 0
	for i := range turns {
		source := &turns[i]
		// A later ordinary turn can repeat an already discovered source ID.
		if _, needed := snapshot.turnIndices[source.ID]; needed {
			snapshot.turnIndices[source.ID] = i
		}
		keep := i == len(turns)-1 || remoteDelegationEnvelope(source.Prompt)
		hasTools := false
		for j := range source.Steps {
			step := &source.Steps[j]
			keepStep := len(step.Subagents) > 0 || (step.Note != "" && remoteDelegationEnvelope(step.Text))
			for k := range step.Tools {
				run := &step.Tools[k]
				if run.CallID != "" && (run.Action == "子代理" || run.Action == "工作流") {
					keepStep = true
					if i != len(turns)-1 {
						toolCount++
					}
					hasTools = true
				}
			}
			if keepStep {
				keep = true
				if i != len(turns)-1 {
					stepCount++
				}
			}
		}
		if hasTools || i == len(turns)-1 {
			snapshot.turnIndices[source.ID] = i
		}
		if keep {
			selected = append(selected, i)
		}
	}
	if len(selected) > 0 {
		snapshot.delegation = make([]turn, len(selected))
	}
	steps := make([]turnStep, 0, stepCount)
	tools := make([]toolRun, 0, toolCount)
	// Keep only what delegations reads, rather than copying every ordinary
	// step and tool. The last turn remains present for live tool sources.
	for slot, i := range selected {
		if i == len(turns)-1 {
			// Tail replacement must be able to release its previous payload
			// while the unchanged prefix still owns the shared arrays.
			steps, tools = nil, nil
		}
		stepStart := len(steps)
		source := &turns[i]
		t := turn{ID: source.ID}
		if remoteDelegationEnvelope(source.Prompt) {
			t.Prompt = source.Prompt
		}
		for j := range source.Steps {
			step := &source.Steps[j]
			var kept turnStep
			if step.Note != "" && remoteDelegationEnvelope(step.Text) {
				kept.Note, kept.Text = step.Note, step.Text
			}
			if len(step.Subagents) > 0 {
				kept.Text = step.Text
				kept.Subagents = slices.Clone(step.Subagents)
			}
			toolStart := len(tools)
			for k := range step.Tools {
				run := &step.Tools[k]
				if run.CallID != "" && (run.Action == "子代理" || run.Action == "工作流") {
					tools = append(tools, *run)
				}
			}
			// Limit capacity so an append cannot overwrite a sibling's capture.
			if len(tools) > toolStart {
				kept.Tools = tools[toolStart:len(tools):len(tools)]
			}
			if kept.Note != "" || len(kept.Subagents) > 0 || len(kept.Tools) > 0 {
				steps = append(steps, kept)
			}
		}
		if len(steps) > stepStart {
			t.Steps = steps[stepStart:len(steps):len(steps)]
		}
		snapshot.delegation[slot] = t
	}
	return snapshot
}

// appendRemoteHistory never mutates a captured prefix or its navigation map.
// The old final entry may only have existed as the live-tools source.
func appendRemoteHistory(previous remoteTranscriptSnapshot, turns []turn, tailDirty bool) remoteTranscriptSnapshot {
	start := previous.turnCount
	prefix := previous.delegation
	if tailDirty && start > 0 {
		start--
		prefix = prefix[:len(prefix)-1]
	} else if len(prefix) > 0 {
		last := prefix[len(prefix)-1]
		if last.Prompt == "" && len(last.Steps) == 0 {
			prefix = prefix[:len(prefix)-1]
		}
	}
	indices := make(map[string]int)
	for _, t := range prefix {
		for _, step := range t.Steps {
			if len(step.Tools) > 0 {
				indices[t.ID] = previous.turnIndices[t.ID]
			}
		}
	}
	// Later ordinary duplicates must still override earlier task sources.
	for i := start; i < len(turns); i++ {
		if _, needed := indices[turns[i].ID]; needed {
			indices[turns[i].ID] = i
		}
	}
	suffix := snapshotRemoteHistory(turns[start:])
	for id, i := range suffix.turnIndices {
		indices[id] = start + i
	}
	suffix.turnCount = len(turns)
	suffix.turnIndices = indices
	suffix.delegation = append(slices.Clone(prefix), suffix.delegation...)
	return suffix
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
	return remoteDelegationMessages(delegations(snapshot.delegation, live), snapshot.turnIndices)
}
