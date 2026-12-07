//go:build !js && !android && !ios

package workbench

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestHistoryMessageCollectionPreservesReplay(t *testing.T) {
	for _, count := range []int{0, 1, 255, 256, 257, 511, 512, 513, 1025, 4097} {
		t.Run(fmt.Sprintf("messages=%d", count), func(t *testing.T) {
			var body strings.Builder
			body.WriteString("{\"type\":\"thinking_level_change\",\"thinkingLevel\":\"high\"}\r\n")
			for i := 0; i < count; i++ {
				fmt.Fprintf(&body, "{\"type\":\"message\",\"id\":\"m%d\",\"message\":{\"timestamp\":5000,\"role\":\"assistant\",\"content\":\"正文 %d\",\"model\":\"fixture\",\"provider\":\"test\"}}\r\n", i, i)
				if i%64 == 0 {
					fmt.Fprintf(&body, "{\"type\":\"context_edit\",\"targetId\":\"m%d\",\"replacement\":{\"content\":\"edited\"}}\r\n", i)
					body.WriteString("{broken}\r\n{\"type\":\"future_record\"}\r\n\r\n")
				}
			}
			body.WriteString("{\"type\":\"model_change\",\"modelId\":\"last\",\"provider\":\"test\"}\r\n")
			body.WriteString("{\"type\":\"message\",\"id\":\"tail\",\"message\":{\"timestamp\":5000,\"role\":\"user\",\"content\":\"半")
			path := writeLines(t)
			if err := os.WriteFile(path, []byte(body.String()), 0o600); err != nil {
				t.Fatal(err)
			}
			check := func(start int64) historyEntry {
				t.Helper()
				var want historyEntry
				tail, err := readTail(path, start, func(line []byte) error {
					want.readLine(line)
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
				want.tail = tail
				got, err := readSessionMessages(path, start)
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("read from %d differs from line-by-line replay: %v", start, err)
				}
				if !reflect.DeepEqual(applyContextEdits(got.msgs, got.edits), applyContextEdits(want.msgs, want.edits)) {
					t.Fatal("edited projection differs from line-by-line replay")
				}
				return got
			}
			first := check(0)
			if len(first.msgs) != count || (count == 0 && first.msgs != nil) || first.model.ID != "last" || first.thinking != "high" {
				t.Fatalf("messages=%d nil=%v model=%q thinking=%q", len(first.msgs), first.msgs == nil, first.model.ID, first.thinking)
			}
			for i, msg := range first.msgs {
				if msg.EntryID != fmt.Sprintf("m%d", i) || msg.text() != fmt.Sprintf("正文 %d", i) {
					t.Fatalf("message %d lost its ID, content or order", i)
				}
			}
			f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			_, writeErr := f.WriteString("行\"}}\r\n")
			closeErr := f.Close()
			if writeErr != nil || closeErr != nil {
				t.Fatalf("complete tail: write=%v close=%v", writeErr, closeErr)
			}
			next := check(first.tail.Consumed)
			if len(next.msgs) != 1 || next.msgs[0].EntryID != "tail" || next.msgs[0].text() != "半行" {
				t.Fatal("completed tail was lost, duplicated or corrupted")
			}
			check(0)
		})
	}
}
