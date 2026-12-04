//go:build !js && !android && !ios

package workbench

import (
	"fmt"
	"hash/fnv"
	"sort"
	"strings"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/viewkit"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

func providerMatches(p providerInfo, query string) bool {
	if query == "" || strings.Contains(strings.ToLower(p.ID+" "+p.API+" "+p.BaseURL), query) {
		return true
	}
	for _, m := range p.Models {
		if strings.Contains(strings.ToLower(m.ID+" "+m.Name), query) {
			return true
		}
	}
	return false
}

func (a *app) configuredProviderCards() core.Node {
	h := a.providerManagerState()
	return core.Dynamic(func(cx *core.Scope) core.Node {
		a.settingsTick()
		colors := ui.ColorsOf(cx)
		query := strings.ToLower(strings.TrimSpace(a.providerQuery.Get()))
		var list []providerInfo
		for _, p := range a.providers.Get() {
			if p.Configured && providerMatches(p, query) {
				list = append(list, p)
			}
		}
		rank := map[string]int{}
		for i, id := range a.providerOrder() {
			rank[id] = i
		}
		sort.SliceStable(list, func(i, j int) bool { return rank[list[i].ID] < rank[list[j].ID] })
		if len(list) == 0 {
			message := apptext.T("还没有供应商。添加连接后，获取模型列表或手动添加模型，即可开始使用。")
			if query != "" {
				message = apptext.T("没有匹配的供应商，可清空搜索或添加新的供应商。")
			}
			return core.Text{Content: message, TestID: "provider-empty", Style: core.Style{FontSize: viewkit.PanelTextSize, LineHeight: viewkit.PanelLineHeight, Padding: core.Symmetric(18, 0)}, StyleFunc: ui.Colored(colors.Muted)}
		}
		selecting := h.selectingProviders.Get()
		limit := h.providerLimit.Get()
		rows := make([]core.Node, 0, min(len(list), limit)+1)
		for i, p := range list[:min(len(list), limit)] {
			rows = append(rows, a.configuredProviderRow(cx, p, selecting, query == "" && i > 0, query == "" && i < len(list)-1))
		}
		if len(list) > limit {
			rows = append(rows, viewkit.WrappingButton(ui.Button{Text: apptext.T("加载更多供应商（剩余 %d 个）", len(list)-limit), TestID: "provider-load-more", OnPress: func() { h.providerLimit.Update(func(n int) int { return n + 30 }) }}))
		}
		return core.View{Style: core.Style{Gap: 4}, Children: rows}
	})
}

func (a *app) configuredProviderRow(cx *core.Scope, p providerInfo, selecting, canMoveUp, canMoveDown bool) core.Node {
	h := a.providerManagerState()
	colors := ui.ColorsOf(cx)
	toggle := func() { selectionSet(h.selectedProviders, p.ID, !h.selectedProviders.GetUntracked()[p.ID]) }
	var actions []core.Node
	if selecting {
		actions = append(actions, ui.Checkbox{Label: p.ID, TestID: "provider-select-" + p.ID, Checked: func() bool { return h.selectedProviders.Get()[p.ID] }, OnChange: func(on bool) { selectionSet(h.selectedProviders, p.ID, on) }})
	}
	meta := apptext.T("%d 个模型", len(p.Models)) + endpointHostSuffix(p.BaseURL)
	actions = append(actions, base.Button{TestID: "provider-open-" + p.ID, Label: p.ID + " · " + meta, OnPress: func(core.PressEvent) {
		if selecting {
			toggle()
			return
		}
		a.openProviderWorkspace(p.ID, "connection")
	}, Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10, Padding: core.Symmetric(8, 10), CornerRadius: 8, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}, StyleFunc: func() core.Style {
		return core.Style{FocusVisible: ui.FocusRing(cx, -2), Hover: &core.Style{Background: colors.Hover()}}
	}, Children: []core.Node{
		ui.Icon(lucide.Server, 17, colors.Muted),
		core.View{Style: core.Style{Gap: 2, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}, Children: []core.Node{
			core.Text{Content: p.ID, MaxLines: 1, EllipsizeMode: core.EllipsizeMiddle, Style: core.Style{FontSize: viewkit.PanelTextSize, FontWeight: ui.Semibold}, StyleFunc: ui.Colored(colors.Text)},
			core.Text{Content: meta, MaxLines: 1, EllipsizeMode: core.EllipsizeTail, Style: core.Style{FontSize: viewkit.PanelCaptionSize}, StyleFunc: ui.Colored(colors.Muted)},
		}},
		ui.Icon(lucide.ChevronRight, 14, colors.Faint),
	}})
	var details core.Node
	if !selecting {
		actions = append(actions, ui.IconButton{Icon: lucide.Ellipsis, Label: apptext.T("更多供应商操作"), Size: viewkit.PanelActionSize, TestID: "provider-expand-" + p.ID, OnPress: func() { a.toggleProviderCard(p.ID) }})
		details = core.Show{When: func() bool { return a.providerCardOpen.Get() == p.ID }, Then: func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 4, Padding: core.Symmetric(0, 10)}, Children: []core.Node{
				ui.IconButton{Icon: lucide.ChevronUp, Label: apptext.T("上移"), Size: viewkit.PanelActionSize, TestID: "provider-order-up-" + p.ID, Disabled: func() bool { return !canMoveUp }, OnPress: func() { a.moveConfiguredProvider(p.ID, -1) }},
				ui.IconButton{Icon: lucide.ChevronDown, Label: apptext.T("下移"), Size: viewkit.PanelActionSize, TestID: "provider-order-down-" + p.ID, Disabled: func() bool { return !canMoveDown }, OnPress: func() { a.moveConfiguredProvider(p.ID, 1) }},
				ui.IconButton{Icon: lucide.Copy, Label: apptext.T("复制供应商"), Size: viewkit.PanelActionSize, TestID: "provider-clone-" + p.ID, OnPress: func() { a.cloneConfiguredProvider(p.ID) }},
				ui.IconButton{Icon: lucide.Trash, Label: apptext.T("删除供应商"), Size: viewkit.PanelActionSize, Tint: colors.Danger, TestID: "provider-delete-" + p.ID, OnPress: func() { a.deleteConfiguredProvider(p.ID) }},
			}}
		}}
	}
	children := []core.Node{core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4, MinWidth: core.Pt(0)}, Children: actions}}
	if details != nil {
		children = append(children, details)
	}
	return core.View{TestID: "provider-card-" + p.ID, Style: core.Style{Gap: 2, Padding: core.Edges{Left: 4, Right: 4}, MinWidth: core.Pt(0), FlexShrink: core.NoShrink, CornerRadius: 8, BorderWidth: 1}, StyleFunc: func() core.Style {
		background := colors.Surface()
		if selecting && h.selectedProviders.Get()[p.ID] {
			background = colors.Pressed()
		}
		return core.Style{Background: background, BorderColor: colors.Line()}
	}, Children: children}
}

