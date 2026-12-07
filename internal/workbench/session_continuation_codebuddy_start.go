//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Private startup handle, not an ordinary session engine. Keep the shared
// writer until the caller has proved both sides safe to retire.
type continuationCodeBuddyRuntime struct {
	client     *acpClient
	binding    continuationNativeBinding
	input      *continuationACPInput
	store      *store
	lease      *continuationWriterLease
	plan       *continuationCodeBuddyPlan
	source     continuationSourceFiles
	target     continuationNativeFile
	stopReason string // protected by lease.mu; verified session/prompt response
	startToken continuationSwitchToken
	boundToken continuationSwitchToken

	activityMu sync.Mutex
	active     int
	retiring   bool
	drained    chan struct{}
}

func (st *store) startContinuationCodeBuddy(ctx context.Context, token continuationSwitchToken, lease *continuationWriterLease,
	plan *continuationCodeBuddyPlan, source continuationSourceFiles,
	inspect func(context.Context) (continuationSourceState, error)) (run *continuationCodeBuddyRuntime, c continuationSwitch, err error) {
	if lease == nil || plan == nil || inspect == nil {
		return nil, c, errors.New("CodeBuddy startup requires a prepared command, source reservation and writer")
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	plan.mu.Lock()
	defer plan.mu.Unlock()
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if plan.used {
		return nil, c, errors.New("prepared CodeBuddy command has already been used")
	}
	c, _, release, err := st.lockContinuationSwitch(ctx, token)
	if err != nil {
		return nil, c, err
	}
	err = validateContinuationCodeBuddyStart(ctx, st, lease, plan, source, c, inspect)
	release()
	if err != nil {
		return nil, c, err
	}
	before, err := plan.startupFiles()
	if err != nil {
		return nil, c, err
	}
	if lease.launchHandoffID == token.HandoffID {
		return nil, c, errContinuationSourceBusy
	}
	plan.used = true
	client, err := startExternalAgentCommand(plan.command, nil, acpHooks{}, func() {
		lease.launchHandoffID = token.HandoffID
		lease.unstarted = continuationSwitchToken{}
	})
	if err != nil {
		return nil, c, err
	}
	run = &continuationCodeBuddyRuntime{client: client, store: st, lease: lease, plan: plan, source: source, startToken: token}
	defer func() {
		if err != nil {
			stopCtx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			err = errors.Join(err, run.stop(stopCtx))
		}
	}()
	version, initErr := client.initializeContext(ctx)
	if initErr != nil {
		return run, c, initErr
	}
	if version != 1 {
		return run, c, errors.New("unsupported CodeBuddy ACP protocol version")
	}
	client.mu.Lock()
	load, images := client.loadSupported, client.imageSupported
	client.mu.Unlock()
	if !load || (len(c.Handoff.Request.Images) > 0 && !images) {
		return run, c, errors.New("CodeBuddy does not advertise the required load or image capability")
	}
	var result struct {
		SessionID string `json:"sessionId"`
	}
	if err = client.callContext(ctx, "session/new", map[string]any{"cwd": plan.selection.Cwd, "mcpServers": []any{}}, &result, 60*time.Second); err != nil {
		return run, c, err
	}
	if err = plan.checkScope(); err != nil {
		return run, c, err
	}
	var observed continuationNativeFile
	run.binding, observed, err = plan.startupBinding(ctx, result.SessionID, before)
	if err != nil {
		return run, c, err
	}
	run.target = observed
	run.input, err = client.reserveContinuationACP(run.binding, c.Handoff.Generation)
	if err != nil {
		return run, c, err
	}
	if err = lease.addBindingLocked(ctx, st, run.binding); err != nil {
		return run, c, err
	}
	c, err = st.bindContinuationSwitch(ctx, token, continuationSegment{
		ID: c.Handoff.TargetSegmentID, HandoffID: c.Handoff.ID, Binding: run.binding}, func() error {
		if err := validateContinuationCodeBuddyStart(ctx, st, lease, plan, source, c, inspect); err != nil {
			return err
		}
		if err := plan.checkBinding(run.binding); err != nil {
			return err
		}
		if err := checkContinuationCodeBuddyFile(ctx, observed); err != nil {
			return err
		}
		client.mu.Lock()
		defer client.mu.Unlock()
		return client.checkContinuationACP(run.input)
	})
	// Retain only this attempt's exact receipt after its manifest write.
	partial := token
	partial.ManifestRevision++
	if err == nil || c.token() == partial {
		run.boundToken = c.token()
	}
	return run, c, err
}

func validateContinuationCodeBuddyStart(ctx context.Context, st *store, lease *continuationWriterLease, plan *continuationCodeBuddyPlan,
	source continuationSourceFiles, c continuationSwitch, inspect func(context.Context) (continuationSourceState, error)) error {
	if c.Handoff.Phase != continuationPrepared || c.Handoff.Target != plan.selection || source.revision+1 != c.Manifest.Revision {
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

func (run *continuationCodeBuddyRuntime) stop(ctx context.Context) error {
	go run.client.stop()
	select {
	case <-run.client.exited:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
