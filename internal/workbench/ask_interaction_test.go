//go:build !js && !android && !ios

package workbench

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"example.com/pideck/internal/remotewire"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestAskQuestionAndOptionsCanBeCopied(t *testing.T) {
	for _, kind := range []string{askSelect, askMultiSelect} {
		t.Run(kind, func(t *testing.T) {
			a, screen, s := newAskApp(t)
			question := "请先运行下面的命令："
			label := "go test ./internal/workbench -run '^TestAsk' -count=1"
			description := "保留完整命令\n包括第二行说明"
			onNativeUI(t, screen, a, func() {
				a.enqueueAsk(s, &extensionAsk{ID: "copy-ask", Method: remotewire.AskMethodBatch,
					Questions: []askQuestion{{ID: "q", Type: kind, Question: question,
						Options: []askOption{{Value: "command", Label: label, Description: description}}}}})
			})
			for _, id := range []string{"ask-copy", "ask-question-copy", "ask-option-command-copy", "ask-multi-command-copy"} {
				if screen.Exists("id:" + id) {
					t.Fatalf("unexpected copy button %s", id)
				}
			}
			area := screen.Find("id:ask-request-text")
			if !area.Props.SelectionArea {
				t.Fatal("question and options must share a text selection area")
			}
			for _, text := range []string{question, label, description} {
				view := screen.FindMounted("text:" + text)
				if view.Props.Selectable == core.SelectableOff || view.MaxLines != 0 {
					t.Fatalf("request text must allow selection without truncation: %+v", view.Props)
				}
			}
			if nsgotest.Target() != "" {
				for _, text := range []string{question, label, description} {
					t.Logf("drag-select %q", text)
					screen.DragAt("text:"+text, core.Point{X: 1, Y: 6}, core.Point{X: 80, Y: 0})
					copied := copyAskSelection(t, screen, a, func(copied string) bool { return copied != "" && strings.Contains(text, copied) })
					if copied == "" || !strings.Contains(text, copied) {
						t.Fatalf("drag did not copy from %q: %q", text, copied)
					}
				}
				screen.Key("mod+a")
			} else {
				screen.SelectText("id:ask-request-text", core.Bounds{Size: area.Bounds().Size})
			}
			copied := copyAskSelection(t, screen, a, func(copied string) bool { return strings.Contains(copied, description) })
			for _, text := range []string{question, label, description} {
				if !strings.Contains(copied, text) {
					t.Fatalf("copied request %q does not contain %q", copied, text)
				}
			}
			var unchanged bool
			onNativeUI(t, screen, a, func() { unchanged = s.showingAsk() != nil && len(s.askUI.GetUntracked().Answers) == 0 })
			if !unchanged {
				t.Fatal("selecting text must not answer the question")
			}
		})
	}
}

// TestAskOptionTextPointerSelection keeps text selection separate from answering.
func TestAskOptionTextPointerSelection(t *testing.T) {
	a, screen, s := newAskApp(t)
	onNativeUI(t, screen, a, func() {
		a.enqueueAsk(s, &extensionAsk{ID: "pointer-ask", Method: remotewire.AskMethodBatch,
			Questions: []askQuestion{{ID: "q", Type: askMultiSelect, Question: "选择检查项",
				Options: []askOption{
					{Value: "a", Label: "检查第一个项目", Description: "这是第一个项目的说明"},
					{Value: "b", Label: "检查第二个项目", Description: "这是第二个项目的说明"},
				}}}})
	})
	clickControl := func(id, want string) {
		t.Helper()
		screen.PressAt("id:ask-multi-"+id, core.Point{X: 6, Y: 6})
		var values []string
		onNativeUI(t, screen, a, func() {
			values, _ = askStringList(s.askUI.GetUntracked().Answers["q"].Value)
		})
		if got := strings.Join(values, ","); got != want {
			t.Fatalf("clicking control %q selected %q, want %q", id, got, want)
		}
	}
	clickControl("a", "a")
	if nsgotest.Target() != "" {
		screen.DragAt("text:这是第二个项目的说明", core.Point{X: 6, Y: 6}, core.Point{X: 2, Y: 0})
	}
	var count int
	onNativeUI(t, screen, a, func() { values, _ := askStringList(s.askUI.GetUntracked().Answers["q"].Value); count = len(values) })
	if count != 1 {
		t.Fatal("clicking selectable option text changed the answer")
	}
	clickControl("b", "a,b")
	clickControl("a", "b")
	screen.Press("id:ask-submit")
	screen.WaitForGone("id:ask-card", 5*time.Second)
}

