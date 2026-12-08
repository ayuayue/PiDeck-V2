//go:build !js && !android && !ios

package sessionimport

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCodexReadContextMatchesBackgroundRead(t *testing.T) {
	path := writeCodexContextFixture(t)

	background, err := readCodex(path)
	if err != nil {
		t.Fatalf("background read: %v", err)
	}
	contextual, err := Codex.ReadContext(context.Background(), path)
	if err != nil {
		t.Fatalf("context read: %v", err)
	}
	if !reflect.DeepEqual(contextual, background) {
		t.Fatalf("context read differs from background read:\ncontext=%#v\nbackground=%#v", contextual, background)
	}
}

func TestCodexReadContextStopsBeforePublishingPartialSession(t *testing.T) {
	path := writeCodexContextFixture(t)

	alreadyCanceled, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := readCodexContext(alreadyCanceled, path)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled read error = %v, want context.Canceled", err)
	}
	if !reflect.DeepEqual(got, Session{}) {
		t.Fatalf("pre-canceled read returned partial session: %#v", got)
	}

	base, cancel := context.WithCancel(context.Background())
	defer cancel()
	midLoop := &cancelAfterCodexRecords{Context: base, cancel: cancel, after: 4}
	got, err = readCodexContext(midLoop, path)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("mid-loop read error = %v, want context.Canceled", err)
	}
	if !reflect.DeepEqual(got, Session{}) {
		t.Fatalf("mid-loop read returned partial session: %#v", got)
	}
}

type cancelAfterCodexRecords struct {
	context.Context
	cancel context.CancelFunc
	after  int32
	calls  atomic.Int32
}

func (c *cancelAfterCodexRecords) Err() error {
	if c.calls.Add(1) >= c.after {
		c.cancel()
	}
	return c.Context.Err()
}

func writeCodexContextFixture(t *testing.T) string {
	t.Helper()
	body := strings.Join([]string{
		`{"timestamp":"2026-06-01T10:00:00Z","type":"session_meta","payload":{"id":"ctx-1","cwd":"C:/work/context"}}`,
		`{"timestamp":"2026-06-01T10:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"context request"}]}}`,
		`{"timestamp":"2026-06-01T10:00:02Z","type":"response_item","payload":{"type":"reasoning","summary":[{"text":"context reasoning"}]}}`,
		`{"timestamp":"2026-06-01T10:00:03Z","type":"response_item","payload":{"type":"function_call","name":"shell","arguments":"{\"cmd\":\"go test\"}","call_id":"ctx-call"}}`,
		`{"timestamp":"2026-06-01T10:00:04Z","type":"response_item","payload":{"type":"function_call_output","call_id":"ctx-call","output":"ok"}}`,
		`{"timestamp":"2026-06-01T10:00:05Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"context response"}]}}`,
	}, "\n") + "\n"
	path := filepath.Join(t.TempDir(), "codex-context.jsonl")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	return path
}
