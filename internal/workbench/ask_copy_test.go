//go:build !js && !android && !ios

package workbench

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestAskSelectsRequestWithoutAnswer(t *testing.T) {
	if nsgotest.Target() == "" {
		t.Skip("requires native mouse selection after typing")
	}
	a, screen, s := newAskApp(t)
	title := "复制原始提问标题"
	message := "需要选中复制的说明和命令"
	onNativeUI(t, screen, a, func() {
		a.enqueueAsk(s, &extensionAsk{ID: "select-request", Method: askInput, Title: title, Message: message})
	})
	screen.Type("id:ask-text", "不要复制我输入的回答")
	before := screen.Find("id:ask-text")
	fieldID, answer := before.ID, before.Text
	screen.DragAt("text:"+title, core.Point{X: 1, Y: 6}, core.Point{X: 80, Y: 0})
	copied := copyAskSelection(t, screen, a, func(text string) bool { return text != "" && strings.Contains(title, text) })
	if copied == "" || !strings.Contains(title, copied) {
		t.Fatalf("drag did not copy title text: %q", copied)
	}
	screen.Key("mod+a")
	copied = copyAskSelection(t, screen, a, func(text string) bool { return strings.Contains(text, message) })
	if !strings.Contains(copied, title) || !strings.Contains(copied, message) || strings.Contains(copied, answer) {
		t.Fatalf("copied request must include title and message without answer: %q", copied)
	}
	if after := screen.Find("id:ask-text"); after.ID != fieldID || after.Text != answer {
		t.Fatal("selecting request text changed the answer field")
	}
	var pending bool
	onNativeUI(t, screen, a, func() { pending = s.showingAsk() != nil })
	if !pending {
		t.Fatal("selecting request text submitted the answer")
	}
	screen.Press("id:ask-text")
	screen.Key("End")
	screen.Type("id:ask-text", "继续填写")
	if after := screen.Find("id:ask-text"); after.ID != fieldID || !after.Focused || after.Text != answer+"继续填写" {
		t.Fatalf("returning to the answer must allow continued editing, got %q (focused=%v)", after.Text, after.Focused)
	}
}

func copyAskSelection(t *testing.T, screen *nsgotest.App, a *app, ready func(string) bool) string {
	t.Helper()
	screen.Key("mod+c")
	if nsgotest.Target() == "" {
		return screen.Clipboard
	}
	var copied string
	defer func() {
		if t.Failed() {
			t.Logf("last system clipboard: %q", copied)
		}
	}()
	screen.WaitUntil(5*time.Second, func() bool {
		clipboard := make(chan string, 1)
		a.cx.Post(func() { a.cx.ReadClipboard(func(text string) { clipboard <- text }) })
		select {
		case copied = <-clipboard:
			return ready(copied)
		case <-time.After(time.Second):
			return false
		}
	})
	return copied
}
