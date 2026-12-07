//go:build !js && !android && !ios

package workbench

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// These serial tests own the cache pointer and restore it before returning.
func isolatedHistoryCache(tb testing.TB) {
	tb.Helper()
	previous := sessionHistory
	sessionHistory = &sessionHistoryCache{items: map[string]historyEntry{}}
	tb.Cleanup(func() { sessionHistory = previous })
}

func TestSessionHistoryFirstPublicationAndReuse(t *testing.T) {
	for _, edited := range []bool{false, true} {
		t.Run(fmt.Sprintf("edited=%v", edited), func(t *testing.T) {
			isolatedHistoryCache(t)
			path := historyAppendFileFixture(t, 500, edited)
			fresh, err := readSessionMessages(path, 0)
			if err != nil {
				t.Fatal(err)
			}
			want := applyContextEdits(fresh.msgs, fresh.edits)
			wantPhone := turnsFromMessages(want)
			first, err := sessionFileHistory(path)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(first.msgs, fresh.msgs) || !reflect.DeepEqual(first.view, want) ||
				!reflect.DeepEqual(first.edits, fresh.edits) || first.tail != fresh.tail {
				t.Fatal("first published history differs from complete replay")
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			published, ok := sessionHistory.get(path, info)
			if !ok || &published.msgs[0] != &first.msgs[0] || sessionHistory.bytes != info.Size() || len(sessionHistory.order) != 1 {
				t.Fatal("first read did not publish one file version")
			}
			phone, err := readSessionTurns(path)
			if err != nil || !reflect.DeepEqual(phone, wantPhone) {
				t.Fatalf("first phone read differs from complete replay: %v", err)
			}
			again, err := sessionFileHistory(path)
			if err != nil || &again.view[0] != &first.view[0] || &again.phone()[0] != &phone[0] {
				t.Fatalf("unchanged read did not reuse view and phone: %v", err)
			}
			oldPhone, err := json.Marshal(phone)
			if err != nil {
				t.Fatal(err)
			}
			appendLines(t, path, `{"type":"message","id":"new-user","message":{"timestamp":5000,"role":"user","content":"new question"}}`)
			next, err := readSessionTurns(path)
			if err != nil || len(next) != len(phone)+1 || next[len(next)-1].Prompt != "new question" {
				t.Fatalf("appended phone read length=%d, want %d, error=%v", len(next), len(phone)+1, err)
			}
			stillOld, err := json.Marshal(phone)
			if err != nil || string(stillOld) != string(oldPhone) {
				t.Fatal("later publication changed an earlier phone snapshot")
			}
			missing := filepath.Join(t.TempDir(), "missing.jsonl")
			if _, err := readSessionTurns(missing); !os.IsNotExist(err) {
				t.Fatalf("missing file error=%v, want not-exist", err)
			}
			if _, ok := sessionHistory.previous(missing); ok {
				t.Fatal("failed read published a cache entry")
			}
		})
	}
}

func TestSessionHistoryPhoneMessageWindow(t *testing.T) {
	isolatedHistoryCache(t)
	path := messageDecodeFileFixture(t, 1000)
	appendLines(t, path, `{"type":"message","id":"last-user","message":{"timestamp":5000,"role":"user","content":"outside original window"}}`)
	fresh, err := readSessionMessages(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	got, err := readSessionTurns(path)
	want := turnsFromMessages(fresh.msgs[1:])
	if err != nil || len(fresh.msgs) != 4001 || !reflect.DeepEqual(got, want) {
		t.Fatalf("phone window differs from last 4000 messages: messages=%d error=%v", len(fresh.msgs), err)
	}
	if got[0].Prompt == fresh.msgs[0].text() || got[len(got)-1].Prompt != "outside original window" {
		t.Fatal("phone window retained the dropped prompt or lost the newest prompt")
	}
}

func BenchmarkSessionHistoryPublication(b *testing.B) {
	isolatedHistoryCache(b)
	for _, count := range []int{500, 1000} {
		for _, edited := range []bool{false, true} {
			b.Run(fmt.Sprintf("turns=%d/edited=%v", count, edited), func(b *testing.B) {
				path := historyAppendFileFixture(b, count, edited)
				fresh, err := readSessionMessages(path, 0)
				if err != nil {
					b.Fatal(err)
				}
				want := applyContextEdits(fresh.msgs, fresh.edits)
				wantPhone := turnsFromMessages(want[max(0, len(want)-4000):])
				for _, state := range []string{"miss-history", "miss-phone", "hit-history", "hit-phone"} {
					b.Run(state, func(b *testing.B) {
						sessionHistory = &sessionHistoryCache{items: map[string]historyEntry{}}
						if _, err := readSessionTurns(path); err != nil {
							b.Fatal(err)
						}
						var got historyEntry
						var phone []turn
						b.ReportAllocs()
						b.ResetTimer()
						for i := 0; i < b.N; i++ {
							if state == "miss-history" || state == "miss-phone" {
								// Reset costs are timed; files and OS buffers remain warm.
								sessionHistory = &sessionHistoryCache{items: map[string]historyEntry{}}
							}
							if state == "miss-phone" || state == "hit-phone" {
								phone, err = readSessionTurns(path)
								remotePerformanceSink = phone
							} else {
								got, err = sessionFileHistory(path)
								remotePerformanceSink = got.view
							}
							if err != nil {
								b.Fatal(err)
							}
						}
						b.StopTimer()
						if state == "miss-phone" || state == "hit-phone" {
							if !reflect.DeepEqual(phone, wantPhone) {
								b.Fatal("phone entry point differs from complete replay")
							}
						} else if !reflect.DeepEqual(got.view, want) || !reflect.DeepEqual(got.phone(), wantPhone) {
							b.Fatal("published history differs from complete replay")
						}
					})
				}
			})
		}
	}
}