func TestAskSelectTextPointerSelection(t *testing.T) {
	a, screen, s := newAskApp(t)
	onNativeUI(t, screen, a, func() {
		a.enqueueAsk(s, &extensionAsk{ID: "pointer-select", Method: remotewire.AskMethodBatch, Review: true,
			Questions: []askQuestion{{ID: "q", Type: askSelect, Question: "选择一个检查项",
				Options: []askOption{{Value: "a", Label: "执行检查", Description: "先执行本次检查"}}}}})
	})
	if nsgotest.Target() != "" {
		screen.DragAt("text:先执行本次检查", core.Point{X: 6, Y: 6}, core.Point{X: 2, Y: 0})
	}
	if screen.Exists("id:ask-review-1") {
		t.Fatal("clicking selectable text must not answer a single choice")
	}
	screen.PressAt("id:ask-option-a", core.Point{X: 6, Y: 6})
	screen.WaitFor("id:ask-review-1", 5*time.Second)
	var answer askAnswer
	onNativeUI(t, screen, a, func() { answer = s.askUI.GetUntracked().Answers["q"] })
	if answer.Value != "a" {
		t.Fatalf("clicking radio selected %+v, want a", answer)
	}
	screen.Press("id:ask-review-1")
	screen.PressAt("id:ask-option-a", core.Point{X: 6, Y: 6})
	screen.WaitFor("id:ask-review-1", 5*time.Second)
	screen.Press("id:ask-submit")
	screen.WaitForGone("id:ask-card", 5*time.Second)
}

func TestAskSimpleMessageCanBeCopied(t *testing.T) {
	a, screen, s := newAskApp(t)
	message := "执行此命令：\ngo test ./internal/workbench -run '^TestAsk' -count=1"
	onNativeUI(t, screen, a, func() {
		a.enqueueAsk(s, &extensionAsk{ID: "copy-confirm", Method: askConfirm, Title: "确认命令", Message: message})
	})
	area := screen.Find("id:ask-request-text")
	if nsgotest.Target() != "" {
		screen.DragAt("text:"+message, core.Point{X: 1, Y: 6}, core.Point{X: 60, Y: 0})
		screen.Key("mod+a")
	} else {
		screen.SelectText("id:ask-request-text", core.Bounds{Size: area.Bounds().Size})
	}
	copied := copyAskSelection(t, screen, a, func(copied string) bool { return strings.Contains(copied, message) })
	var pending bool
	onNativeUI(t, screen, a, func() { pending = s.showingAsk() != nil })
	if !strings.Contains(copied, message) || !strings.Contains(copied, "确认命令") || !pending {
		t.Fatalf("selecting request text changed the confirmation or clipboard: %q", copied)
	}
}

func TestAskFieldSubmitAdvancesOnce(t *testing.T) {
	for _, kind := range []string{askInput, askEditor, askSelect} {
		for _, review := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/review=%t", kind, review), func(t *testing.T) {
				a, screen, s := newAskApp(t)
				onNativeUI(t, screen, a, func() {
					a.enqueueAsk(s, &extensionAsk{ID: "one-submit", Method: remotewire.AskMethodBatch, Review: review,
						Questions: []askQuestion{{ID: "q", Type: kind, Question: "输入回答", AllowOther: true,
							Options: []askOption{{Value: "preset", Label: "预设"}}}}})
				})
				field, submit := "ask-text", "ask-text-submit"
				if kind == askSelect {
					field, submit = "ask-custom", "ask-custom-submit"
				}
				if screen.Enabled("id:" + submit) {
					t.Fatal("empty answers must not enable submission")
				}
				screen.Type("id:"+field, "  完整回答  ")
				before := screen.Find("id:" + field)
				screen.Type("id:"+field, "继续")
				if after := screen.Find("id:" + field); after.ID != before.ID || !after.Focused {
					t.Fatal("typing rebuilt the answer field or lost focus")
				}
				screen.Press("id:" + submit)
				if review {
					screen.WaitFor("id:ask-review-1", 5*time.Second)
					answer := s.askUI.GetUntracked().Answers["q"]
					if answer.Value != "完整回答  继续" || answer.WasCustom != (kind == askSelect) {
						t.Fatalf("review answer = %+v", answer)
					}
					screen.Press("id:ask-submit")
				}
				screen.WaitForGone("id:ask-card", 5*time.Second)
			})
		}
	}
}

