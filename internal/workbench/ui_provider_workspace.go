//go:build !js && !android && !ios

package workbench

import (
	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/viewkit"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

func (a *app) openProviderWorkspace(id, tab string) {
	h := a.providerManagerState()
	if a.providerOpen.GetUntracked() && h.embedded.GetUntracked() && a.providerID.GetUntracked() == id {
		a.selectProviderTab(tab)
		return
	}
	a.withProviderDraft(func() {
		a.loadProviderSection(id, tab, nil)
		h.embedded.Set(true)
	})
}

// A successful create, rename or clone returns to the caller's editor surface.
func (a *app) reloadProviderSection(id, tab string) {
	h := a.providerManagerState()
	embedded := h.embedded.GetUntracked()
	a.loadProviderSection(id, tab, nil)
	h.embedded.Set(embedded)
}

func (a *app) selectModelSettingsPage(page string) {
	h := a.providerManagerState()
	if h.page.GetUntracked() == page {
		return
	}
	if a.providerOpen.GetUntracked() && h.embedded.GetUntracked() {
		a.withProviderDraft(func() {
			a.dismissProviderManager()
			h.page.Set(page)
		})
		return
	}
	h.page.Set(page)
}

func (a *app) providerWorkspace() core.Node {
	h := a.providerManagerState()
	editing := func() bool { return a.providerOpen.Get() && h.embedded.Get() && a.providerID.Get() != "" }
	return core.View{Style: ui.FillRest, Children: []core.Node{
		core.Show{When: editing, Then: a.providerWorkspaceEditor},
		core.Show{When: func() bool { return !editing() }, Then: a.providerWorkspaceList},
	}}
}

func (a *app) providerWorkspaceEditor(cx *core.Scope) core.Node {
	h := a.providerManagerState()
	return core.Scroll{TestID: "settings-content", Style: ui.FillRest, Children: []core.Node{
		core.View{TestID: "provider-dialog", Style: core.Style{MinWidth: core.Pt(0), FlexGrow: 1, Padding: core.Edges{Right: viewkit.PanelInset, Bottom: viewkit.PanelInset}}, StyleFunc: func() core.Style {
			if h.tab.Get() != "models" || h.modelForm.Get() || h.modelAdvancedOpen.Get() {
				return core.Style{}
			}
			height := 12 * viewkit.PanelControlSize * core.Points(max(1, cx.Env().FontScale()))
			return core.Style{Height: core.Pt(height), MinHeight: core.Pt(height)}
		}, Children: []core.Node{core.Dynamic(a.providerManagerContent)}},
	}}
}

func (a *app) providerWorkspaceList(cx *core.Scope) core.Node {
	h := a.providerManagerState()
	return core.View{TestID: "provider-workspace", Style: ui.FillRest.Merge(core.Style{Gap: viewkit.PanelGap, MinHeight: core.Pt(0), MinWidth: core.Pt(0)}), Children: []core.Node{
		core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignCenter, Gap: 8, Padding: core.Edges{Right: viewkit.PanelInset}}, Children: []core.Node{
			ui.Input{Value: a.providerQuery.Get, OnChange: func(v string) {
				a.providerQuery.Set(v)
				h.providerLimit.Set(30)
				a.scrollStashFor("providerSettings:list").Reset()
			}, Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), FlexBasis: core.Pt(180), MinWidth: core.Pt(0)}, Placeholder: apptext.T("搜索供应商或模型"), Label: apptext.T("筛选供应商"), TestID: "provider-filter"},
			viewkit.WrappingButton(ui.Button{Text: apptext.T("添加供应商"), Icon: lucide.Plus, Variant: ui.ButtonPrimary, Size: ui.SizeSmall, TestID: "provider-add", OnPress: func() { a.openProviderWorkspace("", "connection") }}),
		}},
		a.scrollStashFor("providerSettings:list").Bind(cx, core.Scroll{TestID: "settings-content", Style: ui.FillRest.Merge(core.Style{MinHeight: core.Pt(0)}), Children: []core.Node{
			core.View{Style: core.Style{Gap: viewkit.PanelGap, Padding: core.Edges{Right: viewkit.PanelInset, Bottom: viewkit.PanelInset}}, Children: []core.Node{
				a.providerBatchActions(),
				a.configuredProviderCards(),
				core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 8}, Children: []core.Node{
					viewkit.WrappingButton(ui.Button{Text: apptext.T("管理 pi 登录与密钥"), Variant: ui.ButtonGhost, Size: ui.SizeSmall, TestID: "models-manage-credentials", OnPress: func() { a.openSettingsSection("credentials") }}),
					viewkit.WrappingButton(ui.Button{Text: apptext.T("高级：编辑 models.json"), Variant: ui.ButtonGhost, Size: ui.SizeSmall, TestID: "models-json-edit", OnPress: func() { a.openPiConfigFile("models.json") }}),
				}},
				a.tokenDanceGroup(),
			}},
		}}),
	}}
}
