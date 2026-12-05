//go:build !js && !android && !ios

package workbench

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type acpBlockedInput struct {
	io.WriteCloser
	started chan struct{}
	once    sync.Once
	calls   atomic.Int32
}

func (w *acpBlockedInput) Write(data []byte) (int, error) {
	w.calls.Add(1)
	w.once.Do(func() { close(w.started) })
	return w.WriteCloser.Write(data)
}

func acpPipeClient(t *testing.T) (*acpClient, *acpBlockedInput, *io.PipeReader) {
	t.Helper()
	reader, pipe := io.Pipe()
	t.Cleanup(func() { reader.Close(); pipe.Close() })
	input := &acpBlockedInput{WriteCloser: pipe, started: make(chan struct{})}
	return &acpClient{in: input, pending: map[int]chan acpResponse{}, done: make(chan struct{})}, input, reader
}

func TestACPCallCancellationInterruptsBlockedInput(t *testing.T) {
	client, input, _ := acpPipeClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- client.callContext(ctx, "session/prompt", nil, nil, time.Minute) }()
	select {
	case <-input.started:
	case <-time.After(time.Second):
		t.Fatal("request did not enter stdin write")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("blocked input cancellation = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled ACP request stayed blocked on stdin")
	}
	if !client.isClosed() {
		t.Fatal("interrupted record left the connection reusable")
	}
	client.mu.Lock()
	pending := len(client.pending)
	client.mu.Unlock()
	if pending != 0 {
		t.Fatalf("cancelled request left %d pending replies", pending)
	}
}

func TestACPCallTimeoutIncludesBlockedInput(t *testing.T) {
	client, input, _ := acpPipeClient(t)
	done := make(chan error, 1)
	go func() { done <- client.callContext(context.Background(), "turn/start", nil, nil, 100*time.Millisecond) }()
	select {
	case <-input.started:
	case <-time.After(time.Second):
		t.Fatal("request did not start writing")
	}
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "ACP turn/start 在") || !client.isClosed() {
			t.Fatalf("blocked input timeout = %v, retired = %v", err, client.isClosed())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("request timeout excluded stdin write")
	}
	if input.calls.Load() != 1 {
		t.Fatal("timed-out frame was retried")
	}
}

func TestACPQueuedWriteTimeoutDoesNotInterruptActiveRecord(t *testing.T) {
	client, input, reader := acpPipeClient(t)
	first := make(chan error, 1)
	go func() { first <- client.write(map[string]any{"method": "first"}) }()
	select {
	case <-input.started:
	case <-time.After(time.Second):
		t.Fatal("first record did not acquire write ownership")
	}
	err := client.callContext(context.Background(), "queued", nil, nil, 50*time.Millisecond)
	if err == nil || client.isClosed() || input.calls.Load() != 1 {
		t.Fatalf("queued timeout interrupted another record: %v, retired = %v, writes = %d", err, client.isClosed(), input.calls.Load())
	}
	line, err := bufio.NewReader(reader).ReadString('\n')
	if err != nil || !strings.Contains(line, `"method":"first"`) {
		t.Fatalf("active record changed: %s, %v", line, err)
	}
	select {
	case err := <-first:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("active record did not finish after draining stdin")
	}
}

func TestACPWritePreflightDoesNotRetireOrWrite(t *testing.T) {
	for _, action := range []string{"cancelled", "serialization"} {
		t.Run(action, func(t *testing.T) {
			client, input, _ := acpPipeClient(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			params := any(map[string]any{"text": "request"})
			if action == "cancelled" {
				cancel()
			} else {
				params = func() {}
			}
			err := client.callContext(ctx, "session/prompt", params, nil, time.Second)
			if err == nil || client.isClosed() || input.calls.Load() != 0 {
				t.Fatalf("preflight wrote or retired: %v, writes = %d", err, input.calls.Load())
			}
			client.mu.Lock()
			pending := len(client.pending)
			client.mu.Unlock()
			if pending != 0 {
				t.Fatal("preflight leaked pending reply")
			}
		})
	}
}

func TestACPConcurrentWritesPreserveCompleteFrames(t *testing.T) {
	client, input, reader := acpPipeClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	const count = 8
	read := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(reader)
		seen := make(map[int]bool)
		for i := 0; i < count; i++ {
			if !scanner.Scan() {
				read <- fmt.Errorf("incomplete frame %d: %v", i, scanner.Err())
				return
			}
			var frame struct {
				ID   int    `json:"id"`
				Text string `json:"text"`
			}
			if err := json.Unmarshal(scanner.Bytes(), &frame); err != nil {
				read <- err
				return
			}
			if frame.ID < 0 || frame.ID >= count || seen[frame.ID] ||
				frame.Text != strings.Repeat(string(rune('a'+frame.ID)), 4096) {
				read <- fmt.Errorf("interleaved or repeated frame %d", frame.ID)
				return
			}
			seen[frame.ID] = true
		}
		read <- nil
	}()
	writes := make(chan error, count)
	for i := 0; i < count; i++ {
		go func(id int) {
			requestCtx, requestCancel := context.WithCancel(ctx)
			err := client.writeContext(requestCtx, map[string]any{
				"id": id, "text": strings.Repeat(string(rune('a'+id)), 4096),
			})
			// A completed write's watcher cannot close a later writer's stdin.
			requestCancel()
			writes <- err
		}(i)
	}
	for i := 0; i < count; i++ {
		select {
		case err := <-writes:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal("concurrent writes did not finish")
		}
	}
	select {
	case err := <-read:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("concurrent frames were not readable")
	}
	if client.isClosed() || input.calls.Load() != count {
		t.Fatalf("successful writes retired or repeated: closed = %v, writes = %d", client.isClosed(), input.calls.Load())
	}
}

func TestACPPartialWriteRetiresWithoutRetry(t *testing.T) {
	client, input, _ := acpPipeClient(t)
	short := &continuationPiShortWriter{WriteCloser: input}
	client.in = short
	if err := client.writeContext(context.Background(), map[string]any{"method": "turn/start"}); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("partial record = %v", err)
	}
	if !client.isClosed() || short.calls != 1 {
		t.Fatal("partial write kept transport usable or retried")
	}
	if err := client.notify("session/cancel", nil); err == nil || short.calls != 1 {
		t.Fatalf("notification appended after partial frame: %v, writes = %d", err, short.calls)
	}
}
