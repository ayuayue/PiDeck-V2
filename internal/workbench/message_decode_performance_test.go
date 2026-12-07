//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Keep the old decoder as a compatibility oracle, including malformed input.
func legacyMessageBlocks(raw json.RawMessage) []piContent {
	if len(raw) == 0 {
		return nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		if text == "" {
			return nil
		}
		return []piContent{{Type: "text", Text: text}}
	}
	var blocks []piContent
	if json.Unmarshal(raw, &blocks) != nil {
		return nil
	}
	return blocks
}

func TestPiMessageBlocksShapeCompatibility(t *testing.T) {
	for _, raw := range []string{"", " \r\n\t", `null`, `""`, `"旧格式\n中文"`,
		`[]`, `[null]`, `[{"type":"text","text":"a"},{"type":"unknown","extra":42}]`,
		" \r\n\t[ {\"type\":\"thinking\",\"thinking\":\"reason\"} ] \n", `"unterminated`,
		`[`, `[{"type":"text"},42]`, `{"type":"text"}`, `true`, `123`, `[] trailing`,
		"\u00a0\"text\"", `"\ud800"`, `[{"type":"image","data":"invalid"}]`} {
		t.Run(fmt.Sprintf("%q", raw), func(t *testing.T) {
			msg := piMessage{Content: json.RawMessage(raw)}
			original := bytes.Clone(msg.Content)
			if got, want := msg.blocks(), legacyMessageBlocks(msg.Content); !reflect.DeepEqual(got, want) {
				t.Fatalf("decoded blocks differ: got=%#v want=%#v", got, want)
			}
			if !bytes.Equal(msg.Content, original) {
				t.Fatal("decoding changed the source content")
			}
		})
	}
}

func messageDecodeFileFixture(tb testing.TB, count int) string {
	tb.Helper()
	var body strings.Builder
	body.WriteString("{\"type\":\"session\",\"version\":3,\"id\":\"decode-v1\",\"cwd\":\"fixture\"}\n")
	for i := 0; i < count; i++ {
		fmt.Fprintf(&body, "{\"type\":\"message\",\"id\":\"u%d\",\"message\":{\"role\":\"user\",\"timestamp\":1000,\"content\":[{\"type\":\"text\",\"text\":%q}]}}\n", i, strings.Repeat("问题 context ", 16))
		fmt.Fprintf(&body, "{\"type\":\"message\",\"id\":\"a%d\",\"message\":{\"role\":\"assistant\",\"timestamp\":2000,\"content\":[{\"type\":\"thinking\",\"thinking\":\"reason\"},{\"type\":\"text\",\"text\":\"answer\"},{\"type\":\"toolCall\",\"id\":\"call-%d\",\"name\":\"read\",\"arguments\":{\"path\":\"fixture.txt\"}}]}}\n", i, i)
		fmt.Fprintf(&body, "{\"type\":\"message\",\"message\":{\"role\":\"toolResult\",\"toolCallId\":\"call-%d\",\"toolName\":\"read\",\"timestamp\":3000,\"content\":[{\"type\":\"text\",\"text\":%q}]}}\n", i, strings.Repeat("file output\n", 32))
		body.WriteString("{\"type\":\"message\",\"message\":{\"role\":\"custom\",\"customType\":\"fixture-note\",\"timestamp\":4000,\"content\":[{\"type\":\"text\",\"text\":\"note\"}]}}\n")
	}
	path := filepath.Join(tb.TempDir(), "decode.jsonl")
	if err := os.WriteFile(path, []byte(body.String()), 0o600); err != nil {
		tb.Fatal(err)
	}
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(body.String())))
	want := map[int]string{
		500:  "9328e5e8caeadff9ad9c110a5ddf700284b99cd8cefe5eda86f79e7dbd8cf691",
		1000: "6034c29ab791e788818da9f6cfb113463c4ff0919c6d3771c13ee78fce3cc533",
	}[count]
	if sum != want {
		tb.Fatalf("decode-file-v1 fixture hash changed: %s", sum)
	}
	tb.Logf("decode-file-v1 turns=%d bytes=%d sha256=%s", count, body.Len(), sum)
	return path
}

func checkMessageDecodeTurns(tb testing.TB, turns []turn, count int) {
	tb.Helper()
	if len(turns) != count {
		tb.Fatalf("turn count=%d want=%d", len(turns), count)
	}
	for i, current := range turns {
		if current.ID != fmt.Sprintf("h%d", i) || current.Prompt != strings.Repeat("问题 context ", 16) || len(current.Steps) != 2 {
			tb.Fatalf("turn %d lost prompt, identity or steps", i)
		}
		step := current.Steps[0]
		if step.Thinking != "reason" || step.Text != "answer" || len(step.Tools) != 1 ||
			step.Tools[0].CallID != fmt.Sprintf("call-%d", i) || step.Tools[0].Output != strings.TrimSpace(strings.Repeat("file output\n", 32)) ||
			current.Steps[1].Note != "fixture-note" || current.Steps[1].Text != "note" {
			tb.Fatalf("turn %d lost reasoning, tool result or custom note", i)
		}
	}
}

func TestMessageDecodeFileProjection(t *testing.T) {
	path := messageDecodeFileFixture(t, 500)
	turns, err := readSessionTurns(path)
	if err != nil {
		t.Fatal(err)
	}
	checkMessageDecodeTurns(t, turns, 500)
}

func BenchmarkMessageDecodeFile(b *testing.B) {
	for _, count := range []int{500, 1000} {
		b.Run(fmt.Sprintf("turns=%d", count), func(b *testing.B) {
			path := messageDecodeFileFixture(b, count)
			entry, err := readSessionMessages(path, 0)
			if err != nil {
				b.Fatal(err)
			}
			checkMessageDecodeTurns(b, turnsFromMessages(entry.msgs), count)
			for _, stage := range []string{"project", "read-project"} {
				b.Run(stage, func(b *testing.B) {
					b.ReportAllocs()
					for i := 0; i < b.N; i++ {
						messages := entry.msgs
						if stage == "read-project" {
							fresh, err := readSessionMessages(path, 0)
							if err != nil {
								b.Fatal(err)
							}
							messages = fresh.msgs
						}
						remotePerformanceSink = turnsFromMessages(messages)
					}
				})
			}
		})
	}
}
