//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/ui/chat"

	"example.com/pideck/internal/remotewire"
)

func continuationProjectionFixture(id string) turn {
	return turn{ID: id, sourceEntryID: "native-" + id, sourcePrompt: "原生交接包装\n用户原文",
		Prompt: "用户原文", Final: "回答与工具结果", Status: chat.Completed,
		Start:  time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		End:    time.Date(2026, 12, 1, 10, 0, 1, 0, time.UTC),
		Images: []remotewire.Image{{Name: "图.png", MimeType: "image/png", Data: []byte{1, 2, 3}}},
		Steps: []turnStep{{ID: "step-" + id, Thinking: "已显示的推理", Text: "原始正文 <tag> & 内容",
			Subagents: []piSubagentNotice{{RunID: "child-1", Status: "completed", SessionValue: "child.jsonl"}},
			Tools: []toolRun{{CallID: "call-1", Name: "subagent", Output: "完整输出\n末行", Diff: "+新增\n-删除",
				filePaths: []string{"/project/source.go"}, Subagent: &piSubagentInfo{AsyncID: "child-1"},
				Images: []remotewire.Image{{Name: "结果.png", Data: []byte{4, 5}}},
				NestedRuns: []toolRun{{CallID: "nested", Name: "ask_question", filePaths: []string{"/project/detail.txt"},
					Ask: &askToolResult{Questions: []askQuestion{{ID: "q1", Type: askInput, Question: "选择"}},
						Answers: []askAnswerWire{{ID: "q1", Type: askInput, Value: "继续"}}}}}}}}},
	}
}

func projectionFile(st *store, sessionID, segmentID string) string {
	return filepath.Join(st.dir, "session-continuations", continuationProjectionPath(sessionID, segmentID))
}

