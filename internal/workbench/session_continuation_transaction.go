//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
)

// Tokens fence both metadata revisions and callbacks from an older switch.
// They do not grant a native writer lease or permission to replay a request.
type continuationSwitchToken struct {
	SessionID        string
	HandoffID        string
	Generation       uint64
	ManifestRevision uint64
	HandoffRevision  uint64
}

type continuationSwitch struct {
	Manifest sessionContinuation
	Handoff  continuationHandoff
}

func (c continuationSwitch) token() continuationSwitchToken {
	return continuationSwitchToken{SessionID: c.Manifest.SessionID, HandoffID: c.Handoff.ID,
		Generation: c.Handoff.Generation, ManifestRevision: c.Manifest.Revision, HandoffRevision: c.Handoff.Revision}
}

// A frozen, budgeted context must be built before reserving the transaction.
// No native call is allowed until the prepared handoff and its manifest pointer
// are durable. Failure may leave an unreferenced handoff, never a send permit.
func (s *store) prepareContinuationSwitch(ctx context.Context, revision uint64, h continuationHandoff) (continuationSwitch, error) {
	return s.prepareContinuationSwitchWithCheck(ctx, revision, h, ctx.Err)
}

// The runtime keeps its source input and writer reserved. Recheck its evidence
// at the durable writes, under the metadata lock; check must not reenter store
// or lease. A failure after the handoff write leaves an unreferenced record,
// never a published switch or permission to start a target.
func (s *store) prepareContinuationSwitchWithCheck(ctx context.Context, revision uint64, h continuationHandoff, check func() error) (continuationSwitch, error) {
	var c continuationSwitch
	if check == nil {
		return c, errContinuationSourceBusy
	}
	if err := h.validate(); err != nil {
		return c, err
	}
	if h.Revision != 0 || h.Phase != continuationPrepared {
		return c, errors.New("switch requires a fresh prepared context")
	}
	if err := validateContinuationSwitchContext(h); err != nil {
		return c, err
	}
	s.continuationMu.Lock()
	defer s.continuationMu.Unlock()
	if err := ctx.Err(); err != nil {
		return c, err
	}
	lease, err := s.lockContinuationMetadata(ctx, h.SessionID)
	if err != nil {
		return c, err
	}
	defer lease.Close()
	root, err := s.continuationRoot(false)
	if err != nil {
		return c, err
	}
	defer root.Close()
	c.Manifest, err = readContinuationManifest(root, h.SessionID)
	if err != nil {
		return c, err
	}
	m := c.Manifest
	if m.Revision != revision || m.PendingHandoffID != "" || m.ActiveSegmentID != h.SourceSegmentID {
		return c, errContinuationConflict
	}
	for _, segment := range m.Segments {
		if segment.ID == h.TargetSegmentID {
			return c, errors.New("switch requires a new target segment")
		}
	}
	if _, err := readContinuationHandoff(root, h.SessionID, h.ID); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return c, err
		}
		return c, errContinuationConflict
	}
	if err := check(); err != nil {
		return c, err
	}
	if err := ctx.Err(); err != nil {
		return c, err
	}
	updatedHandoff, err := saveContinuationHandoff(root, h)
	if err != nil {
		return c, err
	}
	c.Handoff = updatedHandoff
	if err := check(); err != nil {
		return c, err
	}
	if err := ctx.Err(); err != nil {
		return c, err
	}
	m.PendingHandoffID = h.ID
	updatedManifest, err := saveContinuationManifest(root, m)
	if err == nil {
		c.Manifest = updatedManifest
	}
	return c, err
}

// The native adapter has already created the target and verified its scope.
// Publish the native binding before target_ready. A crash between these writes
// leaves a prepared, bound transaction which recovery can finish without any
// native create or prompt call. Never delete the abandoned native session.
// check revalidates live evidence at both writes and must not reenter store or lease.
func (s *store) bindContinuationSwitch(ctx context.Context, token continuationSwitchToken, segment continuationSegment, check func() error) (continuationSwitch, error) {
	if check == nil {
		return continuationSwitch{}, errContinuationSourceBusy
	}
	c, root, release, err := s.lockContinuationSwitch(ctx, token)
	if err != nil {
		return c, err
	}
	defer release()
	if c.Handoff.Phase != continuationPrepared {
		return c, errContinuationPhase
	}
	h := c.Handoff
	b := segment.Binding
	selection := continuationBackendSelection{Target: b.Target, Driver: b.Driver, Preset: b.Preset, Profile: b.Profile, Cwd: b.Cwd}
	if segment.ID != h.TargetSegmentID || segment.HandoffID != h.ID || selection != h.Target ||
		segment.FirstTurn != "" || segment.LastTurn != "" {
		return c, errors.New("native target does not match the prepared switch")
	}
	for _, existing := range c.Manifest.Segments {
		if existing.ID == segment.ID {
			return c, errContinuationConflict
		}
	}
	if err := check(); err != nil {
		return c, err
	}
	if err := ctx.Err(); err != nil {
		return c, err
	}
	m := c.Manifest
	m.Segments = append(m.Segments, segment)
	m.ActiveSegmentID = segment.ID
	updatedManifest, err := saveContinuationManifest(root, m)
	if err != nil {
		return c, err
	}
	c.Manifest = updatedManifest
	if err := check(); err != nil {
		return c, err
	}
	if err := ctx.Err(); err != nil {
		return c, err
	}
	h.Phase = continuationTargetReady
	updatedHandoff, err := saveContinuationHandoff(root, h)
	if err == nil {
		c.Handoff = updatedHandoff
	}
	return c, err
}

