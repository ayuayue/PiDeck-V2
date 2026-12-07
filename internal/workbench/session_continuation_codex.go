//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
)

// The launcher supplies the verified profile identity and retains the lease
// until native process exit is observed. This method never creates a thread or
// retries a request. The UI must not call it without the source reservation.
func (st *store) sendContinuationCodex(ctx context.Context, token continuationSwitchToken, lease *continuationWriterLease,
	client *acpClient, binding continuationNativeBinding,
	inspect func(context.Context) (continuationSourceState, error)) (continuationSwitch, codexPromptResult, error) {
	return st.sendContinuationCodexWithCheck(ctx, token, lease, client, binding, inspect, func() error {
		return checkContinuationCodexReceiptBinding(client, binding)
	}, func() error {
		return checkContinuationCodexProjectionBinding(client, binding)
	})
}

// The runtime checks run under the writer and metadata locks. The projection
// check must allow accepted work to drain after transport retirement. Neither
// check may reenter the store or writer lease.
func (st *store) sendContinuationCodexWithCheck(ctx context.Context, token continuationSwitchToken, lease *continuationWriterLease,
	client *acpClient, binding continuationNativeBinding, inspect func(context.Context) (continuationSourceState, error),
	check, projectionCheck func() error) (c continuationSwitch, result codexPromptResult, err error) {
	if client == nil || client.codex == nil || lease == nil || inspect == nil || check == nil || projectionCheck == nil || binding.Driver != codexNativeID {
		return c, result, errors.New("Codex continuation requires its native client, binding, source reservation and receipt/projection checks")
	}
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return c, result, err
	}
	if err := checkContinuationCodexReceiptBinding(client, binding); err != nil {
		return c, result, err
	}
	// Read the frozen packet under the metadata lock, then revalidate the
	// token inside beforeSend after the target turn reservation is acquired.
	c, _, release, err := st.lockContinuationSwitch(ctx, token)
	if err != nil {
		return c, result, err
	}
	err = lease.validate(st, c)
	if err == nil {
		target := continuationNativeBinding{}
		for _, segment := range c.Manifest.Segments {
			if segment.ID == c.Handoff.TargetSegmentID {
				target = segment.Binding
			}
		}
		if target != binding || c.Handoff.Phase != continuationTargetReady {
			err = errors.New("Codex binding does not match the ready handoff")
		}
	}
	release()
	if err != nil {
		return c, result, err
	}
	claimed := false
	projection := newContinuationCodexProjection(c)
	result, err = client.promptCodexRun(ctx, binding.NativeSessionID, c.Handoff.History+c.Handoff.Request.Text, c.Handoff.Request.Images,
		func() error {
			var claimErr error
			c, claimErr = st.claimContinuationSendLocked(ctx, token, lease, inspect)
			claimed = claimErr == nil
			return claimErr
		},
		func(turnID string) error {
			updated, ackErr := st.advanceContinuationSwitchWithCheck(context.Background(), c.token(), continuationAccepted, turnID, check)
			if updated.Handoff.ID == c.Handoff.ID {
				c = updated
			}
			return ackErr
		}, projection)
	if !claimed {
		return c, result, err
	}
	if err != nil && !result.Terminal {
		client.retireCodexConnection()
	}
	if c.Handoff.Phase == continuationSending {
		updated, saveErr := st.advanceContinuationSwitch(context.Background(), c.token(), continuationDeliveryUnknown, "")
		if updated.Handoff.ID == c.Handoff.ID {
			c = updated
		}
		err = errors.Join(err, saveErr)
	} else if c.Handoff.Phase == continuationAccepted && result.Terminal {
		// Native completion and durable history are distinct facts. Preserve
		// accepted on projection failure so recovery never resends the input.
		t, projectionErr := projection.finish(result, err)
		if projectionErr == nil {
			var updated continuationSwitch
			updated, projectionErr = st.finishContinuationCodexProjectionWithCheck(context.Background(), c.token(), lease, t, projectionCheck)
			if updated.Handoff.ID == c.Handoff.ID {
				c = updated
			}
		}
		err = errors.Join(err, projectionErr)
	}
	return c, result, err
}

func checkContinuationCodexReceiptBinding(client *acpClient, binding continuationNativeBinding) error {
	if err := checkContinuationCodexProjectionBinding(client, binding); err != nil {
		return err
	}
	if client.isClosed() {
		return errors.New("Codex client does not match the target native binding")
	}
	return nil
}

func checkContinuationCodexProjectionBinding(client *acpClient, binding continuationNativeBinding) error {
	x := client.codex
	x.mu.Lock()
	matches := x.thread == binding.NativeSessionID && x.cwd != "" && samePath(x.cwd, binding.Cwd) &&
		(binding.NativePath == "" || samePath(x.path, binding.NativePath))
	x.mu.Unlock()
	if !matches {
		return errors.New("Codex client does not match the target native binding")
	}
	return nil
}
