//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Owns only the target process. The caller keeps source event/command ownership
// and the shared lease until both native sides are proven safe to retire.
type continuationCodexRuntime struct {
	store      *store
	client     *acpClient
	lease      *continuationWriterLease
	binding    continuationNativeBinding
	source     continuationSourceFiles
	plan       *continuationCodexPlan
	startToken continuationSwitchToken
	boundToken continuationSwitchToken

	activityMu sync.Mutex
	active     int
	retiring   bool
	drained    chan struct{}
}

func (st *store) startContinuationCodex(ctx context.Context, token continuationSwitchToken, lease *continuationWriterLease,
	plan *continuationCodexPlan, source continuationSourceFiles,
	inspect func(context.Context) (continuationSourceState, error)) (run *continuationCodexRuntime, c continuationSwitch, err error) {
	if lease == nil || plan == nil || inspect == nil {
		return nil, c, errors.New("Codex startup requires a prepared command, source reservation and writer")
	}
	plan.mu.Lock()
	defer plan.mu.Unlock()
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if plan.used {
		return nil, c, errors.New("prepared Codex command has already been used")
	}
	c, _, release, err := st.lockContinuationSwitch(ctx, token)
	if err != nil {
		return nil, c, err
	}
	err = validateContinuationCodexStart(ctx, st, lease, plan, source, c, inspect)
	release()
	if err != nil {
		return nil, c, err
	}
	if lease.launchHandoffID == token.HandoffID {
		return nil, c, errContinuationSourceBusy
	}
	plan.used = true
	client, err := startExternalAgentCommand(plan.command, &codexSession{settings: plan.settings}, plan.hooks, func() {
		lease.launchHandoffID = token.HandoffID
		lease.unstarted = continuationSwitchToken{}
	})
	if err != nil {
		return nil, c, err
	}
	run = &continuationCodexRuntime{store: st, client: client, lease: lease, source: source, plan: plan, startToken: token}
	// Even failed startup returns its handle. Never free the source/native
	// lease on a stop timeout, and never silently create a replacement thread.
	defer func() {
		if err != nil {
			stopCtx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			err = errors.Join(err, run.stop(stopCtx))
		}
	}()
	if _, err = client.initializeContext(ctx); err != nil {
		return run, c, err
	}
	if _, err = client.openCodexContext(ctx, "", plan.selection.Cwd); err != nil {
		return run, c, err
	}
	x := client.codex
	x.mu.Lock()
	run.binding = continuationNativeBinding{Driver: codexNativeID, Profile: plan.selection.Profile, Cwd: x.cwd,
		NativeSessionID: x.thread, NativePath: x.path}
	x.mu.Unlock()
	if err = plan.checkNativePath(run.binding.NativePath); err != nil {
		return run, c, err
	}
	if err = lease.addBindingLocked(ctx, st, run.binding); err != nil {
		return run, c, err
	}
	c, err = st.bindContinuationSwitch(ctx, token, continuationSegment{
		ID: c.Handoff.TargetSegmentID, HandoffID: c.Handoff.ID, Binding: run.binding}, func() error {
		if err := validateContinuationCodexStart(ctx, st, lease, plan, source, c, inspect); err != nil {
			return err
		}
		return plan.checkNativePath(run.binding.NativePath)
	})
	// Retain only this attempt's exact receipt after its manifest write.
	partial := token
	partial.ManifestRevision++
	if err == nil || c.token() == partial {
		run.boundToken = c.token()
	}
	return run, c, err
}

