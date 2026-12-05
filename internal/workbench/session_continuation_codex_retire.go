//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"time"
)

// A send owns terminal projection and metadata work too. Do not certify its
// drainage merely because the protocol connection or the child has exited.
func (run *continuationCodexRuntime) beginActivity() (func(), error) {
	run.activityMu.Lock()
	defer run.activityMu.Unlock()
	if run.retiring {
		return nil, errContinuationSourceBusy
	}
	run.active++
	return func() {
		run.activityMu.Lock()
		defer run.activityMu.Unlock()
		run.active--
		if run.retiring && run.active == 0 {
			close(run.drained)
		}
	}, nil
}

func (run *continuationCodexRuntime) checkNotRetiring() error {
	run.activityMu.Lock()
	defer run.activityMu.Unlock()
	if run.retiring {
		return errContinuationSourceBusy
	}
	return nil
}

// Stdin and exited are immutable after publication. Close stdin before stop
// can wait for client.mu. Timeout preserves the permanent input fence, both
// writers and pending evidence; it is not a receipt of process or sender exit.
func (run *continuationCodexRuntime) retire(ctx context.Context) error {
	if run == nil || run.client == nil || run.client.in == nil || run.client.exited == nil {
		return errors.New("Codex retirement requires its native process handle")
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	run.activityMu.Lock()
	if !run.retiring {
		run.retiring = true
		// Includes ordinary calls and late approval replies. Never wait on a
		// sender's lease or client mutex to revoke native write authority.
		run.client.continuationCodexRetired.Store(true)
		run.drained = make(chan struct{})
		if run.active == 0 {
			close(run.drained)
		}
		go func() {
			_ = run.client.in.Close()
			run.client.stop()
		}()
	}
	drained := run.drained
	run.activityMu.Unlock()
	select {
	case <-run.client.exited:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-drained:
	case <-ctx.Done():
		return ctx.Err()
	}
	return run.senderStopped(ctx)
}

// Passive evidence for explicit reconciliation, safe under plan/lease/store
// locks. It proves this child was reaped and runtime sends drained, not that all
// detached work stopped or that an orphan after application restart is gone.
func (run *continuationCodexRuntime) senderStopped(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if run == nil || run.client == nil || run.client.exited == nil {
		return errContinuationSourceBusy
	}
	run.activityMu.Lock()
	defer run.activityMu.Unlock()
	if !run.retiring || run.active != 0 {
		return errContinuationSourceBusy
	}
	select {
	case <-run.client.exited:
		return nil
	default:
		return errContinuationSourceBusy
	}
}
