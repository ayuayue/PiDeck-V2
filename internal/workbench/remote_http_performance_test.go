//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/core"
)

// Use the production authentication, router, UI handoff and JSON writer without
// opening a listener. Request/recorder construction and the fixture pump are timed.
func remoteHTTPFixture(tb testing.TB, history []turn) (*session, func(int, string) *httptest.ResponseRecorder) {
	tb.Helper()
	a, serve := remoteReadsFixture(tb)
	a.organization = core.NewSignalFunc(a.cx, sessionOrganization{}, nil)
	s := a.makeSession(sessionMeta{ID: "fixture-v1", Title: "Remote HTTP fixture"}, target{})
	s.loaded.Set(true)
	s.turns.Set(history)
	h := (&remoteHost{app: a, token: "fixture-token"}).handler()
	return s, func(before int, token string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/session/%s?before=%d", s.ID, before), nil)
		req.Header.Set("Authorization", "Bearer "+token)
		serve(func() { h.ServeHTTP(rec, req) })
		return rec
	}
}

func checkRemoteHTTPTranscript(tb testing.TB, s *session, before int, rec *httptest.ResponseRecorder) {
	tb.Helper()
	history := s.turns.GetUntracked()
	messages, cursor, truncated := remoteMessages(history, before)
	running := s.busyNow()
	if running && before <= 0 {
		messages = append(messages,
			remotewire.Message{Role: "thinking", Text: "live thinking", Turn: len(history) - 1},
			remotewire.Message{Role: "assistant", Text: "live answer", Turn: len(history) - 1})
	}
	want, err := json.Marshal(remotewire.Transcript{ID: s.ID, Title: s.title.GetUntracked(),
		Activity: &remotewire.SessionActivity{Delegations: remoteDelegations(history, s.liveTools.GetUntracked())},
		Messages: messages, Before: cursor, Truncated: truncated, Running: running})
	if err != nil {
		tb.Fatal(err)
	}
	if rec.Code != http.StatusOK || !bytes.Equal(bytes.TrimSpace(rec.Body.Bytes()), want) {
		tb.Fatalf("HTTP transcript differs from full history: status=%d bytes=%d/%d before=%d", rec.Code, rec.Body.Len(), len(want), before)
	}
	if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Content-Type") != "application/json; charset=utf-8" {
		tb.Fatal("HTTP transcript lost cache or content type headers")
	}
}

func TestRemoteHTTPTranscriptMatchesFullHistory(t *testing.T) {
	for _, running := range []bool{false, true} {
		for _, before := range []int{0, 25} {
			t.Run(fmt.Sprintf("running=%v/before=%d", running, before), func(t *testing.T) {
				history, live := remoteSnapshotFixture()
				s, request := remoteHTTPFixture(t, history)
				s.runningSig.Set(running)
				s.liveTools.Set(live)
				s.streamThinking.Set(" live thinking ")
				s.streamText.Set(" live answer ")
				check := func() { checkRemoteHTTPTranscript(t, s, before, request(before, "fixture-token")) }
				check() // Cold capture, then unchanged reuse.
				check()
				s.turns.UpdateTurn(history[len(history)-1].ID, func(current *turn) { current.Final = "changed tail" })
				check()
				s.turns.Update(func(ts []turn) []turn { ts[0].Steps[0].Tools[1].Output = "changed task"; return ts })
				check()
			})
		}
	}
}

func TestRemoteHTTPTranscriptRejectsUnauthorized(t *testing.T) {
	s, request := remoteHTTPFixture(t, remotePerformanceFixture(45))
	for _, token := range []string{"", "wrong-token"} {
		rec := request(0, token)
		if rec.Code != http.StatusUnauthorized || s.turns.remote != nil || bytes.Contains(rec.Body.Bytes(), []byte("fixture task")) {
			t.Fatalf("unauthorized request reached transcript: status=%d captured=%v", rec.Code, s.turns.remote != nil)
		}
	}
	checkRemoteHTTPTranscript(t, s, 0, request(0, "fixture-token"))
}

func BenchmarkRemoteTranscriptHTTP(b *testing.B) {
	for _, fixture := range []string{"sparse-v1", "dense-v1"} {
		counts := []int{500, 5_000, 50_000}
		if fixture == "dense-v1" {
			counts = counts[:2]
		}
		for _, count := range counts {
			b.Run(fmt.Sprintf("%s/turns=%d", fixture, count), func(b *testing.B) {
				for _, page := range []string{"latest", "older"} {
					for _, state := range []string{"unchanged", "tail-write", "full-write"} {
						b.Run(page+"/"+state, func(b *testing.B) {
							var history []turn
							if fixture == "dense-v1" {
								history = denseDelegationFixture(count, false)
							} else {
								history = remotePerformanceFixture(count)
							}
							tailID, tailFinal := history[count-1].ID, history[count-1].Final
							s, request := remoteHTTPFixture(b, history)
							before := 0
							if page == "older" {
								before = count - 20
							}
							rec := request(before, "fixture-token")
							checkRemoteHTTPTranscript(b, s, before, rec)
							b.ReportAllocs()
							b.ResetTimer()
							for i := 0; i < b.N; i++ {
								switch state {
								case "tail-write":
									s.turns.UpdateTurn(tailID, func(current *turn) { current.Final = tailFinal })
								case "full-write":
									s.turns.Set(history)
								}
								rec = request(before, "fixture-token")
							}
							b.StopTimer()
							checkRemoteHTTPTranscript(b, s, before, rec)
							b.ReportMetric(float64(rec.Body.Len()), "response-B")
						})
					}
				}
			})
		}
	}
}