func TestSessionContinuationProjectionRoundTripAndPages(t *testing.T) {
	st := &store{dir: t.TempDir()}
	var originals []turn
	for i := 1; i <= 3; i++ {
		original := continuationProjectionFixture(fmt.Sprintf("t%d", i))
		originals = append(originals, original)
		if cursor, err := st.appendContinuationTurn("逻辑会话", "s1", original); err != nil || cursor.Sequence != uint64(i) {
			t.Fatalf("append %d = %+v, %v", i, cursor, err)
		}
	}
	page, err := st.readContinuationTurns("逻辑会话", "s1", continuationProjectionCursor{}, 2)
	if err != nil || !page.More || page.Next.Sequence != 2 || !reflect.DeepEqual(page.Turns, originals[:2]) {
		t.Fatalf("first page did not retain the full display snapshot: %+v, %v", page, err)
	}
	reopened := &store{dir: st.dir}
	next, err := reopened.readContinuationTurns("逻辑会话", "s1", page.Next, 2)
	if err != nil || next.More || next.Next.Sequence != 3 || !reflect.DeepEqual(next.Turns, originals[2:]) {
		t.Fatalf("restart page = %+v, %v", next, err)
	}
	empty, err := reopened.readContinuationTurns("逻辑会话", "s1", next.Next, 2)
	if err != nil || empty.More || len(empty.Turns) != 0 || empty.Next != next.Next {
		t.Fatalf("end page = %+v, %v", empty, err)
	}
	info, err := os.Stat(projectionFile(st, "逻辑会话", "s1"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("journal permissions = %o, want 600", info.Mode().Perm())
	}
}

func TestSessionContinuationProjectionLargeToolOutputIsReferencedWithoutTrimming(t *testing.T) {
	st := &store{dir: t.TempDir()}
	first := continuationProjectionFixture("small")
	large := continuationProjectionFixture("large")
	large.Steps[0].Tools[0].Output = strings.Repeat("多行✅\n", continuationRecordBytes/len("多行✅\n")+1)
	for _, original := range []turn{first, large} {
		if _, err := st.appendContinuationTurn("logical", "s1", original); err != nil {
			t.Fatal(err)
		}
	}
	journal, err := os.ReadFile(projectionFile(st, "logical", "s1"))
	if err != nil || len(journal) > continuationInlineBytes {
		t.Fatalf("large output was inlined into the journal: %d, %v", len(journal), err)
	}
	var record continuationProjectionRecord
	lines := bytes.Split(bytes.TrimSpace(journal), []byte{'\n'})
	if err := json.Unmarshal(lines[1], &record); err != nil || !record.External || record.Bytes <= continuationRecordBytes {
		t.Fatalf("large reference = %+v, %v", record, err)
	}
	page, err := st.readContinuationTurns("logical", "s1", continuationProjectionCursor{}, 1)
	if err != nil || !reflect.DeepEqual(page.Turns, []turn{first}) {
		t.Fatalf("first page = %+v, %v", page, err)
	}
	reopened := &store{dir: st.dir}
	next, err := reopened.readContinuationTurns("logical", "s1", page.Next, 1)
	if err != nil || len(next.Turns) != 1 || !reflect.DeepEqual(next.Turns[0], large) {
		t.Fatalf("large snapshot did not round-trip intact: turns=%d err=%v", len(next.Turns), err)
	}
	if next.More {
		t.Fatal("large last turn left another page")
	}
}

func TestSessionContinuationProjectionRetriesAreIdempotentAndFrozen(t *testing.T) {
	st := &store{dir: t.TempDir()}
	original := continuationProjectionFixture("t1")
	cursor, err := st.appendContinuationTurn("logical", "s1", original)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(projectionFile(st, "logical", "s1"))
	for _, writer := range []*store{st, {dir: st.dir}} {
		if got, err := writer.appendContinuationTurn("logical", "s1", original); err != nil || got != cursor {
			t.Fatalf("retry = %+v, %v; want original cursor", got, err)
		}
	}
	changed := original
	changed.Final = "不能改写已封存的结果"
	if _, err := st.appendContinuationTurn("logical", "s1", changed); !errors.Is(err, errContinuationConflict) {
		t.Fatalf("changed turn = %v; want conflict", err)
	}
	after, _ := os.ReadFile(projectionFile(st, "logical", "s1"))
	if !bytes.Equal(before, after) {
		t.Fatal("retry or conflict changed committed bytes")
	}
	if _, err := st.appendContinuationTurn("logical", "s2", changed); err != nil {
		t.Fatalf("independent segment with its own turn identity was rejected: %v", err)
	}
	page, err := st.readContinuationTurns("logical", "s2", continuationProjectionCursor{}, 1)
	if err != nil || !reflect.DeepEqual(page.Turns, []turn{changed}) {
		t.Fatalf("second segment = %+v, %v", page, err)
	}
}

func TestSessionContinuationProjectionConcurrentWritersCommitEachTurnOnce(t *testing.T) {
	st := &store{dir: t.TempDir()}
	var wg sync.WaitGroup
	failures := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := st.appendContinuationTurn("logical", "s1", continuationProjectionFixture(fmt.Sprintf("t%d", i%8)))
			if err != nil {
				failures <- err
			}
		}(i)
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Error(err)
	}
	page, err := st.readContinuationTurns("logical", "s1", continuationProjectionCursor{}, 16)
	if err != nil || len(page.Turns) != 8 || page.Next.Sequence != 8 || page.More {
		t.Fatalf("concurrent results = %+v, %v", page, err)
	}
}

