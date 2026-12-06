//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"time"
)

// The caller has retired the old sender (including its process) and acquired
// both native bindings. senderStopped must repeatedly prove that the old sender
// and its process have stopped; it must not reenter the store or lease while
// plan.mu, lease.mu and sometimes the metadata lock are held. Kernel ownership
// alone cannot prove an orphaned child has exited. This is an explicit runtime
// recovery operation, never a history preview callback. It only initializes a
// reader; it cannot send native input.
// A process handle is returned even on failure. Retain the lease if retirement
// times out, and use that handle to confirm exit before releasing ownership.
func (st *store) reconcileContinuationCodex(ctx context.Context, token continuationSwitchToken,
	lease *continuationWriterLease, plan *continuationCodexPlan,
	senderStopped func(context.Context) error) (run *continuationCodexRuntime, c continuationSwitch, err error) {
	if lease == nil || plan == nil || senderStopped == nil {
		return run, c, errors.New("Codex recovery requires its writer, prepared command and sender retirement evidence")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	plan.mu.Lock()
	defer plan.mu.Unlock()
	lease.mu.Lock()
	defer lease.mu.Unlock()
	c, _, release, err := st.lockContinuationSwitch(ctx, token)
	if err != nil {
		return run, c, err
	}
	err = lease.validate(st, c)
	release()
	if err != nil {
		return run, c, err
	}
	if plan.used || c.Handoff.Target != plan.selection ||
		(c.Handoff.Phase != continuationSending && c.Handoff.Phase != continuationDeliveryUnknown && c.Handoff.Phase != continuationAccepted && c.Handoff.Phase != continuationCompleted) {
		return run, c, errContinuationPhase
	}
	var binding continuationNativeBinding
	for _, segment := range c.Manifest.Segments {
		if segment.ID == c.Handoff.TargetSegmentID {
			binding = segment.Binding
		}
	}
	if binding.Driver != codexNativeID {
		return run, c, errContinuationConflict
	}
	check := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := plan.checkScope(); err != nil {
			return err
		}
		if err := plan.checkNativePath(binding.NativePath); err != nil {
			return err
		}
		return senderStopped(ctx)
	}
	if c.Handoff.Phase == continuationSending {
		c, err = st.advanceContinuationSwitchWithCheck(ctx, c.token(), continuationDeliveryUnknown, "", check)
		if err != nil {
			return run, c, err
		}
	} else if err := check(); err != nil {
		return run, c, err
	}
	if err := check(); err != nil {
		return run, c, err
	}
	plan.used = true
	client, err := startExternalAgentCommand(plan.command, &codexSession{}, acpHooks{}, nil)
	if err != nil {
		return run, c, err
	}
	run = &continuationCodexRuntime{store: st, client: client, lease: lease, binding: binding, plan: plan}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		err = errors.Join(err, run.stop(stopCtx))
	}()
	if _, err := client.initializeContext(ctx); err != nil {
		return run, c, err
	}
	if err := check(); err != nil {
		return run, c, err
	}
	native, err := readContinuationCodexTurn(ctx, client, c, binding, plan, check)
	if err != nil {
		return run, c, err
	}
	switch native.Status {
	case "completed", "failed", "interrupted", "inProgress":
	default:
		return run, c, errors.New("Codex recovery returned an unsupported turn status")
	}
	if c.Handoff.Phase == continuationDeliveryUnknown {
		c, err = st.advanceContinuationSwitchWithCheck(ctx, c.token(), continuationAccepted, native.ID, check)
		if err != nil {
			return run, c, err
		}
	} else if err := check(); err != nil {
		return run, c, err
	}
	if native.Status == "inProgress" {
		if c.Handoff.Phase == continuationCompleted {
			return run, c, errors.New("Codex completed handoff conflicts with an unfinished native turn")
		}
		return run, c, nil // Accepted input is not proof of a completed native task.
	}
	t, err := continuationCodexHistoryProjection(c, native)
	if err != nil {
		return run, c, err
	}
	t, err = st.continuationCodexRecoverySnapshot(c, t)
	if err != nil {
		return run, c, err
	}
	c, err = st.finishContinuationCodexProjectionWithCheck(ctx, c.token(), lease, t, check)
	return run, c, err
}
