//go:build !js && !android && !ios

package workbench

import (
	"strconv"
	"strings"

	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/viewkit"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/nsgo-dev/nsgo/updater"
)

// updateCount derives the badge from the two version owners, including the
// selected pi runtime. Opening settings does not acknowledge an install.
func (a *app) updateCount() int {
	count := 0
	if updater.Status(a.cx).Available != "" {
		count++
	}
	if a.piUpdate.Get().available(a.env.Get()) {
		count++
	}
	return count
}

func (a *app) updateCountBadge(id string) core.Node {
	return core.Show{When: func() bool { return a.updateCount() > 0 }, Then: func(cx *core.Scope) core.Node {
		colors := ui.ColorsOf(cx)
		return core.View{Style: core.Style{PointerEvents: core.PointerEventsNone}, Children: []core.Node{
			core.Text{ContentFunc: func() string { return strconv.Itoa(a.updateCount()) }, TestID: id,
				Style: core.Style{FontSize: viewkit.PanelCaptionSize, LineHeight: 16, FontWeight: ui.Semibold,
					MinWidth: core.Pt(16), Padding: core.Symmetric(0, 4), CornerRadius: 8, TextAlign: core.TextAlignCenter},
				StyleFunc: func() core.Style { return core.Style{Background: colors.AccentFill(), Color: colors.OnAccent()} }},
		}}
	}}
}

func (a *app) settingsButton() core.Node {
	return core.View{Style: core.Style{Width: core.Pt(30), Height: core.Pt(30)}, Children: []core.Node{
		hint("设置", ui.IconButton{Icon: lucide.Settings, Label: apptext.T("设置"), Size: 30, IconSize: 15.5, TestID: "rail-settings",
			Selected: func() bool { return a.paneVisible() && a.activePane.Get() == paneSettings }, OnPress: func() {
				if a.updateCount() > 0 {
					a.openSettingsSection("about")
				}
				a.openSettingsPane()
			}}),
		core.View{Style: core.Style{Position: core.Absolute, Top: core.Pt(-2), Right: core.Pt(-4), PointerEvents: core.PointerEventsNone},
			Children: []core.Node{a.updateCountBadge("settings-update-count")}},
	}}
}

func (a *app) openUpdateSettings(section string) {
	a.brandOpen.Set(false)
	a.openSettingsSection(section)
	a.openSettingsPane()
}

// settingsUpdateGuidance links to update actions outside the current section.
// On the destination page, show the actual update action instead of its shortcut.
func (a *app) settingsUpdateGuidance() core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		_ = a.langRev.Get()
		state, pi, info := updater.Status(cx), a.piUpdate.Get(), a.env.Get()
		section := a.settingsTab.Get()
		showApp := section != "about" && state.Available != ""
		showPi := section != "env" && pi.available(info)
		if !showApp && !showPi {
			return nil
		}
		colors := ui.ColorsOf(cx)
		rows := []core.Node{ui.Text(apptext.T("可用更新"), viewkit.PanelTextSize, ui.Semibold, colors.Text)}
		row := func(id, version, source, label, section string) core.Node {
			return core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignCenter, Gap: 8, MinWidth: core.Pt(0)}, Children: []core.Node{
				core.View{Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Gap: 2}, Children: []core.Node{
					core.Text{TestID: id + "-version", Content: version,
						Style: core.Style{FontSize: viewkit.PanelTextSize, LineHeight: viewkit.PanelLineHeight}, StyleFunc: ui.Colored(colors.Text)},
					core.Text{TestID: id + "-source", Content: source,
						Style: core.Style{FontSize: viewkit.PanelCaptionSize, LineHeight: 18}, StyleFunc: ui.Colored(colors.Muted)},
				}},
				viewkit.WrappingButton(ui.Button{Text: label, TestID: id + "-open", Variant: ui.ButtonSecondary, Size: ui.SizeSmall,
					OnPress: func() { a.openSettingsSection(section) }}),
			}}
		}
		if showApp {
			rows = append(rows, row("settings-update-app", "PiDeck · "+apptext.T("已安装 %s，可更新至 %s。", brandVersion(), state.Available),
				apptext.T("PiDeck 应用 · 来源：GitHub Releases"), apptext.T("前往关于更新"), "about"))
		}
		if showPi {
			rows = append(rows, row("settings-update-pi", "pi · "+apptext.T("已安装 %s，npm 最新版 %s。", info.PiVersion, pi.Latest),
				apptext.T("pi 运行时 · 来源：npm"), apptext.T("前往运行环境更新"), "env"))
		}
		return core.Scroll{TestID: "settings-update-guidance", Style: core.Style{MaxHeight: core.Pct(40), FlexShrink: core.NoShrink, Margin: core.Edges{Top: 12, Right: 20, Left: 20}},
			Children: []core.Node{core.View{Style: core.Style{Gap: 8, Padding: core.All(12), Margin: core.Edges{Right: scrollbarGutter}, CornerRadius: 8, MinWidth: core.Pt(0)},
				StyleFunc: func() core.Style {
					return core.Style{Background: colors.Inset(), BorderWidth: 1, BorderColor: colors.AccentFill()}
				}, Children: rows}}}
	})
}

