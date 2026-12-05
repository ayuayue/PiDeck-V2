//go:build !js && !android && !ios

package workbench

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"

	"example.com/pideck/internal/remotewire"
)

type continuationACPWire struct {
	client *acpClient
	input  *continuationACPInput
	h      continuationHandoff
	reader *bufio.Reader
	output *io.PipeWriter
}

func newContinuationACPWire(t *testing.T) continuationACPWire {
	t.Helper()
	client, _, reader := acpPipeClient(t)
	client.imageSupported = true
	serverReader, serverWriter := io.Pipe()
	go client.read(serverReader)
	t.Cleanup(func() {
		serverWriter.Close()
		serverReader.Close()
		select {
		case <-client.done:
		case <-time.After(time.Second):
			t.Error("ACP reader did not exit")
		}
	})
	binding := continuationNativeBinding{Driver: "acp", Preset: "codebuddy", Profile: "scope", Cwd: "project", NativeSessionID: "native"}
	input, err := client.reserveContinuationACP(binding, 7)
	if err != nil {
		t.Fatal(err)
	}
	return continuationACPWire{client: client, input: input, reader: bufio.NewReader(reader), output: serverWriter,
		h: continuationHandoff{Generation: 7, Target: continuationBackendSelection{Driver: binding.Driver, Preset: binding.Preset, Profile: binding.Profile, Cwd: binding.Cwd},
			History: "history\n", Request: continuationRequest{Text: "frozen request", Images: []remotewire.Image{{Data: []byte{1, 2}, Name: "original.png"}}}}}
}

func (wire continuationACPWire) request(t *testing.T) map[string]any {
	t.Helper()
	result := make(chan []byte, 1)
	go func() { raw, _ := wire.reader.ReadBytes('\n'); result <- raw }()
	select {
	case raw := <-result:
		var frame map[string]any
		if err := json.Unmarshal(raw, &frame); err != nil {
			t.Fatalf("input frame: %s, %v", raw, err)
		}
		return frame
	case <-time.After(time.Second):
		t.Fatal("prompt did not reach stdin")
		return nil
	}
}

func (wire continuationACPWire) emit(t *testing.T, record any) {
	t.Helper()
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wire.output.Write(append(raw, '\n')); err != nil {
		t.Fatal(err)
	}
}

func (wire continuationACPWire) assertFenced(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := wire.client.callContext(ctx, "session/prompt", nil, nil, time.Second); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("ordinary call crossed input fence: %v", err)
	}
	if err := wire.client.notify("session/cancel", nil); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("notification crossed input fence: %v", err)
	}
	if err := wire.client.write(map[string]any{"id": 1, "result": nil}); !errors.Is(err, errContinuationSourceBusy) {
		t.Fatalf("direct response crossed input fence: %v", err)
	}
	if _, err := wire.client.reserveContinuationACP(wire.input.binding, 8); err == nil {
		t.Fatal("replaced reserved input")
	}
}

func TestSessionContinuationACPPromptUsesFrozenSingleRecord(t *testing.T) {
	for _, reason := range []string{"end_turn", "max_tokens", "max_turn_requests", "refusal", "cancelled"} {
		t.Run(reason, func(t *testing.T) {
			wire := newContinuationACPWire(t)
			wire.assertFenced(t)
			claims := make(chan struct{}, 1)
			done := make(chan error, 1)
			go func() {
				got, err := wire.client.promptContinuationACP(context.Background(), wire.input, wire.h, func() error {
					wire.h.Request.Images[0].Data[0] = 9
					claims <- struct{}{}
					return nil
				})
				if err == nil && got != reason {
					err = errors.New("stop reason changed")
				}
				done <- err
			}()
			frame := wire.request(t)
			select {
			case <-claims:
			default:
				t.Fatal("record was written before the durable claim")
			}
			params := frame["params"].(map[string]any)
			blocks := params["prompt"].([]any)
			if frame["method"] != "session/prompt" || params["sessionId"] != "native" || len(blocks) != 2 ||
				blocks[0].(map[string]any)["text"] != "history\nfrozen request" || blocks[1].(map[string]any)["data"] != "AQI=" ||
				blocks[1].(map[string]any)["mimeType"] != "image/png" {
				t.Fatalf("changed frozen record: %+v", frame)
			}
			wire.emit(t, map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": "native", "update": map[string]any{"sessionUpdate": "agent_message_chunk"}}})
			wire.emit(t, map[string]any{"jsonrpc": "2.0", "id": frame["id"], "result": map[string]any{"stopReason": reason}})
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(time.Second):
				t.Fatal("prompt did not finish")
			}
			if _, err := wire.client.promptContinuationACP(context.Background(), wire.input, wire.h, func() error { t.Error("replayed claim"); return nil }); err == nil {
				t.Fatal("replayed one-shot prompt")
			}
			wire.assertFenced(t)
		})
	}
}
