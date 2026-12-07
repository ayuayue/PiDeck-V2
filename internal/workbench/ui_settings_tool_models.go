//go:build !js && !android && !ios

package workbench

import (
	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/viewkit"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

// toolModelsGroup keeps controls mounted while choices or catalogs change.
func (a *app) toolModelsGroup() core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		colors := ui.ColorsOf(cx)
		providerOptions := func() []base.SelectItem {
			var options []base.SelectItem
			for _, p := range a.providers.Get() {
				if len(p.Models) > 0 {
					options = append(options, base.SelectItem{Value: p.ID, Title: p.ID})
				}
			}
			return options
		}
		tools := []struct{ ID, Name, Help string }{
			{"commit", "提交摘要", "按暂存改动生成一条提交说明，写进提交框。"}, {"prompt", "提示词增强", "把输入框里的草稿改写得更清楚、更具体。"}, {"predict", "输入预测", "在输入框里续写草稿的下一句。"}, {"translate", "文本翻译", "翻译窗口使用的供应商与模型。"},
		}
		var rows []core.Node
		for _, entry := range tools {
			tool := entry
			choice := func() toolModelCfg {
				a.toolRev.Get()
				return a.cfg.ToolModels[tool.ID]
			}
			rows = append(rows, core.View{TestID: "tool-" + tool.ID + "-card", Style: core.Style{Gap: 8, Padding: core.All(viewkit.PanelInset), FlexBasis: core.Pt(420 * core.Points(max(1, cx.Env().FontScale()))), FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), MaxWidth: core.Pct(100), CornerRadius: 8, BorderWidth: 1}, StyleFunc: func() core.Style { return core.Style{Background: colors.Surface(), BorderColor: colors.Line()} }, Children: []core.Node{
				ui.Text(apptext.T(tool.Name), 12, ui.Medium, colors.Text),
				core.Text{Content: apptext.T(tool.Help), Style: core.Style{FontSize: 11}, StyleFunc: ui.Colored(colors.Muted)},
				a.modelSettingsSelect(cx, modelSettingsPicker{id: "tool-" + tool.ID + "-provider", label: apptext.T("供应商"), placeholder: apptext.T("不启用：选择供应商后开启"), search: apptext.T("搜索供应商"), empty: apptext.T("没有匹配的供应商"), items: func() []base.SelectItem {
					options := providerOptions()
					selected := choice().Provider
					for _, option := range options {
						if option.Value == selected {
							return options
						}
					}
					if selected != "" {
						options = append(options, base.SelectItem{Value: selected, Title: selected})
					}
					return options
				}, value: func() string { return choice().Provider }, onClear: func() { a.setToolModel(tool.ID, "", "") }, onChange: func(provider string) {
					if provider == choice().Provider {
						return
					}
					model := ""
					for _, p := range a.providers.GetUntracked() {
						if p.ID == provider && len(p.Models) > 0 {
							model = p.Models[0].ID
							break
						}
					}
					a.setToolModel(tool.ID, provider, model)
				}}),
				a.toolModelSelect(cx, tool.ID, choice),
				ui.Button{Text: apptext.T("停用此工具"), Variant: ui.ButtonGhost, Size: ui.SizeSmall, TestID: "tool-" + tool.ID + "-clear", Disabled: func() bool { return choice().Provider == "" }, OnPress: func() { a.setToolModel(tool.ID, "", "") }},
			}})
		}
		rows = append(rows, core.Show{When: func() bool { return len(providerOptions()) == 0 }, Then: func(*core.Scope) core.Node {
			return ui.Text(apptext.T("请先添加供应商和模型，再为工具选择模型。"), 11, ui.Regular, colors.Muted)
		}})
		return core.View{Style: core.Style{Gap: viewkit.PanelGap}, Children: []core.Node{
			ui.Text(apptext.T("工具模型"), viewkit.PanelTextSize, ui.Semibold, colors.Text),
			core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: viewkit.PanelGap, MinWidth: core.Pt(0)}, Children: rows},
			setGroup("提示词增强模板", setRow("提示词增强模板", "桌面与手机共用增强指令；可编辑或恢复默认。", ui.Button{Text: apptext.T("编辑模板…"), Variant: ui.ButtonGhost, Size: ui.SizeSmall, TestID: "settings-prompt-template", OnPress: a.openPromptTemplate})),
		}}
	})
}

// toolModelSelect uses model IDs as values so catalog reordering cannot
// change a selection. Missing catalog entries retain their saved identity.
func (a *app) toolModelSelect(cx *core.Scope, tool string, choice func() toolModelCfg) core.Node {
	return a.modelSettingsSelect(cx, modelSettingsPicker{
		id: "tool-" + tool + "-model", label: apptext.T("模型"), placeholder: apptext.T("选择模型"), search: apptext.T("搜索模型名称或 ID"), empty: apptext.T("没有匹配的模型"),
		items: func() []base.SelectItem {
			cfg := choice()
			for _, provider := range a.providers.Get() {
				if provider.ID == cfg.Provider {
					return modelSettingsItems(provider.Models, cfg.Model)
				}
			}
			return modelSettingsItems(nil, cfg.Model)
		},
		value: func() string { return choice().Model }, provider: func() string { return choice().Provider }, disabled: func() bool { return choice().Provider == "" },
		onChange: func(model string) { a.setToolModel(tool, choice().Provider, model) },
	})
}