// updateDetails owns its reactive subtrees so changing a version does not
// rebuild the surrounding popover or its open runtime disclosure.
func (a *app) updateDetails(prefix string, compact bool) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		colors := ui.ColorsOf(cx)
		state, pi, info := updater.Status(cx), a.piUpdate.Get(), a.env.Get()
		var rows []core.Node
		text := func(value, id string) core.Node {
			return core.Text{Content: value, TestID: id,
				Style:     core.Style{FontSize: viewkit.PanelCaptionSize, LineHeight: viewkit.PanelLineHeight, MinWidth: core.Pt(0), FlexShrink: core.Shrink(1)},
				StyleFunc: ui.Colored(colors.Text)}
		}
		row := func(name, version, id string, details, actions []core.Node) core.Node {
			children := []core.Node{ui.Text(name, viewkit.PanelTextSize, ui.Semibold, colors.Text), text(version, id+"-version")}
			children = append(children, details...)
			children = append(children, core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 6}, Children: actions})
			return core.View{TestID: id, Style: core.Style{Gap: 4, MinWidth: core.Pt(0)}, Children: children}
		}
		if state.Available != "" {
			notes := strings.TrimSpace(state.Notes)
			if notes == "" {
				notes = apptext.T("暂无发布说明，可查看发布记录。")
			}
			lines := 0
			if compact {
				lines = 2
			}
			action := func() { updater.Check(a.cx) }
			label := apptext.T("更新到 %s", state.Available)
			if compact {
				label, action = apptext.T("查看更新"), func() { a.openUpdateSettings("about") }
			}
			rows = append(rows, row("PiDeck", apptext.T("已安装 %s，可更新至 %s。", brandVersion(), state.Available), prefix+"-app",
				[]core.Node{text(apptext.T("PiDeck 应用 · 来源：GitHub Releases"), prefix+"-app-source"), core.Text{Content: notes, TestID: prefix + "-app-notes", MaxLines: lines, EllipsizeMode: core.EllipsizeTail,
					Style: core.Style{FontSize: viewkit.PanelCaptionSize, LineHeight: viewkit.PanelLineHeight, MinWidth: core.Pt(0), FlexShrink: core.Shrink(1)}, StyleFunc: ui.Colored(colors.Muted)}},
				[]core.Node{ui.Button{Text: label, Variant: ui.ButtonSecondary, Size: ui.SizeSmall, TestID: prefix + "-app-open", OnPress: action},
					ui.Button{Text: apptext.T("发布记录"), Variant: ui.ButtonGhost, Size: ui.SizeSmall, TestID: prefix + "-app-releases",
						OnPress: func() { a.cx.OpenURL(appRepoURL+"/releases", nil) }}}))
		}
		if pi.available(info) {
			label := apptext.T("查看更新")
			if !compact {
				label = apptext.T("前往运行环境更新")
			}
			rows = append(rows, row("pi", apptext.T("已安装 %s，npm 最新版 %s。", info.PiVersion, pi.Latest), prefix+"-pi",
				[]core.Node{text(apptext.T("pi 运行时 · 来源：npm"), prefix+"-pi-source")},
				[]core.Node{ui.Button{Text: label, Variant: ui.ButtonSecondary, Size: ui.SizeSmall, TestID: prefix + "-pi-open",
					OnPress: func() { a.openUpdateSettings("env") }},
					ui.Button{Text: apptext.T("发布记录"), Variant: ui.ButtonGhost, Size: ui.SizeSmall, TestID: prefix + "-pi-releases",
						OnPress: func() { a.cx.OpenURL("https://github.com/badlogic/pi-mono/releases", nil) }}}))
		}
		if len(rows) == 0 {
			return nil
		}
		return core.View{TestID: prefix, Style: core.Style{Gap: 12, MinWidth: core.Pt(0), Padding: core.All(8)}, Children: rows}
	})
}
