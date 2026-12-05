//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"slices"
	"time"
)

// First-switch entry point for a local pi session with no logical manifest.
// The caller already owns graph/input and writer reservations and keeps them
// on every outcome. A published import survives later preparation failure;
// retry that import through prepareContinuationPiSwitch, never re-adopt it.
func (st *store) prepareInitialContinuationPiSwitch(ctx context.Context, draft continuationHandoff,
	binding continuationNativeBinding, input *continuationPiSource, lease *continuationWriterLease,
	budget continuationContextBudget, inspect func(context.Context) (continuationSourceState, error)) (c continuationSwitch, source continuationSourceFiles, err error) {
	if input == nil || input.client == nil || lease == nil || inspect == nil ||
		!validContinuationID(draft.SessionID) || !validContinuationID(draft.SourceSegmentID) ||
		binding.Driver != "pi" || binding.Target != "" || binding.Preset != "" ||
		input.generation != draft.Generation || input.sessionID != binding.NativeSessionID ||
		!samePath(input.sessionFile, binding.NativePath) {
		return c, source, errors.New("initial pi switch requires a local source, matching input reservation, writer and live inspection")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// Adoption can yield before the existing prepare entry point freezes data.
	draft.Request.Images = slices.Clone(draft.Request.Images)
	for i := range draft.Request.Images {
		draft.Request.Images[i].Data = slices.Clone(draft.Request.Images[i].Data)
	}
	check := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := lease.validateBindings(st, draft.SessionID, []continuationNativeBinding{binding}); err != nil {
			return err
		}
		return input.checkPreparation(ctx, draft.Generation, inspect)
	}
	m, _, err := st.adoptContinuationPiWithCheck(ctx, draft.SessionID, draft.SourceSegmentID, binding, lease, check)
	if err != nil {
		return c, source, err
	}
	c, source, err = st.prepareContinuationPiSwitch(ctx, m.Revision, draft, input, lease, budget, inspect)
	if c.Manifest.SessionID == "" {
		c.Manifest = m
	}
	return c, source, err
}
