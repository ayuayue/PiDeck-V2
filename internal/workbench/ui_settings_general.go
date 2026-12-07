//go:build !js && !android && !ios

package workbench

// The settings window: a rail of sections beside the section's rows. Each
// row says what it is in a line and why in a quieter one, and the control
// sits at its end, so a section reads top to bottom.

import (
	"example.com/pideck/internal/apptext"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

// defaultModelSettings selects the model a new local pi session starts with.
func (a *app) defaultModelSettings() core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		choice := func() modelChoice {
			a.settingsTick()
			return a.defaultModel
		}
		providerItems := func() []base.SelectItem {
			var items []base.SelectItem
			selected, found := choice().Provider, false
			for _, provider := range a.providers.Get() {
				items = append(items, base.SelectItem{Value: provider.ID, Title: provider.ID})
				found = found || provider.ID == selected
			}
			if selected != "" && !found {
				items = append(items, base.SelectItem{Value: selected, Title: selected})
			}
			return items
		}
		modelItems := func() []base.SelectItem {
			selected := choice()
			for _, provider := range a.providers.Get() {
				if provider.ID == selected.Provider {
					return modelSettingsItems(provider.Models, selected.ID)
				}
			}
			return modelSettingsItems(nil, selected.ID)
		}
		return core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Width: core.Pct(100), Gap: 12, Padding: core.Edges{Bottom: 10}}, Children: []core.Node{
			core.View{Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(220), MinWidth: core.Pt(0)}, Children: []core.Node{
				a.modelSettingsSelect(cx, modelSettingsPicker{id: "default-model-provider", label: apptext.T("供应商"), placeholder: apptext.T("跟随 pi 当前模型"), search: apptext.T("搜索供应商"), empty: apptext.T("没有匹配的供应商"), items: providerItems, value: func() string { return choice().Provider },
					onClear: func() { a.setDefaultModel(modelChoice{}) },
					onChange: func(provider string) {
						selected := modelChoice{Provider: provider}
						if provider == a.defaultModel.Provider {
							return
						}
						for _, info := range a.providers.GetUntracked() {
							if info.ID == provider && len(info.Models) > 0 {
								selected.ID = info.Models[0].ID
								break
							}
						}
						a.setDefaultModel(selected)
					}}),
			}},
			core.View{Style: core.Style{FlexGrow: 2, FlexBasis: core.Pt(280), MinWidth: core.Pt(0)}, Children: []core.Node{
				a.modelSettingsSelect(cx, modelSettingsPicker{id: "default-model-select", label: apptext.T("模型"), placeholder: apptext.T("选择模型"), search: apptext.T("搜索模型名称或 ID"), empty: apptext.T("没有匹配的模型"), items: modelItems, value: func() string { return choice().ID },
					provider: func() string { return choice().Provider },
					disabled: func() bool { return choice().Provider == "" },
					onChange: func(model string) { a.setDefaultModel(modelChoice{Provider: choice().Provider, ID: model}) }}),
			}},
		}}
	})
}

func (a *app) setDefaultModel(choice modelChoice) {
	a.defaultModel = choice
	a.updateGeneralSettings(func(c *config) { c.Model = choice })
}

// settingsGeneral groups preferences by the part of the app they affect.
func (a *app) settingsGeneral() core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		a.settingsTick()
		return a.scrollStashFor("settings:general").Bind(cx, core.Scroll{TestID: "settings-page", Style: ui.FillRest, Children: []core.Node{
			core.View{Style: core.Style{Padding: core.Edges{Top: 6, Bottom: 20, Right: scrollbarGutter}}, Children: []core.Node{
				a.generalLayoutSettings(),
				a.generalSessionSettings(),
				setGroup("对话输入",
					setRow("快捷短语与回复规则", "管理输入框里的常用短语，以及回复结束后按条件出现的快捷发送按钮。",
						ui.Button{Text: apptext.T("管理…"), Size: ui.SizeSmall, Variant: ui.ButtonSecondary, TestID: "settings-reply-shortcuts", OnPress: a.openReplyShortcutSettings})),
				a.generalSidebarSettings(),
				a.generalNotificationSettings(),
				a.generalSoundSettings(),
				setGroup("安全与隐私",
					setRow("工具安全门", "仅对本机 pi 会话生效。标准会确认危险命令、保护敏感文件；严格还会将文件访问限制在工作目录内，并逐一确认写操作。",
						ui.Select[string]{Options: []ui.Option[string]{
							{Value: "off", Label: apptext.T("安全门关闭")},
							{Value: "standard", Label: apptext.T("标准")},
							{Value: "strict", Label: apptext.T("严格")},
						}, Value: a.securityLevelID, OnChange: a.setSecurityLevel,
							Label: apptext.T("工具安全门"), TestID: "security-level", Style: settingsSelectStyle()}),
					setDivider(),
					setRow("匿名使用统计", "启动时每天最多发一次心跳，带上版本、平台、功能开关与数量统计；不含项目路径、会话内容、文件名或凭据。",
						ui.Switch{Checked: func() bool { return telemetryEnabled(a.cfg) }, Label: apptext.T("匿名使用统计"), TestID: "telemetry-enabled",
							OnChange: func(on bool) { a.updateGeneralSettings(func(c *config) { c.TelemetryEnabled = &on }) }})),
			}},
		}})
	})
}
