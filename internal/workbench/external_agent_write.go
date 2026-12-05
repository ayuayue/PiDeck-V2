//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Waiting for serialization must not cancel another request's active write.
// Once this record starts, interruption retires the connection: an unknown
// prefix may have reached the agent and cannot be followed by another JSON line.
func (c *acpClient) writeContext(ctx context.Context, v any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.continuationCodexRetired.Load() {
		return errContinuationSourceBusy
	}
	c.mu.Lock()
	reserved := c.continuationInput != nil
	c.mu.Unlock()
	if reserved {
		return errContinuationSourceBusy
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.mu.Lock()
	if c.writeGate == nil {
		c.writeGate = make(chan struct{}, 1)
	}
	gate := c.writeGate
	c.mu.Unlock()
	select {
	case gate <- struct{}{}:
		defer func() { <-gate }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	closed, reserved := c.closed, c.continuationInput != nil
	c.mu.Unlock()
	if reserved || c.continuationCodexRetired.Load() {
		return errContinuationSourceBusy
	}
	if closed {
		return fmt.Errorf("ACP 连接已关闭")
	}
	if err := writeAgentRecord(ctx, c.in, append(data, '\n')); err != nil {
		c.mu.Lock()
		c.closed = true
		c.mu.Unlock()
		_ = c.in.Close()
		return err
	}
	return nil
}

// Closing this captured stdin unblocks a full pipe without acquiring client
// locks. Join the watcher before releasing write ownership to another caller.
func writeAgentRecord(ctx context.Context, input io.WriteCloser, record []byte) error {
	done, exited := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(exited)
		select {
		case <-ctx.Done():
			_ = input.Close()
		case <-done:
		}
	}()
	n, err := input.Write(record)
	close(done)
	<-exited
	if err == nil && n != len(record) {
		err = io.ErrShortWrite
	}
	return errors.Join(err, ctx.Err())
}
