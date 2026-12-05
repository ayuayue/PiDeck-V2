package client

import (
	"example.com/pideck/internal/apptext"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

// The choice only changes the connection form, never the phone's local host.
func (a *mobileApp) chooseTailcatConnection(selected bool) {
	if a.connected.GetUntracked() || a.busy.GetUntracked() || a.tailcat.owned {
		a.disconnect()
	}
	if !selected && (a.tailcat.saved != "" || isTailcatInput(a.server.GetUntracked())) {
		a.tailcat.saved = ""
		a.server.Set("")
		a.token.Set("")
	}
	a.tailcat.selected.Set(selected)
	a.err.Set("")
}

func (a *mobileApp) tailcatConnectionChoice(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	return core.Dynamic(func(cx *core.Scope) core.Node {
		if !a.tailcat.selected.Get() {
			return ui.Button{Text: apptext.T("通过 Tailcat 连接"), TestID: "mobile-tailcat", Variant: ui.ButtonSecondary, Size: ui.SizeLarge,
				OnPress: func() { a.chooseTailcatConnection(true) }}
		}
		note := apptext.T("在电脑「设置 → 手机与远程 → Tailcat」启动隧道，扫描「手机扫码连接」的二维码。使用电脑的项目、模型和配置，无需安装手机本机运行环境。")
		if !a.tailcat.enabled {
			note = tailcatUnavailableText()
		}
		return core.View{TestID: "mobile-tailcat-help", Style: core.Style{Gap: 8}, Children: []core.Node{
			ui.Text(apptext.T("通过 Tailcat 连接"), 16, ui.Semibold, colors.Text),
			core.Text{Content: note, Style: core.Style{FontSize: 12, LineHeight: 18}, StyleFunc: ui.Colored(colors.Muted)},
			ui.Button{Text: apptext.T("使用其他连接方式"), TestID: "mobile-tailcat-back", Variant: ui.ButtonGhost,
				OnPress: func() { a.chooseTailcatConnection(false) }},
		}}
	})
}

func (a *mobileApp) connectionInputDisabled() bool {
	return a.busy.Get() || (a.tailcat.selected.Get() && !a.tailcat.enabled)
}

func (a *mobileApp) connectionCanRetry() bool {
	return !a.tailcat.selected.Get() || isTailcatInput(a.server.Get()) || a.tailcat.saved != ""
}
