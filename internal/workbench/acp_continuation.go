//go:build !js && !android && !ios

package workbench

import (
	"encoding/json"
	"errors"
	"sync/atomic"
)

// This private target connection never becomes an ordinary ACP engine. All
// fields, including observations made before the first prompt, belong to c.mu,
// except the atomic revocation used to fence retirement without waiting on I/O.
// There is deliberately no release: retiring input does not prove process exit.
type continuationACPInput struct {
	client     *acpClient
	binding    continuationNativeBinding
	generation uint64
	invalid    bool
	used       bool
	written    bool
	replied    bool
	id         int
	response   chan acpResponse
	failed     chan struct{}

	permissionEnabled bool
	revoked           atomic.Bool
	permissions       chan acpPermission
	permission        *acpPermission
	permissionIDs     map[int]bool
}

func (c *acpClient) reserveContinuationACP(binding continuationNativeBinding, generation uint64) (*continuationACPInput, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.codex != nil || c.continuationInput != nil || len(c.pending) != 0 || len(c.writeGate) != 0 ||
		binding.Target != "" || binding.Driver != "acp" || binding.Preset != "codebuddy" || binding.NativeSessionID == "" || generation == 0 {
		return nil, errContinuationSourceBusy
	}
	if c.writeGate == nil {
		c.writeGate = make(chan struct{}, 1)
	}
	input := &continuationACPInput{client: c, binding: binding, generation: generation,
		response: make(chan acpResponse, 1), failed: make(chan struct{}), permissions: make(chan acpPermission, 1)}
	c.continuationInput = input
	return input, nil
}

func (input *continuationACPInput) reject() {
	if !input.invalid {
		input.invalid = true
		close(input.failed)
	}
}

// Called with c.mu held. Ordinary input remains fenced after success or failure.
func (c *acpClient) checkContinuationACP(input *continuationACPInput) error {
	if input == nil || c.closed || c.continuationInput != input || input.client != c || input.invalid || input.revoked.Load() {
		return errContinuationSourceBusy
	}
	return nil
}

// Consume private responses before ordinary dispatch. Unexpected native work
// invalidates the reservation before any UI callback can run. Only an explicit
// prompt-owned permission handler may answer permissions; host tools stay fenced.
func (c *acpClient) observeContinuationACP(line []byte) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	input := c.continuationInput
	if input == nil {
		return true
	}
	var msg acpMessage
	if input.invalid || input.revoked.Load() || !input.written || json.Unmarshal(line, &msg) != nil || msg.JSONRPC != "2.0" {
		input.reject()
		return false
	}
	if msg.ID != nil && msg.Method == "" {
		if *msg.ID != input.id || input.replied || input.permission != nil || (len(msg.Result) == 0) == (msg.Error == nil) || len(msg.Params) != 0 {
			input.reject()
			return false
		}
		input.replied = true
		input.response <- acpResponse{Result: msg.Result, Err: msg.Error}
		return false
	}
	if msg.ID == nil && msg.Method == "session/update" && len(msg.Result) == 0 && msg.Error == nil {
		var params struct {
			SessionID string `json:"sessionId"`
			Update    struct {
				Kind string `json:"sessionUpdate"`
			} `json:"update"`
		}
		if json.Unmarshal(msg.Params, &params) == nil && params.SessionID == input.binding.NativeSessionID && params.Update.Kind != "" {
			return true
		}
	}
	if msg.Method == "session/request_permission" && msg.ID != nil && len(msg.Result) == 0 && msg.Error == nil {
		if c.queueContinuationPermission(input, *msg.ID, msg.Params) {
			return false
		}
	}
	input.reject()
	return false
}

func (c *acpClient) retireContinuationACP(input *continuationACPInput) {
	c.mu.Lock()
	if c.continuationInput != input {
		c.mu.Unlock()
		return
	}
	input.reject()
	c.closed = true
	stdin := c.in
	c.mu.Unlock()
	if stdin != nil {
		_ = stdin.Close()
	}
}

func continuationACPStopReason(res acpResponse) (string, error) {
	if res.Err != nil {
		return "", res.Err
	}
	var result struct {
		StopReason string `json:"stopReason"`
	}
	if json.Unmarshal(res.Result, &result) == nil {
		switch result.StopReason {
		case "end_turn", "max_tokens", "max_turn_requests", "refusal", "cancelled":
			return result.StopReason, nil
		}
	}
	return "", errors.New("ACP prompt has no verified stop reason")
}
