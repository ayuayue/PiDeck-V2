//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"time"
)

// Count the entire operation, including metadata work after native input ends.
func (run *continuationPiRuntime) beginActivity() (func(), error) {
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

func (run *continuationPiRuntime) checkNotRetiring() error {
	run.activityMu.Lock()
	defer run.activityMu.Unlock()
	if run.retiring {
		return errContinuationSourceBusy
	}
	return nil
}

// Keep both writers and pending evidence. Stdin and exited are pinned before
// publication. Close stdin before stop can wait on a writer holding client.mu.
// A timeout leaves admission closed and is never an exit receipt.
func (run *continuationPiRuntime) retire(ctx context.Context) error {
	if run == nil || run.client == nil || run.client.in == nil || run.client.exited == nil {
		return errors.New("pi retirement requires its native process handle")
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	run.activityMu.Lock()
	if !run.retiring {
		run.retiring = true
		if run.input != nil {
			run.input.revoked.Store(true)
		}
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

// Passive evidence for explicit offline reconciliation. This proves drainage
// and this child being reaped, not detached tasks or an orphan after restart.
// It never reenters store/lease and can be checked while those locks are held.
func (run *continuationPiRuntime) senderStopped(ctx context.Context) error {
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
