//go:build !js && !android && !ios

package workbench

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestSessionHistoryAppendPreservesEditedProjection(t *testing.T) {
	path := writeLines(t,
		`{"type":"message","id":"u","message":{"timestamp":5000,"role":"user","content":"original"}}`,
		`{"type":"message","id":"a","message":{"timestamp":5000,"role":"assistant","content":"answer"}}`,
		`{"type":"context_edit","targetId":"u","replacement":{"content":"edited"}}`,
		`{"type":"context_edit","targetId":"a","replacement":null}`,
		`{"type":"context_edit","targetId":"future","replacement":{"content":"future edit"}}`,
		`{"type":"context_edit","targetId":"bad","replacement":42}`,
	)
	check := func(t *testing.T) historyEntry {
		t.Helper()
		got, err := sessionFileHistory(path)
		if err != nil {
			t.Fatal(err)
		}
		fresh, err := readSessionMessages(path, 0)
		if err != nil {
			t.Fatal(err)
		}
		want := applyContextEdits(fresh.msgs, fresh.edits)
		if !reflect.DeepEqual(got.msgs, fresh.msgs) || !reflect.DeepEqual(got.view, want) ||
			!reflect.DeepEqual(got.edits, fresh.edits) || got.model != fresh.model || got.thinking != fresh.thinking || got.tail != fresh.tail {
			t.Fatal("cached append differs from a complete file replay")
		}
		if !reflect.DeepEqual(got.phone(), turnsFromMessages(want[max(0, len(want)-4000):])) {
			t.Fatal("phone projection differs from a complete file replay")
		}
		return got
	}
	first := check(t)
	oldView, err := json.Marshal(first.view)
	if err != nil {
		t.Fatal(err)
	}
	oldPhone, err := json.Marshal(first.phone())
	if err != nil {
		t.Fatal(err)
	}
	stages := []struct {
		name  string
		lines []string
	}{
		{"ordinary append", []string{`{"type":"message","id":"next","message":{"timestamp":5000,"role":"user","content":"next"}}`}},
		{"old edits also apply to new matching IDs", []string{
			`{"type":"message","id":"future","message":{"timestamp":5000,"role":"user","content":"before edit"}}`,
			`{"type":"message","id":"a","message":{"timestamp":5000,"role":"assistant","content":"excluded duplicate"}}`,
			`{"type":"message","id":"bad","message":{"timestamp":5000,"role":"assistant","content":"kept"}}`,
		}},
		{"settings only", []string{
			`{"type":"model_change","provider":"fixture","modelId":"new"}`,
			`{"type":"thinking_level_change","thinkingLevel":"high"}`,
		}},
		{"new edits can restore or replace the prefix", []string{
			`{"type":"context_edit","targetId":"u","replacement":null}`,
			`{"type":"context_edit","targetId":"a","replacement":{"content":"restored"}}`,
			`{"type":"context_edit","targetId":"future","replacement":{"content":"new future"}}`,
		}},
		{"ordinary append after new edits", []string{`{"type":"message","id":"last","message":{"timestamp":5000,"role":"user","content":"last"}}`}},
	}
	for _, stage := range stages {
		t.Run(stage.name, func(t *testing.T) {
			appendLines(t, path, stage.lines...)
			check(t)
		})
	}
	view, _ := json.Marshal(first.view)
	phone, _ := json.Marshal(first.phone())
	if string(view) != string(oldView) || string(phone) != string(oldPhone) {
		t.Fatal("append changed an earlier cached view or phone projection")
	}
	if err := os.WriteFile(path, []byte("{\"type\":\"message\",\"id\":\"replacement\",\"message\":{\"timestamp\":5000,\"role\":\"user\",\"content\":\"rewritten\"}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	check(t)
}

func TestSessionHistoryAppendKeepsEmptyEditedView(t *testing.T) {
	path := writeLines(t,
		`{"type":"message","id":"u","message":{"timestamp":5000,"role":"user","content":"excluded"}}`,
		`{"type":"context_edit","targetId":"u","replacement":null}`,
	)
	first, err := sessionFileHistory(path)
	if err != nil || len(first.view) != 0 {
		t.Fatalf("first view length=%d err=%v", len(first.view), err)
	}
	appendLines(t, path, `{"type":"message","id":"u","message":{"timestamp":5000,"role":"user","content":"also excluded"}}`)
	next, err := sessionFileHistory(path)
	if err != nil || len(next.view) != 0 || len(next.msgs) != 2 || next.view == nil {
		t.Fatalf("appended view length=%d messages=%d nil=%v err=%v", len(next.view), len(next.msgs), next.view == nil, err)
	}
}

func historyAppendFileFixture(tb testing.TB, count int, edited bool) string {
	tb.Helper()
	path := messageDecodeFileFixture(tb, count)
	if edited {
		raw, err := os.ReadFile(path)
		if err != nil {
			tb.Fatal(err)
		}
		var body strings.Builder
		body.Write(raw)
		for i := 0; i < count; i++ {
			fmt.Fprintf(&body, "{\"type\":\"context_edit\",\"targetId\":\"u%d\",\"replacement\":{\"content\":[{\"type\":\"text\",\"text\":%q}]}}\n", i, strings.Repeat("edited context ", 32))
		}
		if err := os.WriteFile(path, []byte(body.String()), 0o600); err != nil {
			tb.Fatal(err)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(raw))
	if edited {
		want := map[int]string{
			500:  "4cf2e3ec6daae00b3c2dde6cc4067ecfd751bb2678c9981378a2745ad2ce76da",
			1000: "1997aac681da3e97365c26f25c67711b4da8262417f0dbe6c42250639e5c815f",
		}[count]
		if sum != want {
			tb.Fatalf("history-append-v1 fixture hash changed: %s", sum)
		}
	}
	tb.Logf("history-append-v1 turns=%d edited=%v prefix-bytes=%d sha256=%s", count, edited, len(raw), sum)
	return path
}

func BenchmarkSessionHistoryAppend(b *testing.B) {
	for _, count := range []int{500, 1000} {
		for _, edited := range []bool{false, true} {
			b.Run(fmt.Sprintf("turns=%d/edited=%v", count, edited), func(b *testing.B) {
				path := historyAppendFileFixture(b, count, edited)
				prefix, err := sessionFileHistory(path)
				if err != nil {
					b.Fatal(err)
				}
				prefix.phone()
				info, err := os.Stat(path)
				if err != nil {
					b.Fatal(err)
				}
				f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
				if err != nil {
					b.Fatal(err)
				}
				_, writeErr := f.WriteString("{\"type\":\"message\",\"id\":\"tail\",\"message\":{\"timestamp\":5000,\"role\":\"user\",\"content\":\"tail question\"}}\n")
				closeErr := f.Close()
				if writeErr != nil || closeErr != nil {
					b.Fatalf("append errors: write=%v close=%v", writeErr, closeErr)
				}
				fresh, err := readSessionMessages(path, 0)
				if err != nil {
					b.Fatal(err)
				}
				want := applyContextEdits(fresh.msgs, fresh.edits)
				wantPhone := turnsFromMessages(want[max(0, len(want)-4000):])
				for _, stage := range []string{"history", "phone"} {
					b.Run(stage, func(b *testing.B) {
						var got historyEntry
						b.ReportAllocs()
						b.ResetTimer()
						for i := 0; i < b.N; i++ {
							// Restore one immutable prefix; file writes are outside the timer.
							sessionHistory.put(path, info, prefix)
							got, err = sessionFileHistory(path)
							if err != nil {
								b.Fatal(err)
							}
							if stage == "phone" {
								remotePerformanceSink = got.phone()
							}
						}
						b.StopTimer()
						if !reflect.DeepEqual(got.view, want) || !reflect.DeepEqual(got.phone(), wantPhone) {
							b.Fatal("append projection differs from full replay")
						}
					})
				}
			})
		}
	}
}