func TestSessionContinuationProjectionPartialTailPreservesReadablePrefix(t *testing.T) {
	st := &store{dir: t.TempDir()}
	original := continuationProjectionFixture("t1")
	if _, err := st.appendContinuationTurn("logical", "s1", original); err != nil {
		t.Fatal(err)
	}
	path := projectionFile(st, "logical", "s1")
	before, _ := os.ReadFile(path)
	damaged := append(before, []byte(`{"version":1`)...)
	if err := os.WriteFile(path, damaged, 0o600); err != nil {
		t.Fatal(err)
	}
	page, err := st.readContinuationTurns("logical", "s1", continuationProjectionCursor{}, 10)
	if !errors.Is(err, errContinuationPartial) || !reflect.DeepEqual(page.Turns, []turn{original}) || page.Next.Sequence != 1 || !page.More {
		t.Fatalf("damaged tail = %+v, %v", page, err)
	}
	if _, err := st.appendContinuationTurn("logical", "s1", continuationProjectionFixture("t2")); !errors.Is(err, errContinuationPartial) {
		t.Fatalf("append past damaged tail = %v", err)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(after, damaged) {
		t.Fatal("incomplete tail was truncated or appended over")
	}
}

func TestSessionContinuationProjectionRejectsCorruptRecordsWithoutOverwriting(t *testing.T) {
	cases := map[string]func(*continuationProjectionRecord){
		"future version": func(r *continuationProjectionRecord) { r.Version = 2 },
		"wrong logical":  func(r *continuationProjectionRecord) { r.SessionID = "other" },
		"wrong segment":  func(r *continuationProjectionRecord) { r.SegmentID = "other" },
		"wrong sequence": func(r *continuationProjectionRecord) { r.Sequence = 50 },
		"bad checksum":   func(r *continuationProjectionRecord) { r.Hash = strings.Repeat("0", 64) },
		"duplicate turn": func(r *continuationProjectionRecord) {},
		"wrong body identity": func(r *continuationProjectionRecord) {
			r.Turn = bytes.Replace(r.Turn, []byte(`"ID":"t1"`), []byte(`"ID":"other"`), 1)
			r.Bytes, r.Hash = int64(len(r.Turn)), continuationContentHash(r.Turn)
		},
		"unknown body fields": func(r *continuationProjectionRecord) {
			r.Turn = append(bytes.TrimSuffix(r.Turn, []byte("}")), []byte(`,"future":true}`)...)
			r.Bytes, r.Hash = int64(len(r.Turn)), continuationContentHash(r.Turn)
		},
		"invalid blob": func(r *continuationProjectionRecord) { r.External, r.Turn, r.Hash = true, nil, "../outside" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			st := &store{dir: t.TempDir()}
			original := continuationProjectionFixture("t1")
			if _, err := st.appendContinuationTurn("logical", "s1", original); err != nil {
				t.Fatal(err)
			}
			path := projectionFile(st, "logical", "s1")
			first, _ := os.ReadFile(path)
			var bad continuationProjectionRecord
			if err := json.Unmarshal(bytes.TrimSpace(first), &bad); err != nil {
				t.Fatal(err)
			}
			bad.Sequence = 2
			mutate(&bad)
			raw, err := json.Marshal(bad)
			if err != nil {
				t.Fatal(err)
			}
			damaged := append(append([]byte(nil), first...), append(raw, '\n')...)
			if err := os.WriteFile(path, damaged, 0o600); err != nil {
				t.Fatal(err)
			}
			page, err := st.readContinuationTurns("logical", "s1", continuationProjectionCursor{}, 5)
			if err == nil || !reflect.DeepEqual(page.Turns, []turn{original}) || page.Next.Sequence != 1 {
				t.Fatalf("bad record = %+v, %v", page, err)
			}
			if name == "future version" && !errors.Is(err, errContinuationVersion) {
				t.Fatalf("future version = %v", err)
			}
			if _, err := st.appendContinuationTurn("logical", "s1", continuationProjectionFixture("t3")); err == nil {
				t.Fatal("writer appended past an invalid record")
			}
			after, _ := os.ReadFile(path)
			if !bytes.Equal(after, damaged) {
				t.Fatal("invalid record was overwritten")
			}
		})
	}
}