func TestAskFooterVisibleWhileScrolling(t *testing.T) {
	for _, scale := range []float32{1, 2} {
		t.Run(fmt.Sprintf("font%g", scale), func(t *testing.T) {
			a, screen, s := composerFocusFixture(t, nsgotest.Environment(core.Environment{
				OS: core.OSWindows, Idiom: core.IdiomDesktop, FontScale: scale, Locale: "zh-CN",
			}))
			screen.Resize(960, 640)
			screen.Type("id:composer", "保留这份草稿")
			before := screen.Find("id:composer")
			options := make([]askOption, 24)
			for i := range options {
				options[i] = askOption{Value: fmt.Sprint(i), Label: fmt.Sprintf("检查项 %d", i), Description: "说明此检查项的用途"}
			}
			onNativeUI(t, screen, a, func() {
				a.enqueueAsk(s, &extensionAsk{ID: "long-ask", Method: remotewire.AskMethodBatch, Review: true,
					Questions: []askQuestion{
						{ID: "checks", Type: askMultiSelect, Question: "选择需要的检查项", Options: options},
						{ID: "note", Type: askEditor, Question: "补充说明"},
					}})
			})
			screen.Settle()
			assertAction := func(id string) core.Bounds {
				t.Helper()
				button := screen.Find("id:" + id).WindowFrame()
				card := screen.Find("id:ask-card").WindowFrame()
				if button.Size.Height < 20 || button.Origin.Y < card.Origin.Y ||
					button.Origin.Y+button.Size.Height > card.Origin.Y+card.Size.Height+1 ||
					button.Origin.Y+button.Size.Height > 640 || button.Origin.X+button.Size.Width > 960 {
					t.Fatalf("%s is not fully visible: button=%v card=%v", id, button, card)
				}
				return button
			}
			next := assertAction("ask-next")
			if after := screen.Find("id:composer"); after.ID != before.ID || !after.Focused || after.Text != before.Text {
				t.Fatal("showing the question changed the draft input or focus")
			}
			screen.ScrollIntoView("id:ask-multi-0")
			screen.PressAt("id:ask-multi-0", core.Point{X: 6, Y: 6})
			screen.ScrollIntoView("id:ask-multi-23")
			screen.PressAt("id:ask-multi-23", core.Point{X: 6, Y: 6})
			if got := assertAction("ask-next"); got != next {
				t.Fatalf("scrolling moved the action: before=%v after=%v", next, got)
			}
			screen.Press("id:ask-next")
			screen.Type("id:ask-text", "只需确认一次的多行回答\n第二行")
			assertAction("ask-text-submit")
			screen.Press("id:ask-text-submit")
			screen.WaitFor("id:ask-review-1", 5*time.Second)
			state := s.askUI.GetUntracked()
			if !state.Review || state.Tab != 2 || !state.Answers["note"].answered() {
				t.Fatalf("editor confirmation must advance once to review: %+v", state)
			}
			values, _ := askStringList(state.Answers["checks"].Value)
			if strings.Join(values, ",") != "0,23" {
				t.Fatalf("scrolling lost checked options: %v", values)
			}
			assertAction("ask-submit")
			screen.Press("id:ask-submit")
			screen.WaitForGone("id:ask-card", 5*time.Second)
			if after := screen.Find("id:composer"); after.ID != before.ID || after.Text != before.Text {
				t.Fatal("submitting the question changed the draft input")
			}
		})
	}
}
