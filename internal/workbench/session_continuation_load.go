//go:build !js && !android && !ios

package workbench

import (
	"errors"
	"slices"

	"github.com/nsgo-dev/nsgo/ui"
)

// Validate the whole catalog before claiming any ID. Otherwise filesystem
// enumeration order could choose a writer for an ambiguous native session.
func continuationClaimErrors(manifests []sessionContinuation) map[string]error {
	failed := map[string]error{}
	aliases := map[string]string{}
	bindings := map[continuationNativeBinding]string{}
	paths := map[continuationNativeBinding]string{}
	claim := func(previous, id string) {
		if previous != "" && previous != id {
			err := errors.New("conflicting session continuation identities")
			failed[previous], failed[id] = err, err
		}
	}
	for _, m := range manifests {
		ids := []string{m.SessionID}
		for _, segment := range m.Segments {
			ids = append(ids, segment.Aliases...)
			b := segment.Binding
			if b.NativePath != "" {
				path := b
				path.Profile, path.Cwd, path.NativePath = "", pathKey(path.Cwd), pathKey(path.NativePath)
				claim(paths[path], m.SessionID)
				paths[path] = m.SessionID
			}
			b.NativePath, b.Cwd = "", pathKey(b.Cwd)
			claim(bindings[b], m.SessionID)
			bindings[b] = m.SessionID
			if b.Driver == "pi" {
				ids = append(ids, b.NativeSessionID)
			}
		}
		for _, id := range ids {
			if id == "" {
				continue
			}
			claim(aliases[id], m.SessionID)
			aliases[id] = m.SessionID
		}
	}
	return failed
}

// This is the publication half only; all disk reads precede it. A logical
// session owns its list entry, while each provider keeps its original files.
func (a *app) restoreSessionContinuations(manifests []sessionContinuation, failed map[string]error, metas []sessionMeta, pendingDisplaySegments map[string]string) map[string]string {
	if failed == nil {
		failed = map[string]error{}
	}
	a.continuationFailures = failed
	for id, err := range continuationClaimErrors(manifests) {
		failed[id] = err
	}
	metasByID := map[string][]sessionMeta{}
	if len(manifests) != 0 {
		for _, meta := range metas {
			metasByID[meta.ID] = append(metasByID[meta.ID], meta)
		}
	}
	redirects := map[string]string{}
	for _, m := range manifests {
		if failed[m.SessionID] != nil {
			continue
		}
		ws := a.workspaceFor(target{}, m.Workspace)
		if ws == nil {
			continue
		}
		local := true
		for _, segment := range m.Segments {
			local = local && segment.Binding.Target == "" && samePath(segment.Binding.Cwd, ws.Path)
		}
		if !local {
			failed[m.SessionID] = errors.New("continuation scope does not match its local workspace")
			continue
		}
		meta := sessionMeta{ID: m.SessionID, Cwd: ws.Path}
		for _, candidate := range metas {
			if continuationMatchesMeta(m, candidate, target{}) && samePath(candidate.File, m.Segments[0].Binding.NativePath) {
				meta.Title, meta.Parent, meta.Created, meta.Updated = candidate.Title, candidate.Parent, candidate.Created, candidate.Updated
				break
			}
		}
		displayID := m.ActiveSegmentID
		if m.PendingHandoffID != "" {
			displayID = pendingDisplaySegments[m.SessionID]
		}
		var display continuationSegment
		for _, segment := range m.Segments {
			if segment.ID == displayID {
				display = segment
				break
			}
		}
		meta.Title = firstNonEmpty(a.cfg.Titles[m.SessionID], meta.Title, display.Title, m.SessionID)
		s := a.byID[m.SessionID]
		if s != nil && (s.deleting || s.hasAgent() || s.busyNow() || s.orchestrationID != "" || s.Target != ws.Target || !samePath(s.WS, ws.Path)) {
			failed[m.SessionID] = errors.New("continuation identity is occupied by an active or different session")
			continue
		}
		if s == nil {
			s = a.makeSession(meta, ws.Target)
		}
		m := m
		s.continuation = &m
		s.historyGeneration++
		s.historyLoading = false
		s.loaded.Set(false)
		s.prewarmSeq++
		s.prewarmPending = false
		s.agentClosed = true
		s.File, s.External, s.nativeRef = "", false, nil
		s.Parent = firstNonEmpty(s.Parent, meta.Parent)
		if display.ID != "" && display.Binding.Driver != "pi" {
			s.backend, s.acpPreset, s.acpSID = "acp", display.Binding.Preset, display.Binding.NativeSessionID
		} else {
			s.backend, s.acpPreset, s.acpSID = "", "", ""
		}
		ws.Pi.Update(func(ss []*session) []*session {
			return slices.DeleteFunc(slices.Clone(ss), func(candidate *session) bool { return candidate == s })
		})
		if !slices.Contains(ws.Sessions.GetUntracked(), s) {
			ws.Sessions.Update(func(ss []*session) []*session { return append(ss, s) })
		}
		ids := []string{m.SessionID}
		for _, segment := range m.Segments {
			ids = append(ids, segment.Aliases...)
			if segment.Binding.Driver == "pi" {
				ids = append(ids, segment.Binding.NativeSessionID)
			}
		}
		// Startup publishes continuations before registering ordinary pi rows.
		// A scanned same-ID file outside the binding must keep its references.
		conflictsWithPi := func(id string) bool {
			return slices.ContainsFunc(metasByID[id], func(meta sessionMeta) bool {
				return !continuationMatchesMeta(m, meta, parseTarget(meta.Target))
			})
		}
		for _, existing := range slices.Clone(a.all) {
			if existing == s || existing.Target != ws.Target || !samePath(existing.WS, ws.Path) {
				continue
			}
			match := slices.Contains(ids, existing.ID)
			if existing.nativeRef != nil {
				match = match || continuationMatchesNative(m, *existing.nativeRef, existing.Target)
			}
			if match {
				if existing.hasAgent() || existing.busyNow() || existing.orchestrationID != "" || existing.deleting {
					s.continuationError = errors.New("continuation source is still owned by an active session")
					s.notice.Set(s.continuationError.Error())
					ids = slices.DeleteFunc(ids, func(id string) bool { return id == existing.ID })
					continue
				}
				if conflictsWithPi(existing.ID) {
					continue
				}
				ids = append(ids, existing.ID)
				a.retireContinuationAlias(existing, s)
			}
		}
		for _, id := range ids {
			// A declaration alone cannot move references off a session that
			// was not retired, including one in another workspace.
			if existing := a.byID[id]; (existing != nil && existing != s) || conflictsWithPi(id) {
				continue
			}
			redirects[id] = s.ID
			a.rebindACPArchiveReferences(id, s)
		}
		if title := a.cfg.Titles[s.ID]; title != "" {
			s.title.Set(title)
		}
		if a.activeID.GetUntracked() == s.ID {
			a.loadContinuationHistory(s)
		}
	}
	for _, m := range manifests {
		if err := failed[m.SessionID]; err != nil {
			for _, segment := range m.Segments {
				for _, alias := range segment.Aliases {
					failed[alias] = err
				}
				if segment.Binding.Driver == "pi" {
					failed[segment.Binding.NativeSessionID] = err
				}
			}
		}
	}
	shown := map[string]bool{}
	for id, err := range failed {
		if s := a.byID[id]; s != nil {
			s.continuationError = err
			s.notice.Set(err.Error())
		}
		if !shown[err.Error()] {
			shown[err.Error()] = true
			a.toast(ui.ToastError, "重新读取会话失败", err.Error())
		}
	}
	return redirects
}
