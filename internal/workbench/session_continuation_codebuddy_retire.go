//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"time"
)

// Admission and drainage cover the entire sender/completion operation, including
// metadata writes after a pipe closes. Process exit alone cannot prove drainage.
func (run *continuationCodeBuddyRuntime) beginActivity() (func(), error) {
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

func (run *continuationCodeBuddyRuntime) checkNotRetiring() error {
	run.activityMu.Lock()
	defer run.activityMu.Unlock()
	if run.retiring {
		return errContinuationSourceBusy
	}
	return nil
}

// Retire only this private runtime. Keep both writers and all pending evidence.
// Closing its immutable stdin before stop takes client.mu interrupts a write
// that holds that mutex. A timeout leaves admission permanently closed; it does
// not prove that either the sender or the process has finished.
func (run *continuationCodeBuddyRuntime) retire(ctx context.Context) error {
	if run == nil || run.client == nil || run.client.in == nil || run.client.exited == nil {
		return errors.New("CodeBuddy retirement requires its native process handle")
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
			// Revoke before scheduling pipe closure: a permission callback may
			// finish in that window and must not acquire new write authority.
			run.input.revoked.Store(true)
		}
		run.drained = make(chan struct{})
		if run.active == 0 {
			close(run.drained)
		}
		// Production stdin is assigned before the runtime is published and is
		// never replaced. Do not wait for the sender's lease or client mutex.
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

// A passive, repeatable callback for explicit offline reconciliation. It never
// acquires store/lease locks or starts/stops a process. This live handle proves
// only its own child was reaped; it cannot certify an orphan after app restart.
func (run *continuationCodeBuddyRuntime) senderStopped(ctx context.Context) error {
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
