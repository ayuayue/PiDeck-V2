//go:build !js && !android && !ios

package workbench

import (
	"strings"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/viewkit"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

// ':' is not a valid provider ID.
const customProviderChoice = ":"

func (a *app) providerPresetDialog(cx *core.Scope) core.Node {
	h := a.providerManagerState()
	query, seq := h.presetQuery, h.loadSeq
	close := func() {
		if h.loadSeq == seq && a.providerID.GetUntracked() == "" && h.transfer.GetUntracked() == "" && h.createChoice.GetUntracked() == "" {
			a.dismissProviderManager()
		}
	}
	return ui.Dialog{Title: apptext.T("添加供应商"), TestID: "provider-preset-dialog", Open: a.providerOpen.Get, OnOpenChange: func(open bool, _ base.Reason) {
		if !open {
			close()
		}
	}, Style: core.Style{Width: core.Pct(90), MaxWidth: core.Pt(720), Height: core.Pt(540), MaxHeight: core.Pct(92)}, Children: []core.Node{
		core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignCenter, Gap: 8}, Children: []core.Node{
			ui.Input{Label: apptext.T("搜索供应商预设"), Placeholder: apptext.T("搜索供应商预设"), TestID: "provider-preset-filter", AutoFocus: true, Value: query.Get, OnChange: func(q string) { query.Set(q); h.presetLimit.Set(30) }, Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(180), MinWidth: core.Pt(0)}},
			viewkit.WrappingButton(ui.Button{Text: apptext.T("自定义供应商"), Icon: lucide.Plus, Variant: ui.ButtonPrimary, TestID: "provider-preset-custom", OnPress: func() { h.createChoice.Set(customProviderChoice) }}),
		}},
		core.Scroll{TestID: "provider-preset-list", Style: ui.FillRest.Merge(core.Style{MinHeight: core.Pt(0)}), Children: []core.Node{
			core.Dynamic(func(cx *core.Scope) core.Node {
				colors := ui.ColorsOf(cx)
				q := strings.ToLower(strings.TrimSpace(query.Get()))
				limit := h.presetLimit.Get()
				var rows []core.Node
				count := 0
				for _, p := range a.providers.Get() {
					if !p.Builtin || p.Configured || !providerMatches(p, q) {
						continue
					}
					count++
					if count > limit {
						continue
					}
					rows = append(rows, base.Button{TestID: "provider-preset-" + p.ID, Label: p.ID, OnPress: func(core.PressEvent) { h.createChoice.Set(p.ID) }, Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10, Padding: core.All(10), CornerRadius: 8, FlexShrink: core.NoShrink}, StyleFunc: func() core.Style {
						return core.Style{Background: colors.Surface(), Hover: &core.Style{Background: colors.Hover()}, FocusVisible: ui.FocusRing(cx, -2)}
					}, Children: []core.Node{
						ui.Icon(lucide.Server, 17, colors.Muted),
						core.View{Style: core.Style{Gap: 2, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}, Children: []core.Node{
							ui.Text(p.ID, viewkit.PanelTextSize, ui.Semibold, colors.Text),
							core.Text{Content: providerLabel(p.API) + endpointHostSuffix(p.BaseURL), MaxLines: 1, EllipsizeMode: core.EllipsizeTail, Style: core.Style{FontSize: viewkit.PanelCaptionSize}, StyleFunc: ui.Colored(colors.Muted)},
						}},
						ui.Icon(lucide.ChevronRight, 14, colors.Faint),
					}})
				}
				if count == 0 {
					rows = append(rows, ui.Text(apptext.T("没有匹配的供应商预设。"), viewkit.PanelTextSize, ui.Regular, colors.Muted))
				}
				if count > limit {
					rows = append(rows, viewkit.WrappingButton(ui.Button{Text: apptext.T("加载更多供应商（剩余 %d 个）", count-limit), TestID: "provider-preset-load-more", OnPress: func() { h.presetLimit.Update(func(n int) int { return n + 30 }) }}))
				}
				return core.View{Style: core.Style{Gap: 4, Padding: core.Edges{Right: viewkit.PanelInset, Bottom: viewkit.PanelInset}}, Children: rows}
			}),
		}},
	}, Footer: []core.Node{
		ui.Button{Text: apptext.T("关闭"), Variant: ui.ButtonGhost, TestID: "provider-preset-close", OnPress: close},
		ui.Button{Text: apptext.T("导入配置"), Variant: ui.ButtonSecondary, TestID: "provider-preset-import", OnPress: func() { a.loadProviderTransfer("import", nil) }},
	}}
}
