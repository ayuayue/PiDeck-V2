//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"slices"
	"time"
)

// Prepare an already adopted pi source without creating or prompting a target.
// The caller owns the graph/native input reservation and retains both it and
// the writer until native retirement, including on failure. inspect must supply
// complete live graph/background/notification evidence, not an idle snapshot;
// get_state alone is deliberately insufficient. It may run under lease and
// metadata locks and must not reenter either. First adoption uses the explicit
// prepareInitialContinuationPiSwitch entry point.
func (st *store) prepareContinuationPiSwitch(ctx context.Context, revision uint64, draft continuationHandoff,
	input *continuationPiSource, lease *continuationWriterLease, budget continuationContextBudget,
	inspect func(context.Context) (continuationSourceState, error)) (c continuationSwitch, source continuationSourceFiles, err error) {
	if input == nil || input.client == nil || lease == nil || inspect == nil || revision == 0 {
		return c, source, errors.New("pi switch preparation requires an adopted source, input reservation, writer and live inspection")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// Freeze caller-owned attachments before inspection can yield to the UI.
	draft.Request.Images = slices.Clone(draft.Request.Images)
	for i := range draft.Request.Images {
		draft.Request.Images[i].Data = slices.Clone(draft.Request.Images[i].Data)
	}
	m, err := st.readSessionContinuation(draft.SessionID)
	if err != nil {
		return c, source, err
	}
	if m.Revision != revision || m.PendingHandoffID != "" || len(m.Segments) == 0 {
		return c, source, errContinuationConflict
	}
	i := slices.IndexFunc(m.Segments, func(segment continuationSegment) bool { return segment.ID == m.ActiveSegmentID })
	segment := m.Segments[i] // The stored manifest validates the active ID.
	binding := segment.Binding
	if draft.SourceSegmentID != segment.ID || binding.Driver != "pi" ||
		binding.Target != "" || binding.Preset != "" || input.generation != draft.Generation ||
		input.sessionID != binding.NativeSessionID || !samePath(input.sessionFile, binding.NativePath) {
		return c, source, errContinuationConflict
	}
	// The caller holds lease.mu for every invocation of check. The native
	// reservation is checked independently of the caller's background adapter.
	check := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := lease.validateBindings(st, draft.SessionID, []continuationNativeBinding{binding}); err != nil {
			return err
		}
		return input.checkPreparation(ctx, draft.Generation, inspect)
	}
	lease.mu.Lock()
	err = check()
	lease.mu.Unlock()
	if err != nil {
		return c, source, err
	}
	// Synchronization owns its own lease/metadata locks and validates immutable
	// display prefixes. A later failure keeps these valid snapshots for retry.
	m, _, err = st.syncContinuationPi(ctx, m.SessionID, m.Revision, lease)
	if err != nil {
		return c, source, err
	}
	c.Manifest = m
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if err := check(); err != nil {
		return c, source, err
	}
	h, observed, err := st.buildNativeSessionHandoff(ctx, m.SessionID, m.Revision, draft, budget)
	if err != nil {
		return c, source, err
	}
	verify := func() error {
		if err := check(); err != nil {
			return err
		}
		return st.checkContinuationSource(ctx, observed, m)
	}
	next, err := st.prepareContinuationSwitchWithCheck(ctx, m.Revision, h, verify)
	if next.Manifest.SessionID == "" {
		next.Manifest = m
	}
	if err != nil {
		return next, source, err
	}
	lease.unstarted = next.token()
	return next, observed, nil
}

// The writer is held by each caller. Recheck the input owner independently of
// the full graph/background adapter; neither check substitutes for the other.
func (input *continuationPiSource) checkPreparation(ctx context.Context, generation uint64,
	inspect func(context.Context) (continuationSourceState, error)) error {
	state, err := inspect(ctx)
	if err != nil {
		return err
	}
	if err := state.check(generation); err != nil {
		return err
	}
	native, err := input.inspect(ctx)
	if err != nil {
		return err
	}
	return native.checkGraph(generation)
}
