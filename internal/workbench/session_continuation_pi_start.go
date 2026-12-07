//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

// The target stays private and fenced until a sender takes over. Its empty
// transcript path is reserved, not a claim that pi has persisted a conversation.
type continuationPiRuntime struct {
	store      *store
	source     continuationSourceFiles
	client     *piClient
	lease      *continuationWriterLease
	plan       *continuationPiPlan
	binding    continuationNativeBinding
	input      *continuationPiSource
	startToken continuationSwitchToken
	boundToken continuationSwitchToken

	activityMu sync.Mutex
	active     int
	retiring   bool
	drained    chan struct{}
}

type continuationPiStartupState struct {
	SessionID           string          `json:"sessionId"`
	SessionFile         string          `json:"sessionFile"`
	IsStreaming         *bool           `json:"isStreaming"`
	IsCompacting        *bool           `json:"isCompacting"`
	MessageCount        *int            `json:"messageCount"`
	PendingMessageCount *int            `json:"pendingMessageCount"`
	Model               json.RawMessage `json:"model"`
}

// An empty pi session needs a selected model before a prompt can start. Even
// with one, native entries can retain images the model would filter out.
func (state continuationPiStartupState) checkRequest(request continuationRequest) error {
	var model struct {
		ID       string          `json:"id"`
		Provider string          `json:"provider"`
		Input    json.RawMessage `json:"input"`
	}
	selected := json.Unmarshal(state.Model, &model) == nil && strings.TrimSpace(model.ID) != "" && strings.TrimSpace(model.Provider) != ""
	if len(request.Images) == 0 {
		if selected {
			return nil
		}
		return errors.New("pi continuation requires a verified selected model")
	}
	var inputs []string
	if selected && json.Unmarshal(model.Input, &inputs) == nil {
		for _, input := range inputs {
			if input == "image" {
				return nil
			}
		}
	}
	return errors.New("pi continuation images require a verified image-capable model")
}

func (state continuationPiStartupState) check(plan *continuationPiPlan) error {
	if state.SessionID != plan.nativeID || state.IsStreaming == nil || *state.IsStreaming ||
		state.IsCompacting == nil || *state.IsCompacting || state.MessageCount == nil || *state.MessageCount != 0 ||
		state.PendingMessageCount == nil || *state.PendingMessageCount != 0 {
		return errors.New("pi startup has no verified empty native session")
	}
	return plan.checkNewPath(state.SessionFile)
}

func (st *store) startContinuationPi(ctx context.Context, token continuationSwitchToken, lease *continuationWriterLease,
	plan *continuationPiPlan, source continuationSourceFiles,
	inspect func(context.Context) (continuationSourceState, error)) (run *continuationPiRuntime, c continuationSwitch, err error) {
	if lease == nil || plan == nil || inspect == nil {
		return nil, c, errors.New("pi startup requires a prepared command, source reservation and writer")
	}
	plan.mu.Lock()
	defer plan.mu.Unlock()
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if plan.used {
		return nil, c, errors.New("prepared pi command has already been used")
	}
	c, _, release, err := st.lockContinuationSwitch(ctx, token)
	if err != nil {
		return nil, c, err
	}
	err = validateContinuationPiStart(ctx, st, lease, plan, source, c, inspect)
	release()
	if err != nil {
		return nil, c, err
	}
	if lease.launchHandoffID == token.HandoffID {
		return nil, c, errContinuationSourceBusy
	}
	plan.used = true
	client, err := startPiCommand(plan.command, hooks{}, func() {
		lease.launchHandoffID = token.HandoffID
		lease.unstarted = continuationSwitchToken{}
	})
	if err != nil {
		return nil, c, err
	}
	// Pin the wait receipt before publishing the private runtime. Retirement
	// reads this immutable channel without waiting for a blocked input mutex.
	client.mu.Lock()
	if client.exited == nil {
		client.exited = make(chan struct{})
	}
	client.mu.Unlock()
	run = &continuationPiRuntime{store: st, source: source, client: client, lease: lease, plan: plan, startToken: token}
	defer func() {
		if err != nil {
			stopCtx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			err = errors.Join(err, run.stop(stopCtx))
		}
	}()
	// No graph hook can issue input while the new client is private. Read the
	// native-generated path, then fence and re-read to reject intervening work.
	var initial continuationPiStartupState
	if err = client.callReserved(ctx, map[string]any{"type": "get_state"}, &initial, 5*time.Second, nil); err != nil {
		return run, c, err
	}
	if err = initial.check(plan); err != nil {
		return run, c, err
	}
	if err = initial.checkRequest(c.Handoff.Request); err != nil {
		return run, c, err
	}
	run.input, err = client.reserveContinuationPi(c.Handoff.Generation, initial.SessionID, initial.SessionFile)
	if err != nil {
		return run, c, err
	}
	var confirmed continuationPiStartupState
	if err = client.callReserved(ctx, map[string]any{"type": "get_state"}, &confirmed, 5*time.Second, run.input); err != nil {
		return run, c, err
	}
	if err = confirmed.check(plan); err != nil {
		return run, c, err
	}
	if err = confirmed.checkRequest(c.Handoff.Request); err != nil {
		return run, c, err
	}
	if confirmed.SessionFile != initial.SessionFile {
		return run, c, errContinuationConflict
	}
	run.binding = continuationNativeBinding{Driver: "pi", Profile: plan.selection.Profile, Cwd: plan.selection.Cwd,
		NativeSessionID: confirmed.SessionID, NativePath: confirmed.SessionFile}
	if err = lease.addBindingLocked(ctx, st, run.binding); err != nil {
		return run, c, err
	}
	c, err = st.bindContinuationSwitch(ctx, token, continuationSegment{ID: c.Handoff.TargetSegmentID, HandoffID: c.Handoff.ID, Binding: run.binding}, func() error {
		if err := validateContinuationPiStart(ctx, st, lease, plan, source, c, inspect); err != nil {
			return err
		}
		return plan.checkNewPath(run.binding.NativePath)
	})
	// Retain only this attempt's exact receipt after its manifest write.
	partial := token
	partial.ManifestRevision++
	if err == nil || c.token() == partial {
		run.boundToken = c.token()
	}
	return run, c, err
}

func validateContinuationPiStart(ctx context.Context, st *store, lease *continuationWriterLease, plan *continuationPiPlan,
	source continuationSourceFiles, c continuationSwitch, inspect func(context.Context) (continuationSourceState, error)) error {
	if c.Handoff.Phase != continuationPrepared || c.Handoff.Target != plan.selection || source.revision+1 != c.Manifest.Revision {
		return errContinuationConflict
	}
	var bindings []continuationNativeBinding
	for _, segment := range c.Manifest.Segments {
		if segment.ID == c.Handoff.TargetSegmentID || segment.Binding.Driver == "pi" && segment.Binding.Profile == plan.selection.Profile && segment.Binding.NativeSessionID == plan.nativeID {
			return errContinuationConflict
		}
		if segment.ID == c.Handoff.SourceSegmentID {
			bindings = append(bindings, segment.Binding)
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

// Closing a transport is not proof of exit. Retain both leases and the input
// fence on timeout; the caller can keep this handle and wait again.
func (run *continuationPiRuntime) stop(ctx context.Context) error {
	go run.client.stop()
	run.client.mu.Lock()
	if run.client.exited == nil {
		run.client.exited = make(chan struct{})
	}
	done := run.client.exited
	run.client.mu.Unlock()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