func TestSessionContinuationProjectionBlobFailureIsLocalToRequestedPage(t *testing.T) {
	for _, failure := range []string{"missing", "checksum"} {
		t.Run(failure, func(t *testing.T) {
			st := &store{dir: t.TempDir()}
			first, large := continuationProjectionFixture("t1"), continuationProjectionFixture("t2")
			large.Final = strings.Repeat("x", continuationInlineBytes+1)
			for _, original := range []turn{first, large} {
				if _, err := st.appendContinuationTurn("logical", "s1", original); err != nil {
					t.Fatal(err)
				}
			}
			raw, _ := json.Marshal(snapshotContinuationTurn(large))
			path := filepath.Join(st.dir, "session-continuations", continuationBlobPath("logical", continuationContentHash(raw)))
			if failure == "missing" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			} else {
				raw = bytes.Replace(raw, []byte("xxxxx"), []byte("yyyyy"), 1)
				if err := os.WriteFile(path, raw, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			page, err := st.readContinuationTurns("logical", "s1", continuationProjectionCursor{}, 1)
			if err != nil || !reflect.DeepEqual(page.Turns, []turn{first}) {
				t.Fatalf("unrequested corrupt blob affected first page: %+v, %v", page, err)
			}
			failed, err := st.readContinuationTurns("logical", "s1", page.Next, 1)
			if err == nil || len(failed.Turns) != 0 || failed.Next != page.Next {
				t.Fatalf("blob failure advanced the cursor: %+v, %v", failed, err)
			}
			if failure == "checksum" {
				if _, err := st.appendContinuationTurn("logical", "s1", large); err == nil {
					t.Fatal("retry overwrote corrupt blob")
				}
			}
		})
	}
}

func TestSessionContinuationProjectionCursorRejectsReplacedPrefix(t *testing.T) {
	st := &store{dir: t.TempDir()}
	if _, err := st.appendContinuationTurn("logical", "s1", continuationProjectionFixture("t1")); err != nil {
		t.Fatal(err)
	}
	page, err := st.readContinuationTurns("logical", "s1", continuationProjectionCursor{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	cursor := page.Next
	for _, bad := range []continuationProjectionCursor{
		{SessionID: "other", SegmentID: "s1", Sequence: cursor.Sequence, Tail: cursor.Tail},
		{SessionID: "logical", SegmentID: "other", Sequence: cursor.Sequence, Tail: cursor.Tail},
		{SessionID: "logical", SegmentID: "s1", Sequence: cursor.Sequence, Tail: parsedTail{Consumed: -1}},
		{SessionID: "logical", SegmentID: "s1", Sequence: cursor.Sequence, Tail: parsedTail{Consumed: 3}},
	} {
		if _, err := st.readContinuationTurns("logical", "s1", bad, 1); !errors.Is(err, errContinuationCursor) {
			t.Fatalf("invalid cursor = %v", err)
		}
	}
	path := projectionFile(st, "logical", "s1")
	before, _ := os.ReadFile(path)
	for _, altered := range [][]byte{nil, append(append([]byte(nil), before[:len(before)-2]...), []byte(" \n")...)} {
		if err := os.WriteFile(path, altered, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := st.readContinuationTurns("logical", "s1", cursor, 1); !errors.Is(err, errContinuationCursor) {
			t.Fatalf("replaced prefix = %v", err)
		}
	}
}

func TestSessionContinuationProjectionAppendIndexFollowsNewTailAndIsBounded(t *testing.T) {
	st := &store{dir: t.TempDir()}
	other := &store{dir: st.dir}
	for i, writer := range []*store{st, other, st} {
		if cursor, err := writer.appendContinuationTurn("logical", "s1", continuationProjectionFixture(fmt.Sprintf("t%d", i))); err != nil || cursor.Sequence != uint64(i+1) {
			t.Fatalf("append after another store changed the tail = %+v, %v", cursor, err)
		}
		info, err := os.Stat(projectionFile(st, "logical", "s1"))
		if err != nil {
			t.Fatal(err)
		}
		if cached := writer.continuationIndexes[len(writer.continuationIndexes)-1]; !cached.ModTime.Equal(info.ModTime()) {
			t.Fatalf("append index cached a pre-close timestamp: cached=%s actual=%s", cached.ModTime, info.ModTime())
		}
	}
	for i := 0; i < 9; i++ {
		if _, err := st.appendContinuationTurn("logical", fmt.Sprintf("segment%d", i), continuationProjectionFixture("t1")); err != nil {
			t.Fatal(err)
		}
	}
	if len(st.continuationIndexes) > 8 {
		t.Fatalf("append indexes retained %d segments", len(st.continuationIndexes))
	}
	if cursor, err := st.appendContinuationTurn("logical", "s1", continuationProjectionFixture("t3")); err != nil || cursor.Sequence != 4 {
		t.Fatalf("append after index eviction = %+v, %v", cursor, err)
	}
}

func TestSessionContinuationProjectionInvalidInputDoesNotCreateStorage(t *testing.T) {
	st := &store{dir: t.TempDir()}
	for _, badID := range []string{"../outside", "CON", "", string([]byte{0xff})} {
		if _, err := st.appendContinuationTurn("logical", badID, continuationProjectionFixture("t1")); err == nil {
			t.Fatal("invalid segment accepted")
		}
	}
	for _, status := range []chat.Status{chat.Running, chat.Waiting} {
		unfinished := continuationProjectionFixture("live")
		unfinished.Status = status
		if _, err := st.appendContinuationTurn("logical", "s1", unfinished); err == nil {
			t.Fatal("live running state was frozen into history")
		}
	}
	invalid := continuationProjectionFixture("invalid")
	invalid.Usage.Cost = math.NaN()
	if _, err := st.appendContinuationTurn("logical", "s1", invalid); err == nil {
		t.Fatal("unserializable snapshot was accepted")
	}
	for _, limit := range []int{-1, 0, continuationPageTurns + 1} {
		if _, err := st.readContinuationTurns("logical", "s1", continuationProjectionCursor{}, limit); err == nil {
			t.Fatal("invalid page limit was accepted")
		}
	}
	if _, err := st.readContinuationTurns("logical", "s1", continuationProjectionCursor{}, 1); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old session without projection = %v", err)
	}
	if entries, err := os.ReadDir(st.dir); err != nil || len(entries) != 0 {
		t.Fatalf("invalid operations or old lookup created storage: %v, %v", entries, err)
	}
}
