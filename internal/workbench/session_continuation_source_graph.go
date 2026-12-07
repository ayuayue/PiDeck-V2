//go:build !js && !android && !ios

package workbench

import "context"

// Graph ownership only. The native adapter must separately reserve its command
// and event stream and prove background work/notifications are settled.
// All fields, including release, belong to the UI graph.
type continuationSourceReservation struct {
	app        *app
	store      *store
	session    *session
	generation uint64
	pi         *piClient
	acp        *acpClient
	piGen      uint64
	acpGen     uint64
	historyGen uint64
	backend    string
	preset     string
	nativeID   string
	file       string
	workspace  string
	target     target
	manifest   *sessionContinuation
	revision   uint64
}

func (s *session) continuationInputHeld() bool {
	return s != nil && (s.continuationSource != nil || s.continuationLive != nil && s.continuationLive.busy)
}

func (a *app) reserveContinuationSource(s *session, generation uint64) (*continuationSourceReservation, error) {
	if generation == 0 || s == nil || s.continuationInputHeld() || a.st == nil || a.byID[s.ID] != s {
		return nil, errContinuationSourceBusy
	}
	if _, err := a.continuationSourceState(s, generation); err != nil {
		return nil, err
	}
	r := &continuationSourceReservation{app: a, store: a.st, session: s, generation: generation,
		pi: s.engine, acp: s.acp, piGen: s.piGeneration.Load(), acpGen: s.acpGeneration,
		historyGen: s.historyGeneration, backend: backendOf(s), preset: s.acpPreset, nativeID: s.acpSID,
		file: s.File, workspace: s.WS, target: s.Target, manifest: s.continuation}
	if s.continuation != nil {
		r.revision = s.continuation.Revision
	}
	s.continuationSource = r
	a.bumpSessionUI(s)
	return r, nil
}

func (a *app) releaseContinuationSource(r *continuationSourceReservation) {
	if r == nil || r.app != a || r.session.continuationSource != r {
		return
	}
	r.session.continuationSource = nil
	a.bumpSessionUI(r.session)
}

func (a *app) continuationSourceState(s *session, generation uint64) (continuationSourceState, error) {
	state := continuationSourceState{Generation: generation}
	if s == nil || a.byID[s.ID] != s || s.Target.remote() || s.continuationError != nil {
		return state, errContinuationSourceBusy
	}
	state.Loaded = s.loaded.GetUntracked() && !s.historyLoading
	state.Running = s.busyNow()
	for _, t := range s.turns.GetUntracked() {
		state.Running = state.Running || t.running()
	}
	state.PendingRequests = s.pendingPrompt != nil || s.starting || s.piStarting != nil || s.acpStarting != nil ||
		len(s.waiters) != 0 || s.queueWorking() || s.queueOps != 0 || s.queueEditing ||
		len(s.steering.GetUntracked()) != 0 || len(s.sending.GetUntracked()) != 0 || s.ask.GetUntracked() != nil ||
		len(s.asks) != 0 || s.askPending.GetUntracked() != 0 || s.planActive || s.planWaiting ||
		s.retryPendingNow() || s.filesLoading() || s.resourcesReloading() || s.prewarmPending ||
		s.modelSelection.busy || s.modelSelection.model || s.modelSelection.thinking || s.acpOptionBusy.GetUntracked()
	state.Stopping, state.Deleting, state.Worker = s.agentStopping, s.deleting, s.orchestrationID != ""
	state.AutomaticContinuation = modeOn(s, modeGoal) && s.goalText != "" && !s.goalPaused.GetUntracked()
	// BackgroundKnown remains false. An empty graph is not native evidence.
	if err := state.checkGraph(generation); err != nil {
		return state, err
	}
	return state, nil
}

func (r *continuationSourceReservation) graphState() (continuationSourceState, error) {
	a, s := r.app, r.session
	if a.st != r.store || s.continuationSource != r || a.byID[s.ID] != s ||
		s.engine != r.pi || s.acp != r.acp || s.piGeneration.Load() != r.piGen || s.acpGeneration != r.acpGen ||
		s.historyGeneration != r.historyGen || backendOf(s) != r.backend || s.acpPreset != r.preset ||
		s.acpSID != r.nativeID || s.File != r.file || s.WS != r.workspace || s.Target != r.target || s.continuation != r.manifest ||
		(s.continuation != nil && s.continuation.Revision != r.revision) {
		return continuationSourceState{}, errContinuationSourceBusy
	}
	return a.continuationSourceState(s, r.generation)
}

// inspect runs off the UI thread, under the native adapter's reservation. Read
// the graph on both sides of native inspection; never read signals here.
func (r *continuationSourceReservation) inspect(ctx context.Context,
	native func(context.Context) (continuationSourceState, error)) (continuationSourceState, error) {
	if _, err := r.readGraph(ctx); err != nil {
		return continuationSourceState{}, err
	}
	if native == nil {
		return continuationSourceState{}, errContinuationSourceBusy
	}
	state, err := native(ctx)
	if err != nil {
		return state, err
	}
	if err := state.check(r.generation); err != nil {
		return state, err
	}
	if _, err := r.readGraph(ctx); err != nil {
		return continuationSourceState{}, err
	}
	return state, nil
}

func (r *continuationSourceReservation) readGraph(ctx context.Context) (continuationSourceState, error) {
	type result struct {
		state continuationSourceState
		err   error
	}
	ch := make(chan result, 1)
	if err := ctx.Err(); err != nil {
		return continuationSourceState{}, err
	}
	if err := r.app.lifetime.Err(); err != nil {
		return continuationSourceState{}, err
	}
	r.app.cx.Post(func() {
		state, err := r.graphState()
		ch <- result{state, err}
	})
	select {
	case v := <-ch:
		if err := ctx.Err(); err != nil {
			return continuationSourceState{}, err
		}
		if err := r.app.lifetime.Err(); err != nil {
			return continuationSourceState{}, err
		}
		return v.state, v.err
	case <-ctx.Done():
		return continuationSourceState{}, ctx.Err()
	case <-r.app.lifetime.Done():
		return continuationSourceState{}, context.Canceled
	}
}
