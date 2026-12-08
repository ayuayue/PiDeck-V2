//go:build !js && !android && !ios

package workbench

import (
	"slices"

	"example.com/pideck/internal/apptext"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

// Failure actions stay reachable even when no reply body was produced.
func (a *app) failedReplyActions(s *session, t turn) []string {
	if t.System || t.Status != chat.Failed || t.running() {
		return nil
	}
	turns := s.turns.Get()
	if len(turns) == 0 || turns[len(turns)-1].ID != t.ID || s.retrying.Get() || s.askPending.Get() > 0 || s.agentMode.Get() == modeImage {
		return nil
	}
	texts := []string{apptext.T("继续")}
	for _, text := range matchedReplyActions(a.quickReplies.data.Get().ReplyActions, turns) {
		if !slices.Contains(texts, text) {
			texts = append(texts, text)
		}
	}
	return texts
}

func (a *app) turnFailureShortcuts(s *session, t func() turn) core.Node {
	return core.Dynamic(func(*core.Scope) core.Node {
		turnID := t().ID
		texts := a.failedReplyActions(s, t())
		if len(texts) == 0 {
			return nil
		}
		return core.View{TestID: "failure-reply-actions", Style: core.Style{
			Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignCenter, Gap: 6, MinWidth: core.Pt(0),
		}, Children: []core.Node{
			core.Each(func() []string { return texts }, func(text string) string { return text },
				func(_ *core.Scope, text func() string, _ func() int) core.Node {
					return ui.Button{Text: text(), TestID: "failure-reply-action-" + text(), Size: ui.SizeSmall, Variant: ui.ButtonSecondary,
						Disabled: func() bool { return !a.shortcutSendAllowed(s) || s.busy() },
						OnPress: func() {
							// Revalidate queued clicks before sending into the current conversation.
							if t().ID != turnID || s.busyNow() || !slices.Contains(a.failedReplyActions(s, t()), text()) {
								return
							}
							a.sendShortcut(s, text())
						}}
				}),
		}}
	})
}
