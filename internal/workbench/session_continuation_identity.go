//go:build !js && !android && !ios

package workbench

import "slices"

// A discovery result must prove its scope before a segment can claim it.
// Persisted aliases redirect app references; a bare provider SID never does.
func continuationMatchesMeta(m sessionContinuation, meta sessionMeta, t target) bool {
	for _, segment := range m.Segments {
		b := segment.Binding
		if b.Driver == "pi" && b.Target == t.key() && samePath(b.Cwd, meta.Cwd) &&
			b.NativeSessionID == meta.ID && b.NativePath != "" && samePath(b.NativePath, meta.File) {
			return true
		}
	}
	return false
}

func continuationMatchesNative(m sessionContinuation, row nativeAgentSession, t target) bool {
	for _, segment := range m.Segments {
		b := segment.Binding
		preset := b.Preset
		if b.Driver == codexNativeID {
			preset = "codex"
		}
		if b.Driver != "pi" && preset == row.PresetID && b.Target == t.key() &&
			samePath(b.Cwd, row.Cwd) && b.NativeSessionID == row.SessionID &&
			b.NativePath != "" && row.path != "" && samePath(b.NativePath, row.path) {
			return true
		}
	}
	return false
}

func continuationMatchesArchive(m sessionContinuation, arch acpArchive) bool {
	for _, segment := range m.Segments {
		b := segment.Binding
		if b.Driver != "pi" && b.Target == "" && b.Preset == arch.Preset &&
			b.NativeSessionID == arch.ACPSessionID && samePath(b.Cwd, arch.Cwd) &&
			(arch.ID == m.SessionID || slices.Contains(segment.Aliases, arch.ID)) {
			return true
		}
	}
	return false
}

func (a *app) continuationForMeta(meta sessionMeta, t target) *session {
	for _, s := range a.all {
		if !s.deleting && s.continuation != nil && continuationMatchesMeta(*s.continuation, meta, t) {
			return s
		}
	}
	return nil
}

func (a *app) continuationForNative(row nativeAgentSession, t target) *session {
	for _, s := range a.all {
		if !s.deleting && s.continuation != nil && continuationMatchesNative(*s.continuation, row, t) {
			return s
		}
	}
	return nil
}

func (a *app) continuationForArchive(arch acpArchive) *session {
	for _, s := range a.all {
		if !s.deleting && s.continuation != nil && continuationMatchesArchive(*s.continuation, arch) {
			return s
		}
	}
	return nil
}

// Retire only an idle app projection. Native files, draft files and running
// workers stay with their owners; byID keeps exactly one key per object.
func (a *app) retireContinuationAlias(alias *session, owner *session) {
	if alias == owner || alias.deleting || alias.hasAgent() || alias.busyNow() || alias.orchestrationID != "" {
		return
	}
	if owner.draft.GetUntracked() == "" {
		owner.draft.Set(alias.draft.GetUntracked())
		owner.images.Set(slices.Clone(alias.images.GetUntracked()))
	}
	if alias.stopDraft != nil {
		alias.stopDraft()
	}
	delete(a.byID, alias.ID)
	if a.activeID.GetUntracked() == alias.ID {
		a.activeID.Set(owner.ID)
	}
	a.all = slices.DeleteFunc(a.all, func(s *session) bool { return s == alias })
	for _, ws := range a.workspaces.GetUntracked() {
		ws.Sessions.Update(func(ss []*session) []*session {
			return slices.DeleteFunc(slices.Clone(ss), func(s *session) bool { return s == alias })
		})
		ws.Pi.Update(func(ss []*session) []*session {
			return slices.DeleteFunc(slices.Clone(ss), func(s *session) bool { return s == alias })
		})
	}
}
