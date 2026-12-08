//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSessionHistoryContextCancellation(t *testing.T) {
	for _, cached := range []bool{false, true} {
		t.Run(map[bool]string{false: "miss", true: "hit"}[cached], func(t *testing.T) {
			isolatedHistoryCache(t)
			path := historyAppendFileFixture(t, 500, true)
			if cached {
				if _, err := sessionFileHistory(path); err != nil {
					t.Fatal(err)
				}
			}
			previous := sessionHistory.bytes
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			entry, err := sessionFileHistoryContext(ctx, path)
			if !errors.Is(err, context.Canceled) || len(entry.msgs) != 0 || entry.phone != nil {
				t.Fatalf("canceled read returned messages=%d phone=%v error=%v", len(entry.msgs), entry.phone != nil, err)
			}
			if sessionHistory.bytes != previous || len(sessionHistory.items) != map[bool]int{false: 0, true: 1}[cached] {
				t.Fatal("canceled read changed shared cache")
			}
		})
	}
	t.Run("expired-missing-file", func(t *testing.T) {
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()
		entry, err := readSessionMessagesContext(ctx, filepath.Join(t.TempDir(), "missing"), 0)
		if !errors.Is(err, context.DeadlineExceeded) || len(entry.msgs) != 0 {
			t.Fatalf("expired read returned messages=%d error=%v", len(entry.msgs), err)
		}
	})
	t.Run("complete-and-append", func(t *testing.T) {
		isolatedHistoryCache(t)
		path := historyAppendFileFixture(t, 500, true)
		for _, appendMore := range []bool{false, true} {
			if appendMore {
				appendLines(t, path, `{"type":"message","id":"new","message":{"role":"user","content":"appended"}}`)
			}
			entry, err := sessionFileHistoryContext(context.Background(), path)
			fresh, freshErr := readSessionMessages(path, 0)
			if err != nil || freshErr != nil || !reflect.DeepEqual(entry.msgs, fresh.msgs) ||
				!reflect.DeepEqual(entry.view, applyContextEdits(fresh.msgs, fresh.edits)) || entry.tail != fresh.tail {
				t.Fatalf("context read differs from complete replay: append=%v error=%v fresh=%v", appendMore, err, freshErr)
			}
		}
	})
}

func TestSessionTailCancellationStopsParsing(t *testing.T) {
	for _, longLine := range []bool{false, true} {
		t.Run(map[bool]string{false: "same-chunk", true: "multi-chunk"}[longLine], func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "history.jsonl")
			first := "first"
			if longLine {
				first = strings.Repeat("x", tailChunk+1)
			}
			if err := os.WriteFile(path, []byte(first+"\nsecond\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			_, err := readTailContext(ctx, path, 0, func(line []byte) error {
				calls++
				if calls == 1 && string(line) != first {
					t.Error("first complete line changed")
				}
				cancel()
				return nil
			})
			if !errors.Is(err, context.Canceled) || calls != 1 {
				t.Fatalf("canceled tail called parser %d times, error=%v; want once and context.Canceled", calls, err)
			}
		})
	}
}

func TestSessionHistoryCanceledPublicationPreservesCache(t *testing.T) {
	path := historyAppendFileFixture(t, 500, false)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, expired := range []bool{false, true} {
		t.Run(map[bool]string{false: "canceled", true: "expired"}[expired], func(t *testing.T) {
			cache := &sessionHistoryCache{items: map[string]historyEntry{}}
			original := historyEntry{msgs: []piMessage{{Role: "user", Content: []byte(`"original"`)}}}
			cache.put(path, info, original)
			beforeBytes, beforeOrder := cache.bytes, append([]string(nil), cache.order...)
			ctx, cancel := context.WithCancel(context.Background())
			want := error(context.Canceled)
			if expired {
				cancel()
				ctx, cancel = context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
				want = context.DeadlineExceeded
			}
			cancel()
			err := cache.putContext(ctx, path, info, historyEntry{msgs: []piMessage{{Role: "assistant"}}})
			got, ok := cache.get(path, info)
			if !errors.Is(err, want) || !ok || !reflect.DeepEqual(got.msgs, original.msgs) ||
				cache.bytes != beforeBytes || !reflect.DeepEqual(cache.order, beforeOrder) {
				t.Fatalf("canceled publication replaced prior entry: ok=%v messages=%v error=%v", ok, got.msgs, err)
			}
		})
	}
}
