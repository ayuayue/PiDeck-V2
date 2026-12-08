//go:build !js && !android && !ios

package workbench

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

// remotePerformanceFixture is a synthetic, already-loaded text transcript,
// not an imported session or a sample of user data. Keep v1 stable so paired
// measurements exercise identical content, including an off-page delegation.
func remotePerformanceFixture(count int) []turn {
	turns := make([]turn, count)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range turns {
		answer := fmt.Sprintf("回答 %06d: %s", i, strings.Repeat("result ", 64))
		turns[i] = turn{
			ID:     fmt.Sprintf("turn-%06d", i),
			Prompt: fmt.Sprintf("问题 %06d: %s", i, strings.Repeat("context ", 32)),
			Start:  start.Add(time.Duration(i) * time.Second), Status: chat.Completed,
			Steps: []turnStep{{
				Thinking: strings.Repeat("reason ", 32), Text: answer,
				Tools: []toolRun{{
					CallID: fmt.Sprintf("read-%06d", i), Name: "read", Action: "读取", Detail: "fixture.txt",
					Output: strings.Repeat("file content\n", 32), Status: chat.Completed,
				}},
			}},
			Final: answer,
		}
	}
	if count > 0 {
		turns[0].Steps[0].Tools = append(turns[0].Steps[0].Tools, toolRun{
			CallID: "old-delegation", Name: "Agent", Action: "子代理", Detail: "fixture task",
			Output: "fixture completed", Status: chat.Completed,
		})
	}
	return turns
}

