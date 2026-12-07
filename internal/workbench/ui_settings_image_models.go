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

func imageModelsFor(cfg config, provider string) []string {
	var models []string
	seen := map[string]bool{}
	for _, item := range cfg.ImageModels {
		if item.Provider == provider && item.ID != "" && !seen[item.ID] {
			models = append(models, item.ID)
			seen[item.ID] = true
		}
	}
	if cfg.ImageProvider == provider && cfg.ImageModel != "" && !seen[cfg.ImageModel] {
		models = append(models, cfg.ImageModel)
	}
	return models
}

func preferredImageModel(cfg config, provider providerConfig) string {
	if models := imageModelsFor(cfg, provider.ID); len(models) > 0 {
		return models[0]
	}
	return ""
}

func (a *app) setImageModelRegistered(provider, model string, registered bool) {
	provider, model = strings.TrimSpace(provider), strings.TrimSpace(model)
	if provider == "" || model == "" {
		return
	}
	items := append([]modelChoice(nil), a.cfg.ImageModels...)
	found := false
	out := items[:0]
	for _, item := range items {
		if item.Provider == provider && item.ID == model {
			found = true
			if !registered {
				continue
			}
		}
		out = append(out, item)
	}
	if registered && !found {
		out = append(out, modelChoice{Provider: provider, ID: model})
	}
	a.cfg.ImageModels = append([]modelChoice(nil), out...)
	if !registered && a.cfg.ImageProvider == provider && a.cfg.ImageModel == model {
		a.cfg.ImageModel = ""
		if a.imageModel != nil && a.imageProvider.GetUntracked() == provider {
			a.imageModel.Set("")
		}
	}
	if registered && a.cfg.ImageModel == "" {
		a.cfg.ImageProvider, a.cfg.ImageModel = provider, model
		if a.imageProvider != nil {
			a.imageProvider.Set(provider)
		}
		if a.imageModel != nil {
			a.imageModel.Set(model)
		}
	}
	if a.st != nil {
		a.st.change(func(c *config) {
			c.ImageModels = append([]modelChoice(nil), out...)
			c.ImageProvider, c.ImageModel = a.cfg.ImageProvider, a.cfg.ImageModel
		})
		a.saveConfigAsync()
	}
	a.bumpSettings()
}

func (a *app) openImageModelSettings() {
	a.openSettingsPane()
	a.openSettingsSection("models")
	a.selectModelSettingsPage("images")
}

