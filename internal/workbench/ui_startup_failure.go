//go:build !js && !android && !ios

package workbench

// The startup failure screen: what the window shows when the data directory
// or the legacy profile copy did not finish. Nothing below it can be built
// without the store, so this screen owns the whole window and offers the
// moves that make a retry possible.

import (
	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/viewkit"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

// startupFailureScreen explains why startup stopped, and how to get past it.
func startupFailureScreen(cx *core.Scope, failure *appStoreResult, retry, discard func()) core.Node {
	colors := ui.ColorsOf(cx)
	title := apptext.T("打不开数据目录")
	hint := apptext.T("应用要先打开自己的数据目录才能启动。排除问题后重试，界面会重新准备一次。")
	var lines []core.Node
	if failure.migration {
		title = apptext.T("旧版数据还没搬完")
		hint = apptext.T("第一次启动会把旧版 PiDeck 的目录复制到 Pinica 自己的目录。这次复制没有完成，应用没有继续启动，也没有把半份数据当成新配置。")
		lines = append(lines, core.Text{
			Content:   apptext.T("常见原因是旧版 PiDeck 还在运行，占着要复制的文件。先正常退出旧版（含托盘和开发实例），再重试；也可以让「重新迁移」删掉这份没搬完的新副本，从头复制一次。旧目录不会被改动。"),
			MaxLines:  6,
			Style:     core.Style{FontSize: 12, LineHeight: 18},
			StyleFunc: ui.Colored(colors.Muted),
		})
	}
	detail := ""
	if failure.err != nil {
		detail = failure.err.Error()
	}
	card := []core.Node{
		ui.Icon(lucide.Database, 28, colors.Danger),
		core.Text{Content: title, Style: core.Style{FontSize: 17, FontWeight: ui.Semibold, TextAlign: core.TextAlignCenter},
			StyleFunc: ui.Colored(colors.Text)},
		core.Text{Content: hint, MaxLines: 4, Style: core.Style{FontSize: 12, LineHeight: 18, TextAlign: core.TextAlignCenter},
			StyleFunc: ui.Colored(colors.Muted)},
	}
	card = append(card, lines...)
	if detail != "" {
		card = append(card, core.Scroll{TestID: "startup-failure-detail", Style: core.Style{MaxHeight: core.Pt(180), Width: core.Pct(100), Padding: core.All(9),
			Background: colors.Inset(), CornerRadius: 8, BorderWidth: 1, BorderColor: colors.Border()}, Children: []core.Node{
			core.Text{Content: detail, Selectable: core.SelectableOn,
				Style: core.Style{FontFamily: viewkit.MonoFont(), FontSize: 10, LineHeight: 15, Padding: core.Edges{Right: viewkit.PanelInset}}, StyleFunc: ui.Colored(colors.Danger)},
		}})
	}
	if failure.dir != "" {
		card = append(card, core.Text{Content: apptext.T("数据目录：") + failure.dir, MaxLines: 2, EllipsizeMode: core.EllipsizeMiddle,
			Style: core.Style{FontFamily: viewkit.MonoFont(), FontSize: 10, TextAlign: core.TextAlignCenter}, StyleFunc: ui.Colored(colors.Faint)})
	}
	buttons := []core.Node{
		ui.Button{Text: apptext.T("重试"), Variant: ui.ButtonPrimary, Size: ui.SizeSmall, TestID: "startup-retry", OnPress: retry},
	}
	if failure.migration {
		buttons = append(buttons, ui.Button{Text: apptext.T("重新迁移"), Variant: ui.ButtonSecondary, Size: ui.SizeSmall, TestID: "startup-discard",
			OnPress: discard})
	}
	if failure.dir != "" {
		dir := failure.dir
		buttons = append(buttons, ui.Button{Text: apptext.T("打开数据目录"), Variant: ui.ButtonGhost, Size: ui.SizeSmall, TestID: "startup-open",
			OnPress: func() { cx.OpenURL(fileURL(dir), nil) }})
	}
	card = append(card, core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, Gap: 6, JustifyContent: core.JustifyCenter}, Children: buttons})
	return core.View{TestID: "startup-failure", Style: core.Style{FlexGrow: 1, AlignItems: core.AlignCenter, JustifyContent: core.JustifyCenter,
		Padding: core.All(28)}, StyleFunc: func() core.Style { return core.Style{Background: colors.Background()} },
		Children: []core.Node{core.View{Style: core.Style{AlignItems: core.AlignCenter, Gap: 10, Width: core.Pct(100), MaxWidth: core.Pt(560)},
			Children: card}}}
}