func remotePerformanceHash(tb testing.TB, turns []turn) string {
	tb.Helper()
	h := sha256.New()
	enc := json.NewEncoder(h)
	for _, turn := range turns {
		if err := enc.Encode(turn); err != nil {
			tb.Fatal(err)
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// This composes the loaded transcript's data stages. It deliberately excludes
// UI dispatch, file loading, HTTP transport and client rendering; it is not an
// end-to-end request benchmark. Keep the stages in sync with remoteTranscript.
func remotePerformancePipeline(turns []turn, before int) ([]byte, error) {
	snapshot := snapshotRemoteTranscript(turns, before)
	activity := remotewire.SessionActivity{Delegations: snapshot.delegations(nil)}
	messages, cursor, truncated := snapshot.messages()
	return json.Marshal(remotewire.Transcript{
		ID: "fixture-v1", Title: "Remote performance fixture v1", Activity: &activity,
		Messages: messages, Before: cursor, Truncated: truncated,
	})
}

func checkRemotePerformancePage(tb testing.TB, turns []turn, before int) {
	tb.Helper()
	data, err := remotePerformancePipeline(turns, before)
	if err != nil {
		tb.Fatal(err)
	}
	var transcript remotewire.Transcript
	if err := json.Unmarshal(data, &transcript); err != nil {
		tb.Fatal(err)
	}
	end := before
	if end <= 0 || end > len(turns) {
		end = len(turns)
	}
	start := max(0, end-20)
	wantCount := (end - start) * 4 // user, thinking, read, assistant
	if start == 0 && end > 0 {
		wantCount++ // the old delegation remains a visible tool on its own page
	}
	if transcript.Before != start || transcript.Truncated || len(transcript.Messages) != wantCount {
		tb.Fatalf("page before=%d: cursor=%d truncated=%v messages=%d; want %d, false, %d",
			before, transcript.Before, transcript.Truncated, len(transcript.Messages), start, wantCount)
	}
	index := 0
	for i := start; i < end; i++ {
		for _, role := range []string{"user", "thinking", "tool", "assistant"} {
			message := transcript.Messages[index]
			index++
			if message.Turn != i || message.Role != role {
				tb.Fatalf("message %d: turn=%d role=%q; want %d %q", index-1, message.Turn, message.Role, i, role)
			}
			var want string
			switch role {
			case "user":
				want = strings.TrimSpace(turns[i].Prompt)
			case "thinking":
				want = strings.TrimSpace(turns[i].Steps[0].Thinking)
			case "tool":
				want = "读取 fixture.txt"
				if message.Tool == nil || message.Tool.Name != "read" || message.Tool.Status != "done" ||
					message.Tool.Output != strings.TrimSpace(turns[i].Steps[0].Tools[0].Output) {
					tb.Fatalf("turn %d lost read tool data: %+v", i, message.Tool)
				}
			case "assistant":
				want = strings.TrimSpace(turns[i].Final)
			}
			if message.Text != want {
				tb.Fatalf("turn %d %s text changed", i, role)
			}
			if i == 0 && role == "tool" {
				delegation := transcript.Messages[index]
				index++
				if delegation.Turn != 0 || delegation.Role != "tool" || delegation.Text != "子代理 fixture task" {
					tb.Fatalf("old delegation tool changed: %+v", delegation)
				}
			}
		}
	}
	if transcript.Activity == nil || len(transcript.Activity.Delegations) != 1 {
		tb.Fatal("off-page delegation missing")
	}
	d := transcript.Activity.Delegations[0]
	if d.ID != "old-delegation" || d.Turn != 0 || d.State != "completed" || d.Name != "fixture task" {
		tb.Fatalf("off-page delegation changed: %+v", d)
	}
}

func TestRemotePerformanceFixture(t *testing.T) {
	for _, fixture := range []struct {
		count int
		hash  string
	}{
		{500, "86ee521f1c2968317b9c599cecfdf2e34a0fe8f3fd66f093ca975dcf476684cd"},
		{5_000, "fa3aa285522a53d1a3b2aa495bae7d3f6ed4aae07bb861d1c620103518a3c466"},
		{50_000, "0e6816a59b1904b23269706f72ddbc5c06a24e536a4e73b83902a95c506849ff"},
	} {
		t.Run(fmt.Sprint(fixture.count), func(t *testing.T) {
			turns := remotePerformanceFixture(fixture.count)
			hash := remotePerformanceHash(t, turns)
			t.Logf("fixture=v1 turns=%d sha256=%s", fixture.count, hash)
			if hash != fixture.hash {
				t.Fatalf("fixture changed: want sha256=%s; version and rebaseline intentional changes", fixture.hash)
			}
			checkRemotePerformancePage(t, turns, 0)
			checkRemotePerformancePage(t, turns, fixture.count-20)
		})
	}
	// Traverse to the beginning, including a short first page and invalid
	// cursors. The larger cases above exercise the scaling boundary.
	turns := remotePerformanceFixture(41)
	for _, before := range []int{0, 21, 1, -1, 42} {
		checkRemotePerformancePage(t, turns, before)
	}
}

var remotePerformanceSink any

func BenchmarkRemoteTranscriptLoaded(b *testing.B) {
	for _, count := range []int{500, 5_000, 50_000} {
		b.Run(fmt.Sprintf("turns=%d", count), func(b *testing.B) {
			turns := remotePerformanceFixture(count)
			b.Run("clone", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					remotePerformanceSink = cloneTranscriptTurns(turns)
				}
			})
			b.Run("snapshot", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					remotePerformanceSink = snapshotRemoteTranscript(turns, 0)
				}
			})
			b.Run("delegations", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					remotePerformanceSink = remoteDelegations(turns, nil)
				}
			})
			for _, page := range []struct {
				name   string
				before int
			}{{"latest", 0}, {"older", count - 20}} {
				b.Run(page.name, func(b *testing.B) {
					checkRemotePerformancePage(b, turns, page.before)
					b.Run("page", func(b *testing.B) {
						b.ReportAllocs()
						b.ResetTimer()
						for i := 0; i < b.N; i++ {
							messages, _, _ := remoteMessages(turns, page.before)
							remotePerformanceSink = messages
						}
					})
					b.Run("pipeline", func(b *testing.B) {
						b.ReportAllocs()
						b.ResetTimer()
						for i := 0; i < b.N; i++ {
							data, err := remotePerformancePipeline(turns, page.before)
							if err != nil {
								b.Fatal(err)
							}
							remotePerformanceSink = data
						}
					})
				})
			}
		})
	}
}
