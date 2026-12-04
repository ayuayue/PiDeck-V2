//go:build !js && !android && !ios

package workbench

import (
	"maps"
	"slices"
)

// mergeACPArchive keeps the registered object (and its live state) when an
// older PiDeck ID projects the same provider conversation. Files stay intact.
func (a *app) mergeACPArchive(s *session, arch acpArchive) {
	if s.continuation != nil || s.continuationError != nil {
		return
	}
	a.rebindACPArchiveReferences(arch.ID, s)
	if !s.busyNow() && !s.hasAgent() && s.pendingPrompt == nil {
		history := mergeACPArchiveTurns(s.turns.GetUntracked(), arch.Turns)
		if len(history) > 0 {
			s.turns.Set(history)
			if !s.historyLoading {
				s.loaded.Set(true)
			}
		}
		s.acpPermMu.Lock()
		switch {
		case !s.acpArchiveRestored || arch.Updated.After(s.acpPermissionAt):
			s.acpPerm = maps.Clone(arch.Permissions)
			s.acpPermissionAt = arch.Updated
		case arch.Updated.Equal(s.acpPermissionAt):
			// With no newer owner, retain only decisions both snapshots
			// agree on. Missing or conflicting grants must ask again.
			for key, value := range s.acpPerm {
				if other, exists := arch.Permissions[key]; !exists || other != value {
					delete(s.acpPerm, key)
				}
			}
		}
		s.acpArchiveRestored = true
		s.acpPermMu.Unlock()
	}
	if arch.Updated.After(s.updated.GetUntracked()) {
		s.updated.Set(arch.Updated)
	}
	if title := a.cfg.Titles[s.ID]; title != "" {
		s.title.Set(title)
	}
}

// Only compatible prefixes are combined: repeated prompts alone do not
// identify a turn. A native preview may have fewer details or a newer tail.
func mergeACPArchiveTurns(current, incoming []turn) []turn {
	for i := 0; i < min(len(current), len(incoming)); i++ {
		if current[i].Prompt != incoming[i].Prompt || current[i].Final != incoming[i].Final {
			return current
		}
	}
	merged := slices.Clone(current)
	for i, t := range incoming {
		if i >= len(merged) {
			merged = append(merged, t)
		} else if acpArchiveTurnDetail(t) > acpArchiveTurnDetail(merged[i]) {
			merged[i] = t
		}
	}
	return merged
}

func acpArchiveTurnDetail(t turn) int {
	detail := len(t.Steps) + len(t.Images) + len(t.Model)
	for _, step := range t.Steps {
		detail += len(step.Text) + len(step.Thinking) + len(step.Note) + len(step.Tools)
		for _, tool := range step.Tools {
			detail += len(tool.Invocation) + len(tool.Output) + len(tool.Diff)
		}
	}
	return detail
}

// Redirect saved references without aliasing byID: each registered key must
// still name the object's own ID, including during deletion and refresh.
func (a *app) rebindACPArchiveReferences(from string, s *session) {
	to := s.ID
	if from == to {
		return
	}
	a.pendingTabs = replaceSessionReference(a.pendingTabs, from, to)
	if a.pendingActive == from {
		a.pendingActive = to
	}
	rebindACPConfig(&a.cfg, from, to)
	if a.st != nil {
		a.st.edit(func(c *config) { rebindACPConfig(c, from, to) })
	}
	a.tabs.Set(replaceSessionReference(a.tabs.GetUntracked(), from, to))
	a.tabPins.Set(replaceSessionReference(a.tabPins.GetUntracked(), from, to))
	a.pinned.Set(replaceSessionReference(a.pinned.GetUntracked(), from, to))
	s.personaID = a.cfg.SessionPersonas[to]
	if draft, exists := a.draftsAtStart[from]; exists && samePath(draft.Root, s.WS) && draft.Target == s.Target.key() {
		// Both files stay on disk when drafts differ; keep current input
		// and consume the alias so draft restoration cannot recreate it.
		delete(a.draftsAtStart, from)
		if s.draft.GetUntracked() == "" {
			draft.ID = to
			a.draftsAtStart[to] = draft
			s.draft.Set(draft.Text)
		}
	}
}

func rebindACPConfig(c *config, from, to string) {
	if c.LastSession == from {
		c.LastSession = to
	}
	c.Tabs = replaceSessionReference(c.Tabs, from, to)
	c.TabPins = replaceSessionReference(c.TabPins, from, to)
	c.Pinned = replaceSessionReference(c.Pinned, from, to)
	c.Archived = replaceSessionReference(c.Archived, from, to)
	for _, values := range []map[string]string{c.Titles, c.SessionPersonas} {
		if values[to] == "" && values[from] != "" {
			values[to] = values[from]
		}
	}
}

func replaceSessionReference(ids []string, from, to string) []string {
	if from == to || !slices.Contains(ids, from) {
		return ids
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == from {
			id = to
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