func (a *app) imageModelsSettings() core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		provider := core.NewSignal(cx, a.cfg.ImageProvider)
		model := core.NewSignal(cx, "")
		manual := core.NewSignal(cx, "")
		colors := ui.ColorsOf(cx)
		providerItems := func() []base.SelectItem {
			var items []base.SelectItem
			for _, p := range a.providers.Get() {
				if p.Configured && strings.TrimSpace(p.BaseURL) != "" {
					items = append(items, base.SelectItem{Value: p.ID, Title: p.ID})
				}
			}
			return items
		}
		providerValue := provider.Get
		modelItems := func() []base.SelectItem {
			for _, p := range a.providers.Get() {
				if p.ID == providerValue() {
					return modelSettingsItems(p.Models, model.Get())
				}
			}
			return modelSettingsItems(nil, model.Get())
		}
		return a.providerSettingsPage("image-model-settings",
			ui.Text(apptext.T("生图模型"), viewkit.PanelTitleSize, ui.Semibold, colors.Text),
			core.Text{Content: apptext.T("这里只管理明确支持图片生成的模型，与聊天和看图模型分开。可从供应商目录选择，也可手动登记纯生图模型。"), Style: core.Style{FontSize: viewkit.PanelCaptionSize, LineHeight: viewkit.PanelLineHeight}, StyleFunc: ui.Colored(colors.Muted)},
			a.modelSettingsSelect(cx, modelSettingsPicker{id: "image-settings-provider", label: apptext.T("供应商"), placeholder: apptext.T("选择供应商"), search: apptext.T("搜索供应商"), empty: apptext.T("没有匹配的供应商"), items: providerItems, value: providerValue, onChange: func(id string) { provider.Set(id); model.Set("") }}),
			ui.Button{Text: apptext.T("添加供应商"), Variant: ui.ButtonSecondary, Size: ui.SizeSmall, TestID: "image-settings-add-provider", OnPress: func() { a.selectModelSettingsPage("providers") }},
			a.modelSettingsSelect(cx, modelSettingsPicker{id: "image-settings-default", label: apptext.T("图片模型"), placeholder: apptext.T("选择生图模型"), search: apptext.T("搜索生图模型"), empty: apptext.T("此供应商还没有登记生图模型"), items: func() []base.SelectItem {
				a.settingsTick()
				return registeredImageModelItems(a.cfg, providerValue())
			}, value: func() string {
				a.settingsTick()
				if a.cfg.ImageProvider == providerValue() {
					return a.cfg.ImageModel
				}
				return ""
			}, disabled: func() bool { return providerValue() == "" }, onChange: func(id string) {
				a.imageProvider.Set(providerValue())
				a.imageModel.Set(id)
				a.saveImageChoice(providerValue(), id, a.cfg.ImageSize)
			}}),
			a.modelSettingsSelect(cx, modelSettingsPicker{id: "image-settings-catalog-model", label: apptext.T("供应商目录中的模型"), placeholder: apptext.T("选择模型"), search: apptext.T("搜索模型名称或 ID"), empty: apptext.T("目录中没有模型；可在下方手动填写。"), items: modelItems, value: model.Get, disabled: func() bool { return providerValue() == "" }, onChange: model.Set}),
			ui.Button{Text: apptext.T("登记此模型"), Variant: ui.ButtonSecondary, Size: ui.SizeSmall, TestID: "image-model-register-catalog", Disabled: func() bool { return providerValue() == "" || model.Get() == "" }, OnPress: func() { a.setImageModelRegistered(providerValue(), model.Get(), true); model.Set("") }},
			core.View{Style: core.Style{Gap: 6, Padding: core.Edges{Top: 8}}, Children: []core.Node{
				ui.Text(apptext.T("手动登记模型 ID"), viewkit.PanelTextSize, ui.Medium, colors.Text),
				core.Input{Value: manual.Get, OnChange: manual.Set, Label: apptext.T("模型 ID"), Placeholder: "Kwai-Kolors/Kolors", TestID: "image-model-manual-id"},
				ui.Button{Text: apptext.T("登记手动模型"), Variant: ui.ButtonSecondary, Size: ui.SizeSmall, TestID: "image-model-register-manual", Disabled: func() bool { return providerValue() == "" || strings.TrimSpace(manual.Get()) == "" }, OnPress: func() { a.setImageModelRegistered(providerValue(), manual.Get(), true); manual.Set("") }},
			}},
			core.Dynamic(func(cx *core.Scope) core.Node {
				a.settingsTick()
				registered := imageModelsFor(a.cfg, providerValue())
				if len(registered) == 0 {
					return core.Text{Content: apptext.T("还没有生图模型"), Style: core.Style{FontSize: viewkit.PanelCaptionSize}, StyleFunc: ui.Colored(colors.Muted)}
				}
				rows := make([]core.Node, 0, len(registered))
				for _, id := range registered {
					id := id
					rows = append(rows, core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, Padding: core.Symmetric(7, 9), CornerRadius: 6, BorderWidth: 1, BorderColor: colors.Line()}, Children: []core.Node{
						core.Text{Content: id, MaxLines: 1, EllipsizeMode: core.EllipsizeMiddle, Style: core.Style{FlexGrow: 1, MinWidth: core.Pt(0), FontFamily: viewkit.MonoFont()}, StyleFunc: ui.Colored(colors.Text)},
						core.View{TestID: "image-model-remove-" + modelTestToken(id), Role: core.RoleButton, Label: apptext.T("移除模型"), OnPress: func(core.PressEvent) { a.setImageModelRegistered(providerValue(), id, false) }, Children: []core.Node{ui.Icon(lucide.X, 13, colors.Muted)}},
					}})
				}
				return core.View{TestID: "image-model-registered-list", Style: core.Style{Gap: 5, Padding: core.Edges{Top: 10}}, Children: append([]core.Node{ui.Text(apptext.T("已登记的生图模型"), viewkit.PanelTextSize, ui.Medium, colors.Text)}, rows...)}
			}),
		)
	})
}

func registeredImageModelItemsForProvider(cfg config, provider providerConfig, selected string) []base.SelectItem {
	models := make([]modelConfig, 0, len(provider.Models))
	seen := make(map[string]bool)
	for _, model := range provider.Models {
		if model.ID == "" {
			continue
		}
		for _, id := range imageModelsFor(cfg, provider.ID) {
			if id == model.ID {
				models = append(models, model)
				seen[id] = true
				break
			}
		}
	}
	items := modelSettingsItems(models, "")
	for _, id := range imageModelsFor(cfg, provider.ID) {
		if !seen[id] {
			items = append(items, base.SelectItem{Value: id, Title: id})
			seen[id] = true
		}
	}
	if selected != "" && !seen[selected] {
		items = append(items, base.SelectItem{Value: selected, Title: selected})
	}
	return items
}

func registeredImageModelItems(cfg config, provider string) []base.SelectItem {
	models := imageModelsFor(cfg, provider)
	items := make([]base.SelectItem, 0, len(models))
	for _, id := range models {
		items = append(items, base.SelectItem{Value: id, Title: id})
	}
	return items
}
