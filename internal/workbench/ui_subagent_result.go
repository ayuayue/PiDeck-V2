//go:build !js && !android && !ios

package workbench

import (
	"strings"

	"example.com/pideck/internal/apptext"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

type delegationResult struct {
	id, state string
}

// Only backend completion envelopes are results; ordinary notes and assistant
// prose can quote task IDs without becoming a child agent's output.
func delegationResults(step turnStep) []delegationResult {
	if step.Note == "" {
		return nil
	}
	var results []delegationResult
	for _, notice := range step.Subagents {
		results = append(results, delegationResult{notice.RunID, piSubagentState(notice.Status)})
	}
	if len(results) == 0 {
		if id, state := delegationNotice(step.Text); state != "" {
			results = append(results, delegationResult{id, state})
		}
	}
	return results
}

func delegationResultText(step turnStep) string {
	if strings.HasPrefix(strings.TrimSpace(step.Text), "<task-notification>") {
		if _, body, ok := strings.Cut(step.Text, "<result>"); ok {
			if result, _, closed := strings.Cut(body, "</result>"); closed {
				return strings.TrimSpace(result)
			}
		}
	}
	return step.Text
}

// A late result has its own disclosure and identity, independent of both the
// parent's process fold and the parent's terminal status.
func (a *app) subagentResultBlock(s *session, step func() turnStep) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		st := step()
		colors := ui.ColorsOf(cx)
		key := s.ID + "/note/" + st.ID
		s.uiSeq.Get()
		open := func() bool { s.uiSeq.Get(); return s.foldOpen(key, false) }
		entries := delegations(s.turns.Get(), s.liveTools.Get())
		var labels, hints []string
		for _, result := range delegationResults(st) {
			name := result.id
			for _, entry := range entries {
				if entry.subagentID() == result.id && entry.Detail != "" {
					name = entry.Detail
					break
				}
			}
			labels = append(labels, name+" · "+apptext.T(result.state))
			hints = append(hints, name+" · "+result.id+" · "+apptext.T(result.state))
		}
		summary := strings.Join(labels, " / ")
		label := apptext.T("子代理结果")
		return core.View{TestID: "subagent-result-" + st.ID,
			Style:     core.Style{MinWidth: core.Pt(0), Gap: 4, Padding: core.Symmetric(4, 8), Borders: core.Edges{Left: 2}},
			StyleFunc: func() core.Style { return core.Style{BorderColors: core.EdgeColors{Left: colors.Border()}} },
			Children: []core.Node{
				ui.Tooltip{Text: strings.Join(hints, "\n"), Trigger: base.Button{
					TestID: "subagent-result-toggle-" + st.ID, Label: label + " · " + summary, Expanded: open,
					OnPress: func(core.PressEvent) { s.toggleFold(key, false) },
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6, MinWidth: core.Pt(0),
						MinHeight: core.Pt(28), CornerRadius: ui.RadiusControl},
					StyleFunc: func() core.Style {
						return core.Style{Hover: &core.Style{Background: colors.Hover()}, FocusVisible: ui.FocusRing(cx, 2)}
					}, Children: []core.Node{
						ui.Icon(lucide.Bot, 13, colors.Muted),
						core.Text{Content: label, Style: core.Style{FontSize: a.readingRowFont(), FontWeight: ui.Medium, FlexShrink: core.NoShrink}, StyleFunc: ui.Colored(colors.Muted)},
						core.Text{Content: summary, MaxLines: 1, EllipsizeMode: core.EllipsizeTail,
							Style: core.Style{MinWidth: core.Pt(0), FlexGrow: 1, FlexShrink: core.Shrink(1), FontSize: a.readingDetailFont()}, StyleFunc: ui.Colored(colors.Faint)},
						ui.IconOf(disclosure(open), 11, colors.Faint),
					},
				}},
				core.Show{When: open, Then: func(cx *core.Scope) core.Node {
					return core.Scroll{TestID: "subagent-result-body-" + st.ID,
						Style:     core.Style{MinWidth: core.Pt(0), Padding: core.Edges{Left: 19, Right: scrollbarGutter}},
						StyleFunc: func() core.Style { return core.Style{MaxHeight: core.Pt(processBodyMax(cx))} },
						Children:  []core.Node{a.chatMarkdownLive(s, func() string { return delegationResultText(step()) }, func() bool { return false }, core.Style{Color: colors.Muted()})}}
				}},
			}}
	})
}
