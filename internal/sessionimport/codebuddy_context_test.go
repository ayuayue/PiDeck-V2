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

func TestFamilyReadContextMatchesBackgroundRead(t *testing.T) {
	path := writeFamilyContextFixture(t)

	for _, source := range []*Source{sourceWorkBuddy, CodeBuddy} {
		t.Run(source.Key, func(t *testing.T) {
			background, err := source.Read(path)
			if err != nil {
				t.Fatalf("background read: %v", err)
			}
			if source.ReadContext == nil {
				t.Fatal("source has no context reader")
			}
			contextual, err := source.ReadContext(context.Background(), path)
			if err != nil {
				t.Fatalf("context read: %v", err)
			}
			if !reflect.DeepEqual(contextual, background) {
				t.Fatalf("context read differs from background read:\ncontext=%#v\nbackground=%#v", contextual, background)
			}
		})
	}
}

func TestFamilyReadContextStopsBeforePublishingPartialSession(t *testing.T) {
	path := writeFamilyContextFixture(t)

	for _, source := range []*Source{sourceWorkBuddy, CodeBuddy} {
		t.Run(source.Key, func(t *testing.T) {
			alreadyCanceled, cancel := context.WithCancel(context.Background())
			cancel()
			got, err := source.ReadContext(alreadyCanceled, path)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("pre-canceled read error = %v, want context.Canceled", err)
			}
			if !reflect.DeepEqual(got, Session{}) {
				t.Fatalf("pre-canceled read returned partial session: %#v", got)
			}

			base, cancel := context.WithCancel(context.Background())
			defer cancel()
			midLoop := &cancelAfterFamilyChecks{Context: base, cancel: cancel, after: 8}
			got, err = source.ReadContext(midLoop, path)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("mid-loop read error = %v, want context.Canceled", err)
			}
			if !reflect.DeepEqual(got, Session{}) {
				t.Fatalf("mid-loop read returned partial session: %#v", got)
			}
		})
	}
}

type cancelAfterFamilyChecks struct {
	context.Context
	cancel context.CancelFunc
	after  int32
	calls  atomic.Int32
}

func (c *cancelAfterFamilyChecks) Err() error {
	if c.calls.Add(1) >= c.after {
		c.cancel()
	}
	return c.Context.Err()
}

func writeFamilyContextFixture(t *testing.T) string {
	t.Helper()
	body := strings.Join([]string{
		`{"type":"message","sessionId":"family-1","role":"user","cwd":"C:/work/family","content":"family request","timestamp":"2026-06-01T10:00:00Z"}`,
		`{"type":"reasoning","rawContent":"family reasoning","timestamp":"2026-06-01T10:00:01Z"}`,
		`{"type":"function_call","callId":"family-call","name":"shell","arguments":"{\"cmd\":\"go test\"}","timestamp":"2026-06-01T10:00:02Z"}`,
		`{"type":"function_call_result","callId":"family-call","name":"shell","status":"completed","output":{"type":"text","text":"ok"},"timestamp":"2026-06-01T10:00:03Z"}`,
		`{"type":"message","role":"assistant","content":"family response","timestamp":"2026-06-01T10:00:04Z"}`,
	}, "\n") + "\n"
	path := filepath.Join(t.TempDir(), "family-context.jsonl")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	return path
}
