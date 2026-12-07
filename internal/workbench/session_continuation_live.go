//go:build !js && !android && !ios

package workbench

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
)

type continuationBackendChoice struct {
	backend string
	preset  string
	command string
	args    []string
	env     []string
}

// Only the UI graph mutates this group. Every retained owner remains registered
// in byID/all, so existing event, permission, shutdown and generation fences
// still apply. The logical chat owns the lease until all its processes exit.
type continuationLiveSession struct {
	store      *store
	lease      *continuationWriterLease
	operation  <-chan struct{}
	journal    <-chan struct{}
	owners     []*session
	generation uint64
	busy       bool
	cancel     context.CancelFunc
	proofs     []*continuationRetainedSource
}

func (a *app) canContinueAcrossBackends(s *session) bool {
	return s != nil && a.st != nil && a.byID[s.ID] == s && !s.Target.remote() && !s.External &&
		s.continuationError == nil && s.orchestrationID == "" && s.continuationParent == nil &&
		!s.nativeAgentSession() && (backendOf(s) == "pi" || s.acpPreset == codexNativeID) &&
		(s.continuation != nil || s.engine != nil) && len(s.turns.GetUntracked()) != 0
}

func (a *app) selectContinuationBackend(s *session, backend string, launch *acpPreset) bool {
	preset := ""
	if launch != nil {
		preset = launch.ID
	}
	if !a.canContinueAcrossBackends(s) || (backend != "pi" && (backend != "acp" || preset != codexNativeID)) {
		return false
	}
	if _, err := a.continuationSourceState(s, 1); err != nil {
		return true
	}
	if s.continuationLive != nil && s.continuationLive.busy {
		return true
	}
	if backend == backendOf(s) && (backend != "acp" || preset == s.acpPreset) {
		s.continuationNext = nil
		s.notice.Set("")
	} else {
		choice := &continuationBackendChoice{backend: backend, preset: preset}
		if launch != nil {
			choice.command = launch.Command
			choice.args = slices.Clone(launch.launchArgs())
			choice.env = launch.envList()
		}
		s.continuationNext = choice
		name := "pi"
		if backend == "acp" {
			name = nativeCodexPreset().Name
		}
		s.notice.Set(name)
	}
	s.backendOpen.Set(false)
	a.bumpSessionUI(s)
	return true
}

// Transfer an idle foreground owner, not its process, to a registered hidden
// session. Background extensions can keep running on that process. In-flight
// callbacks retain their process owner even when already queued on the graph.
func (a *app) retainContinuationOwner(s *session, segmentID string) *session {
	owner := a.makeSession(sessionMeta{ID: "retained-" + rand.Text(), Cwd: s.WS,
		Title: s.title.GetUntracked(), Updated: s.updated.GetUntracked()}, s.Target)
	owner.continuationParent, owner.continuationSegment = s, segmentID
	owner.File, owner.External, owner.backend, owner.acpPreset = s.File, s.External, s.backend, s.acpPreset
	owner.acpSID, owner.codexLaunch = s.acpSID, s.codexLaunch
	owner.turns.Set(cloneTranscriptTurns(s.turns.GetUntracked()))
	owner.continuationSaved = make(map[string]bool)
	for _, t := range owner.turns.GetUntracked() {
		owner.continuationSaved[t.ID] = true
	}
	owner.loaded.Set(true)
	owner.readySig.Set(true)
	owner.model.Set(s.model.GetUntracked())
	owner.thinking.Set(s.thinking.GetUntracked())
	owner.goalPaused.Set(true)
	// Serialize with the reader's delta buffer before moving its generation.
	// Flushes posted before this transfer resolve to the same hidden owner.
	s.mu.Lock()
	oldPiGeneration := s.piGeneration.Load()
	if s.engine != nil {
		generation := owner.piGeneration.Add(1)
		if s.continuationPiOwners == nil {
			s.continuationPiOwners = make(map[uint64]continuationRuntimeOwner)
		}
		s.continuationPiOwners[oldPiGeneration] = continuationRuntimeOwner{owner, generation}
		owner.liveText.WriteString(s.liveText.String())
		owner.liveThink.WriteString(s.liveThink.String())
		owner.shownText.WriteString(s.shownText.String())
		owner.shownThink.WriteString(s.shownThink.String())
		owner.flushDue = s.flushDue
		s.liveText.Reset()
		s.liveThink.Reset()
		s.showReset()
		s.flushDue = false
	}
	s.piGeneration.Add(1)
	s.mu.Unlock()
	if c := s.engine; c != nil {
		generation := owner.piGeneration.Load()
		owner.engine, s.engine = c, nil
		old := c.callbacks()
		c.setHooks(hooks{
			onEvent: func(event piEvent) { a.onPiEventGeneration(owner, generation, event) },
			onUI:    func(req uiRequest) { a.onPiUIGeneration(owner, generation, req) },
			onExit: func(err error) {
				if old.onExit != nil {
					old.onExit(err)
				}
				a.onPiExit(owner, generation, err)
			},
		})
	}
	if c := s.acp; c != nil {
		owner.acpGeneration++
		generation := owner.acpGeneration
		if s.continuationACPOwners == nil {
			s.continuationACPOwners = make(map[uint64]continuationRuntimeOwner)
		}
		s.continuationACPOwners[s.acpGeneration] = continuationRuntimeOwner{owner, generation}
		s.acpGeneration++
		owner.acp, s.acp = c, nil
		old := c.callbacks()
		h := a.continuationACPHooks(owner, generation)
		h.protocol = old.protocol
		h.exit = func(err error) {
			if old.exit != nil {
				old.exit(err)
			}
			a.cx.Post(func() { a.onACPExit(owner, generation, err) })
		}
		c.setHooks(h)
	}
	s.continuationLive.owners = append(s.continuationLive.owners, owner)
	return owner
}

