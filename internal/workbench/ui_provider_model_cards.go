//go:build !js && !android && !ios

package workbench

import (
	"sort"
	"strings"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/viewkit"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

func providerModelCardStyle(cx *core.Scope) core.Style {
	return core.Style{FlexBasis: core.Pt(280 * core.Points(max(1, cx.Env().FontScale()))), FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), MaxWidth: core.Pct(100), Gap: 8, Padding: core.Symmetric(10, 10), BorderWidth: 1, CornerRadius: 8}
}

func providerModelCapabilities(cx *core.Scope, m modelConfig) core.Node {
	colors := ui.ColorsOf(cx)
	tokens := func(n int) string {
		if n <= 0 {
			return apptext.T("未知")
		}
		return viewkit.Tokens(n)
	}
	images := apptext.T("未知")
	if m.imagesSet {
		images = apptext.T("不支持")
		if m.Images {
			images = apptext.T("支持")
		}
	}
	reasoning, levels := apptext.T("未知"), apptext.T("未知")
	if m.reasoningSet {
		reasoning = apptext.T("不支持")
		if m.Reasoning {
			reasoning = apptext.T("支持")
			levels = apptext.T("继承后端规则")
			keys := make([]string, 0, len(m.ThinkingLevelMap))
			for key := range m.ThinkingLevelMap {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			var declared []string
			for _, key := range keys {
				value := apptext.T("禁用")
				if wire, ok := m.ThinkingLevelMap[key].(string); ok {
					value = wire
				}
				declared = append(declared, key+" → "+value)
			}
			if len(declared) > 0 {
				levels += "; " + strings.Join(declared, " / ")
			}
		}
	}
	text := func(id, value string) core.Node {
		return core.Text{TestID: "provider-model-" + id + "-" + modelTestToken(m.ID), Content: value, Style: core.Style{FontSize: viewkit.PanelMicroSize, MinWidth: core.Pt(0)}, StyleFunc: ui.Colored(colors.Muted)}
	}
	return core.View{Style: core.Style{Gap: 4, MinWidth: core.Pt(0)}, Children: []core.Node{
		selectableDetails(core.View{TestID: "provider-model-identity-text-" + modelTestToken(m.ID), Style: core.Style{MinWidth: core.Pt(0)}, Children: []core.Node{text("identity", m.ID)}}),
		core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8}, Children: []core.Node{
			text("context", apptext.T("上下文")+" · "+tokens(m.ContextWindow)),
			text("output", apptext.T("最大输出")+" · "+tokens(m.MaxTokens)),
			text("images", apptext.T("图片输入")+" · "+images),
		}},
		text("reasoning", apptext.T("推理能力")+" · "+reasoning),
		text("thinking", apptext.T("思考档位映射")+" · "+levels),
	}}
}