// Native delivery must enter sending through claimContinuationSend, which
// checks its live writer lease and the source adapter's current idle evidence.
// Only a positive native acknowledgement may resolve delivery_unknown.
// Completing the handoff belongs to the target adapter's terminal projection;
// cancelling it requires the unsent target's retirement evidence.
func (s *store) advanceContinuationSwitch(ctx context.Context, token continuationSwitchToken, phase continuationHandoffPhase, nativeTurnID string) (continuationSwitch, error) {
	return s.advanceContinuationSwitchWithCheck(ctx, token, phase, nativeTurnID, ctx.Err)
}

// Offline reconcilers recheck evidence under the metadata lock, after token
// validation and before publishing the phase. check must not reenter store or lease.
func (s *store) advanceContinuationSwitchWithCheck(ctx context.Context, token continuationSwitchToken, phase continuationHandoffPhase, nativeTurnID string, check func() error) (continuationSwitch, error) {
	c, root, release, err := s.lockContinuationSwitch(ctx, token)
	if err != nil {
		return c, err
	}
	defer release()
	if phase == continuationCompleted {
		return c, errContinuationTerminalEvidence
	}
	if phase == continuationTargetReady || phase == continuationSending || phase == continuationFailed || c.Handoff.Phase == phase {
		return c, errContinuationPhase
	}
	if err := check(); err != nil {
		return c, err
	}
	if err := ctx.Err(); err != nil {
		return c, err
	}
	h := c.Handoff
	h.Phase, h.NativeTurnID = phase, nativeTurnID
	updated, err := saveContinuationHandoff(root, h)
	if err == nil {
		c.Handoff = updated
	}
	return c, err
}

// The caller has fenced new startup for this switch. targetStopped passively
// proves this exact target never started or has exited with its activity drained.
// Recheck before both writes; it must not reenter store or lease. A metadata
// lock cannot prove native exit.
func (s *store) cancelContinuationSwitch(ctx context.Context, token continuationSwitchToken, targetStopped func(context.Context) error) (continuationSwitch, error) {
	c, root, release, err := s.lockContinuationSwitch(ctx, token)
	if err != nil {
		return c, err
	}
	defer release()
	if c.Handoff.Phase != continuationPrepared && c.Handoff.Phase != continuationTargetReady {
		return c, errContinuationPhase
	}
	if targetStopped == nil {
		return c, errContinuationSourceBusy
	}
	if err := ctx.Err(); err != nil {
		return c, err
	}
	if err := targetStopped(ctx); err != nil {
		return c, err
	}
	if err := ctx.Err(); err != nil {
		return c, err
	}
	h := c.Handoff
	h.Phase = continuationFailed
	updated, err := saveContinuationHandoff(root, h)
	if err != nil {
		return c, err
	}
	c.Handoff = updated
	if err := targetStopped(ctx); err != nil {
		return c, err
	}
	if err := ctx.Err(); err != nil {
		return c, err
	}
	return finishContinuationSwitch(root, c)
}

// The store mutex orders local operations; the kernel lock fences other store
// instances/processes using the same data root. Neither grants a native lease.
func (s *store) lockContinuationSwitch(ctx context.Context, token continuationSwitchToken) (continuationSwitch, *os.Root, func(), error) {
	s.continuationMu.Lock()
	release := s.continuationMu.Unlock
	if err := ctx.Err(); err != nil {
		release()
		return continuationSwitch{}, nil, nil, err
	}
	lease, err := s.lockContinuationMetadata(ctx, token.SessionID)
	if err != nil {
		release()
		return continuationSwitch{}, nil, nil, err
	}
	root, err := s.continuationRoot(false)
	if err != nil {
		lease.Close()
		release()
		return continuationSwitch{}, nil, nil, err
	}
	closeAll := func() { root.Close(); lease.Close(); release() }
	c, err := readContinuationSwitch(root, token.SessionID)
	if err == nil && c.token() != token {
		err = errContinuationConflict
	}
	if err != nil {
		closeAll()
		return c, nil, nil, err
	}
	return c, root, closeAll, nil
}