// Publish the live manifest before discovery can register another projection
// for one of its native files. Existing idle aliases retain the logical chat.
func (a *app) publishContinuationManifest(s *session, manifest sessionContinuation) {
	m := manifest
	s.continuation = &m
	for _, candidate := range slices.Clone(a.all) {
		if candidate == s || candidate.continuationParent != nil {
			continue
		}
		match := continuationMatchesMeta(m, sessionMeta{ID: candidate.ID, Cwd: candidate.WS, File: candidate.File}, candidate.Target)
		if candidate.nativeRef != nil {
			match = match || continuationMatchesNative(m, *candidate.nativeRef, candidate.Target)
		}
		if match {
			a.retireContinuationAlias(candidate, s)
		}
	}
}

func (a *app) continuationACPHooks(s *session, generation uint64) acpHooks {
	return acpHooks{
		update: func(update acpUpdate) {
			a.cx.Post(func() {
				owner, _ := continuationACPOwner(s, generation)
				if owner != nil && !owner.deleting && a.byID[owner.ID] == owner {
					a.applyACPUpdate(owner, update)
				}
			})
		},
		permission: func(permission acpPermission) string { return a.askACPPermission(s, generation, permission) },
		exit:       func(err error) { a.cx.Post(func() { a.onACPExit(s, generation, err) }) },
	}
}

// Capture only finished rows owned by this segment. Queued writes hold the
// group's native writer, so a close cannot release it underneath a late result.
func (a *app) saveContinuationTurns(s *session) {
	parent, segment := s, ""
	if s.continuationParent != nil {
		parent, segment = s.continuationParent, s.continuationSegment
	} else if s.continuation != nil {
		segment = s.continuation.ActiveSegmentID
	}
	live := parent.continuationLive
	if live == nil || live.lease == nil || segment == "" || s == parent && live.busy {
		return
	}
	if s.continuationSaved == nil {
		s.continuationSaved = make(map[string]bool)
	}
	var finished []turn
	for _, t := range s.turns.GetUntracked() {
		if t.running() || t.continuationSource != nil || s.continuationSaved[t.ID] {
			continue
		}
		finished = append(finished, cloneTranscriptTurns([]turn{t})[0])
		s.continuationSaved[t.ID] = true
	}
	if len(finished) == 0 {
		return
	}
	st, sessionID, lease := a.st, parent.ID, live.lease
	previous := live.journal
	done := make(chan struct{})
	live.journal = done
	go func() {
		defer close(done)
		if previous != nil {
			<-previous
		}
		lease.mu.Lock()
		var err error
		if lease.closed || live.store != st || lease.sessionID != sessionID {
			err = errContinuationSourceBusy
		} else {
			for _, t := range finished {
				if _, err = st.appendContinuationTurn(sessionID, segment, t); err != nil {
					break
				}
			}
		}
		lease.mu.Unlock()
		a.cx.Post(func() {
			if a.byID[parent.ID] != parent || parent.continuationLive != live {
				return
			}
			if err != nil {
				parent.continuationError = err
				parent.notice.Set(err.Error())
			} else if !live.busy && !parent.busyNow() && !parent.historyLoading {
				parent.loaded.Set(false)
				a.loadContinuationHistory(parent)
			}
		})
	}()
}

func (a *app) stopRetainedContinuation(s *session) {
	live := s.continuationLive
	if live == nil {
		return
	}
	if live.cancel != nil {
		live.cancel()
	}
	for _, proof := range live.proofs {
		proof.retired.Store(true)
	}
	for _, owner := range live.owners {
		if !owner.agentStopping && (owner.engine != nil || owner.acp != nil) {
			a.stopSessionAgent(owner, false)
		}
	}
}

func (a *app) continuationStopped(s *session, active <-chan struct{}) <-chan struct{} {
	live := s.continuationLive
	if live == nil {
		return active
	}
	waits := []<-chan struct{}{active, live.operation, live.journal}
	for _, owner := range live.owners {
		waits = append(waits, owner.agentStopped)
	}
	lease := live.lease
	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, wait := range waits {
			if wait != nil {
				<-wait
			}
		}
		if lease != nil {
			_ = lease.Close()
		}
	}()
	return done
}

// Called on the graph after every native process and journal writer exited.
func (a *app) retireContinuationOwners(s *session, live *continuationLiveSession) {
	if live == nil {
		return
	}
	for _, owner := range live.owners {
		if a.byID[owner.ID] == owner {
			delete(a.byID, owner.ID)
		}
	}
	a.all = slices.DeleteFunc(a.all, func(owner *session) bool { return owner.continuationParent == s })
	s.continuationPiOwners, s.continuationACPOwners = nil, nil
}

func continuationWait(ctx context.Context, cxDone <-chan struct{}, post func(func()), fn func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	done := make(chan error, 1)
	post(func() { done <- fn() })
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-cxDone:
		return context.Canceled
	}
}

var errContinuationUnavailable = errors.New("session backend continuation is unavailable")