func validateContinuationCodexStart(ctx context.Context, st *store, lease *continuationWriterLease, plan *continuationCodexPlan,
	source continuationSourceFiles, c continuationSwitch, inspect func(context.Context) (continuationSourceState, error)) error {
	if c.Handoff.Phase != continuationPrepared || c.Handoff.Target != plan.selection ||
		source.revision+1 != c.Manifest.Revision {
		return errContinuationConflict
	}
	var bindings []continuationNativeBinding
	for _, segment := range c.Manifest.Segments {
		if segment.ID == c.Handoff.SourceSegmentID {
			bindings = append(bindings, segment.Binding)
		}
		if segment.ID == c.Handoff.TargetSegmentID {
			return errContinuationPhase
		}
	}
	if len(bindings) != 1 {
		return errContinuationConflict
	}
	if err := lease.validateBindings(st, c.Manifest.SessionID, bindings); err != nil {
		return err
	}
	if err := plan.checkScope(); err != nil {
		return err
	}
	if err := st.checkContinuationSource(ctx, source, c.Manifest); err != nil {
		return err
	}
	state, err := inspect(ctx)
	if err != nil {
		return err
	}
	if err := state.check(c.Handoff.Generation); err != nil {
		return err
	}
	if err := plan.checkScope(); err != nil {
		return err
	}
	return st.checkContinuationSource(ctx, source, c.Manifest)
}

func (run *continuationCodexRuntime) send(ctx context.Context, token continuationSwitchToken,
	inspect func(context.Context) (continuationSourceState, error)) (continuationSwitch, codexPromptResult, error) {
	if run == nil || run.store == nil || run.client == nil || run.lease == nil || run.plan == nil || inspect == nil {
		return continuationSwitch{}, codexPromptResult{}, errors.New("missing Codex runtime or source reservation")
	}
	end, err := run.beginActivity()
	if err != nil {
		return continuationSwitch{}, codexPromptResult{}, err
	}
	defer end()
	check := func(ctx context.Context) (continuationSourceState, error) {
		if err := run.checkNotRetiring(); err != nil {
			return continuationSourceState{}, err
		}
		if err := run.plan.checkScope(); err != nil {
			return continuationSourceState{}, err
		}
		if err := run.plan.checkNativePath(run.binding.NativePath); err != nil {
			return continuationSourceState{}, err
		}
		// Read-only file validation avoids reentering the metadata lock held
		// by claimContinuationSend. The switch token validates the manifest.
		m := sessionContinuation{SessionID: run.source.sessionID, Segments: run.source.segments}
		if err := run.store.checkContinuationSource(ctx, run.source, m); err != nil {
			return continuationSourceState{}, err
		}
		state, err := inspect(ctx)
		if err != nil {
			return state, err
		}
		if err := run.checkNotRetiring(); err != nil {
			return state, err
		}
		if err := run.plan.checkScope(); err != nil {
			return state, err
		}
		if err := run.plan.checkNativePath(run.binding.NativePath); err != nil {
			return state, err
		}
		return state, run.store.checkContinuationSource(ctx, run.source, m)
	}
	return run.store.sendContinuationCodexWithCheck(ctx, token, run.lease, run.client, run.binding, check, run.checkReceiptScope, run.checkProjectionScope)
}

func (run *continuationCodexRuntime) checkReceiptScope() error {
	if err := run.checkNotRetiring(); err != nil {
		return err
	}
	if err := run.plan.checkScope(); err != nil {
		return err
	}
	if err := run.plan.checkNativePath(run.binding.NativePath); err != nil {
		return err
	}
	return checkContinuationCodexReceiptBinding(run.client, run.binding)
}

// An accepted terminal snapshot retains its original scope after retirement;
// checking admission or transport liveness here would prevent its drainage.
func (run *continuationCodexRuntime) checkProjectionScope() error {
	if err := run.plan.checkScope(); err != nil {
		return err
	}
	if err := run.plan.checkNativePath(run.binding.NativePath); err != nil {
		return err
	}
	return checkContinuationCodexProjectionBinding(run.client, run.binding)
}

// Keep the existing stop entry point subject to the same admission and drainage
// rules, including failed startup and the read-only recovery process.
func (run *continuationCodexRuntime) stop(ctx context.Context) error {
	return run.retire(ctx)
}
