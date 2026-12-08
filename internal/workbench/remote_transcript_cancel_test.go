//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/core"
)

func transcriptCancellationFixture(t *testing.T) (*app, *session, chan func()) {
	t.Helper()
	posts := make(chan func(), 4)
	cx := core.NewRoot(core.RootOptions{CheckCommits: true, Post: func(fn func()) { posts <- fn }})
	t.Cleanup(cx.Dispose)
	a := &app{cx: cx, byID: map[string]*session{},
		workspaces:   core.NewSignalFunc(cx, []*workspace{}, nil),
		organization: core.NewSignalFunc(cx, sessionOrganization{}, nil)}
	s := a.makeSession(sessionMeta{ID: "transcript-cancel", Title: "History"}, target{})
	a.byID[s.ID] = s
	return a, s, posts
}

func TestRemoteTranscriptRequestCancellation(t *testing.T) {
	for _, loaded := range []bool{false, true} {
		for _, mode := range []string{"completed", "already-canceled", "queued-cancel", "queued-deadline"} {
			t.Run(fmt.Sprintf("loaded=%v/%s", loaded, mode), func(t *testing.T) {
				isolatedHistoryCache(t)
				a, s, posts := transcriptCancellationFixture(t)
				s.File = filepath.Join(t.TempDir(), "history.jsonl")
				if err := os.WriteFile(s.File, []byte("{\"type\":\"message\",\"id\":\"user\",\"message\":{\"role\":\"user\",\"content\":\"question\"}}\n"), 0600); err != nil {
					t.Fatal(err)
				}
				s.loaded.Set(loaded)
				if loaded {
					s.turns.Set([]turn{{ID: "user", Prompt: "question"}})
				}
				limit := 5 * time.Second
				if mode == "queued-deadline" {
					limit = 100 * time.Millisecond
				}
				ctx, cancel := context.WithTimeout(context.Background(), limit)
				defer cancel()
				if mode == "already-canceled" {
					cancel()
				}
				req := httptest.NewRequest(http.MethodGet, "/api/session/"+s.ID, nil).WithContext(ctx)
				req.Header.Set("Authorization", "Bearer transcript-test-token")
				rec := httptest.NewRecorder()
				h := (&remoteHost{app: a, token: "transcript-test-token"}).handler()
				done := make(chan struct{})
				go func() { defer close(done); h.ServeHTTP(rec, req) }()
				await := func() {
					t.Helper()
					select {
					case <-done:
					case <-time.After(5 * time.Second):
						t.Fatal("transcript handler did not return")
					}
				}
				if mode == "already-canceled" {
					select {
					case <-done:
					case post := <-posts:
						t.Error("already canceled transcript posted UI work")
						post()
						await()
					case <-time.After(time.Second):
						t.Fatal("already canceled transcript did not return")
					}
				} else {
					var post func()
					select {
					case post = <-posts:
					case <-time.After(5 * time.Second):
						t.Fatal("transcript UI work was not posted")
					}
					if mode == "completed" {
						post()
						await()
					} else {
						if mode == "queued-cancel" {
							cancel()
						}
						select {
						case <-done:
							post()
						case <-time.After(time.Second):
							t.Error("canceled transcript waited for UI admission")
							post()
							await()
						}
					}
				}
				if mode == "completed" {
					var got remotewire.Transcript
					if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK || got.ID != s.ID || len(got.Messages) != 1 || got.Messages[0].Text != "question" {
						t.Fatalf("transcript response=%d %q, error=%v", rec.Code, rec.Body.String(), err)
					}
				} else {
					if rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "" {
						t.Errorf("canceled transcript wrote response: %d %q", rec.Code, rec.Body.String())
					}
					if s.turns.remote != nil || len(sessionHistory.items) != 0 {
						t.Error("canceled queued transcript captured history or populated file cache")
					}
				}
			})
		}
	}
}

func TestRemoteTranscriptNativePublicationCancellation(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		t.Run(fmt.Sprintf("canceled=%v", canceled), func(t *testing.T) {
			a, s, posts := transcriptCancellationFixture(t)
			path := filepath.Join(t.TempDir(), "native.jsonl")
			data := `{"type":"user","uuid":"native-user","sessionId":"fixture","cwd":"/fixture","timestamp":"2026-01-01T00:00:00Z","message":{"role":"user","content":"native question"}}` + "\n"
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			s.nativeRef = &nativeAgentSession{source: "claude", path: path}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			req := httptest.NewRequest(http.MethodGet, "/api/session/"+s.ID, nil).WithContext(ctx)
			req.Header.Set("Authorization", "Bearer transcript-test-token")
			rec := httptest.NewRecorder()
			h := (&remoteHost{app: a, token: "transcript-test-token"}).handler()
			done := make(chan struct{})
			go func() { defer close(done); h.ServeHTTP(rec, req) }()
			select {
			case post := <-posts:
				post()
			case <-time.After(5 * time.Second):
				t.Fatal("native capture was not posted")
			}
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("native transcript did not return")
			}
			var got remotewire.Transcript
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got.Messages) != 1 || got.Messages[0].Text != "native question" {
				t.Fatalf("native response=%q, error=%v", rec.Body.String(), err)
			}
			if canceled {
				cancel() // Response completed; the deferred UI publication has not run.
			}
			select {
			case publish := <-posts:
				publish()
			default:
				t.Fatal("native history publication was not queued")
			}
			if s.loaded.GetUntracked() == canceled || (len(s.turns.GetUntracked()) != 0) == canceled {
				t.Fatalf("native publication: canceled=%v loaded=%v turns=%d", canceled, s.loaded.GetUntracked(), len(s.turns.GetUntracked()))
			}
		})
	}
}