func (a *app) toggleProviderCard(id string) {
	if a.providerCardOpen.GetUntracked() == id {
		a.providerCardOpen.Set("")
	} else {
		a.providerCardOpen.Set(id)
	}
}

func (a *app) fetchedModelPicker(provider providerInfo, fetched []modelConfig) core.Node {
	h := a.providerManagerState()
	return core.Func(func(cx *core.Scope) core.Node {
		search := core.NewHolder(cx, func(*core.Scope) core.Node {
			return ui.Input{Value: a.providerModelQuery.Get, OnChange: func(v string) { a.providerModelQuery.Set(v); h.fetchedLimit.Set(30) }, Label: apptext.T("筛选模型"), Placeholder: apptext.T("搜索远程模型名称或 ID"), TestID: "provider-fetched-filter-" + provider.ID}
		})
		return core.Dynamic(func(cx *core.Scope) core.Node {
			colors := ui.ColorsOf(cx)
			query := strings.ToLower(strings.TrimSpace(a.providerModelQuery.Get()))
			existing := map[string]bool{}
			for _, m := range provider.Models {
				existing[m.ID] = true
			}
			selected := a.providerFetchedSelected.Get()
			selectedCount := 0
			for id, on := range selected {
				if on && !existing[id] {
					selectedCount++
				}
			}
			var rows []core.Node
			available := 0
			limit := h.fetchedLimit.Get()
			for _, entry := range fetched {
				m := entry
				if existing[m.ID] || (query != "" && !strings.Contains(strings.ToLower(m.ID+" "+m.Name), query)) {
					continue
				}
				available++
				if available > limit {
					continue
				}
				label := m.Name
				if label == "" {
					label = m.ID
				}
				rows = append(rows, core.View{TestID: "provider-fetched-card-" + modelTestToken(m.ID), Style: providerModelCardStyle(cx), StyleFunc: func() core.Style {
					border := colors.Line()
					if a.providerFetchedSelected.Get()[m.ID] {
						border = colors.Accent()
					}
					return core.Style{BorderColor: border}
				}, Children: []core.Node{
					ui.Checkbox{Text: label, TestID: "provider-fetched-model-" + modelTestToken(provider.ID) + "-" + modelTestToken(m.ID), Checked: func() bool { return a.providerFetchedSelected.Get()[m.ID] }, OnChange: func(on bool) {
						selectionSet(a.providerFetchedSelected, m.ID, on)
					}},
					providerModelCapabilities(cx, m),
				}})
			}
			selectLabel := apptext.T("全选")
			if query != "" {
				selectLabel = apptext.T("选择搜索结果")
			}
			content := []core.Node{
				ui.Text(apptext.T("选择要添加的模型"), 13, ui.Semibold, colors.Text),
				ui.Text(apptext.T("已选 %d 个；搜索不会清除已选项。仅添加勾选的模型。", selectedCount), 11, ui.Regular, colors.Muted),
				search.Place(),
				core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8}, Children: []core.Node{
					viewkit.WrappingButton(ui.Button{Text: selectLabel, Size: ui.SizeSmall, Variant: ui.ButtonGhost, TestID: "provider-fetched-select-visible", Disabled: func() bool { return available == 0 }, OnPress: func() {
						next := map[string]bool{}
						for id, v := range a.providerFetchedSelected.GetUntracked() {
							next[id] = v
						}
						for _, m := range fetched {
							if !existing[m.ID] && (query == "" || strings.Contains(strings.ToLower(m.ID+" "+m.Name), query)) {
								next[m.ID] = true
							}
						}
						a.providerFetchedSelected.Set(next)
					}}),
					viewkit.WrappingButton(ui.Button{Text: apptext.T("取消全选"), Size: ui.SizeSmall, Variant: ui.ButtonGhost, TestID: "provider-fetched-clear", Disabled: func() bool { return selectedCount == 0 }, OnPress: func() { a.providerFetchedSelected.Set(map[string]bool{}) }}),
				}},
			}
			content = append(content, core.View{TestID: "provider-fetched-grid", Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8, MinWidth: core.Pt(0)}, Children: rows})
			if available == 0 {
				content = append(content, ui.Text(apptext.T("没有可添加的新模型；已有模型不会重复添加。"), 11, ui.Regular, colors.Muted))
			}
			if available > limit {
				content = append(content, ui.Button{Text: apptext.T("加载更多（剩余 %d 个）", available-limit), Variant: ui.ButtonGhost, TestID: "provider-fetched-load-more", OnPress: func() { h.fetchedLimit.Update(func(n int) int { return n + 30 }) }})
			}
			content = append(content, ui.Button{Text: apptext.T("添加所选（%d）", selectedCount), Size: ui.SizeSmall, Variant: ui.ButtonPrimary, TestID: "provider-fetched-add-" + provider.ID, Disabled: func() bool { return selectedCount == 0 || a.providerModelWriteBusy.Get() }, OnPress: func() { a.addSelectedProviderModels(provider) }})
			return core.View{Style: core.Style{Gap: 9, Padding: core.Symmetric(12, 0)}, Children: content}
		})
	})
}

func modelTestToken(value string) string {
	var out strings.Builder
	for _, r := range value {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			out.WriteRune(r)
		} else {
			out.WriteByte('-')
		}
	}
	token := strings.Trim(out.String(), "-")
	if token == value && token != "" {
		return token
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(value))
	return fmt.Sprintf("%s-%08x", token, h.Sum32())
}

func endpointHostSuffix(baseURL string) string {
	if host := providerEndpointHost(baseURL); host != "" {
		return " · " + host
	}
	return ""
}
