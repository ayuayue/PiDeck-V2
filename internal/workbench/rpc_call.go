//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Only the reservation owner may inspect get_state or its exact extension
// preflight while source input is held. Recheck at the actual write: a record
// may have been marshalled before an event invalidated ownership or exit.
func (c *piClient) callReserved(ctx context.Context, cmd map[string]any, out any, timeout time.Duration, owner *continuationPiSource) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	c.mu.Lock()
	if err := c.checkContinuationCall(owner, cmd); err != nil {
		c.mu.Unlock()
		return err
	}
	c.seq++
	id := fmt.Sprintf("req-%d", c.seq)
	cmd["id"] = id
	ch := make(chan response, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	defer c.forget(id)

	rec, err := json.Marshal(cmd)
	if err != nil {
		return err
	}
	rec = append(rec, '\n')
	c.mu.Lock()
	err = ctx.Err()
	if err == nil {
		err = c.checkContinuationCall(owner, cmd)
	}
	if err == nil {
		_, err = c.in.Write(rec)
	}
	c.mu.Unlock()
	if err != nil {
		return fmt.Errorf("写入 pi 失败：%w", err)
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case r, ok := <-ch:
		if err := ctx.Err(); err != nil {
			return err
		}
		if !ok {
			return errors.New("pi 进程已退出")
		}
		if owner != nil {
			c.mu.Lock()
			err = c.checkContinuationCall(owner, cmd)
			c.mu.Unlock()
			if err != nil {
				return err
			}
			if r.Command != cmd["type"] {
				return errContinuationSourceBusy
			}
		}
		if !r.Success {
			if r.Error == "" {
				r.Error = "未知错误"
			}
			return errors.New(r.Error)
		}
		if out != nil && len(r.Data) > 0 {
			return json.Unmarshal(r.Data, out)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return fmt.Errorf("pi 在 %s 内没有响应 %v", timeout, cmd["type"])
	}
}

// c.mu is held. A reservation is intentionally not released by a late event.
func (c *piClient) checkContinuationCall(owner *continuationPiSource, cmd map[string]any) error {
	if c.closed {
		return errors.New("pi 进程已退出")
	}
	if c.continuationPrompt != nil {
		return errContinuationSourceBusy
	}
	if owner == nil {
		if c.continuationSource != nil {
			return errContinuationSourceBusy
		}
		return nil
	}
	if owner.client != c || c.continuationSource != owner || owner.invalid || owner.revoked.Load() {
		return errContinuationSourceBusy
	}
	if p := owner.probe; p != nil {
		if !p.allows(cmd) {
			return errContinuationSourceBusy
		}
	} else if cmd["type"] != "get_state" {
		return errContinuationSourceBusy
	}
	return nil
}
