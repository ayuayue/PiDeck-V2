//go:build !js && !android && !ios

package workbench

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"

	"example.com/pideck/internal/apptext"
)

const tailcatInstallURL = "https://github.com/tailscale/tailcat/blob/main/INSTALL.md"

func (a *app) remoteTailcatSetup(remoteRunning bool) core.Node {
	return core.Dynamic(func(cx *core.Scope) core.Node {
		colors := ui.ColorsOf(cx)
		h := a.remote
		state := h.tailcat.view.Get()
		action := func(label, id string, onPress func()) ui.Button {
			return ui.Button{Text: label, TestID: "remote-tailcat-" + id, OnPress: onPress,
				Variant: ui.ButtonSecondary, Size: ui.SizeSmall}
		}
		install := action(apptext.T("安装说明"), "install", func() { a.cx.OpenURL(tailcatInstallURL, nil) })
		check := action(apptext.T("重新检测"), "check", h.detectTailcat)
		var note string
		var actions []core.Node
		switch {
		case state.resetting:
			note = apptext.T("正在重置 Tailcat 配对…")
		case state.checking:
			note = apptext.T("正在检测 Tailcat…")
		case !state.checked:
			note = apptext.T("检测这台电脑上的 Tailcat。")
			actions = []core.Node{check}
		case state.path == "":
			note = apptext.T("未检测到 Tailcat。按官方说明安装后，返回这里重新检测。")
			actions = []core.Node{install, check}
		case state.checkFailed:
			note = apptext.T("找到 Tailcat，但无法运行。请检查安装后重试。")
			actions = []core.Node{install, check}
		case state.phase == tailcatStarting:
			note = apptext.T("正在启动 Tailcat 隧道…")
			actions = []core.Node{action(apptext.T("停止"), "stop", func() { h.setTailcatEnabled(false) })}
		case state.phase == tailcatStopping:
			note = apptext.T("正在停止 Tailcat 隧道…")
		case state.phase == tailcatListening:
			note = apptext.T("手机首页选择「通过 Tailcat 连接」，扫描下方配对码即可使用这台电脑的项目、模型和配置。无需安装手机本机运行环境。其他设备可使用连接命令。")
			actions = []core.Node{
				action(apptext.T("手机扫码连接"), "qr", func() {
					if link := h.tailcatPairingLink(); link != "" {
						a.showQR(link)
					}
				}),
				action(apptext.T("复制配对链接"), "pair", func() {
					if link := h.tailcatPairingLink(); link != "" {
						a.cx.SetClipboard(link)
						a.toast(ui.ToastSuccess, "已复制", "")
					}
				}),
				action(apptext.T("复制连接命令"), "command", func() {
					if live := h.tailcat.view.GetUntracked(); live.phase == tailcatListening {
						a.cx.SetClipboard(tailcatForwardCommand(live.address, live.port))
						a.toast(ui.ToastSuccess, "已复制", "")
					}
				}),
				action(apptext.T("复制浏览器链接"), "link", func() {
					if h.tailcat.view.GetUntracked().phase == tailcatListening {
						a.cx.SetClipboard(remoteLink("127.0.0.1", tailcatClientPort, h.currentToken()))
						a.toast(ui.ToastSuccess, "已复制", "")
					}
				}),
				action(apptext.T("停止"), "stop", func() { h.setTailcatEnabled(false) }),
			}
		default:
			note = apptext.T("已安装 Tailcat，可以为 PiDeck 远程服务启动隧道。")
			switch {
			case !remoteRunning:
				note = apptext.T("已安装 Tailcat。先在上方开启「允许手机连接」，再启动隧道。")
			case state.identityFailed:
				note = apptext.T("无法创建或读取 Tailcat 身份。请检查目录权限；已有身份损坏时请使用重置入口。")
			case state.timedOut:
				note = apptext.T("Tailcat 启动超时。请检查网络后重试。")
			case state.failed:
				note = apptext.T("Tailcat 隧道已退出。请检查网络或更新 Tailcat 后重试。")
			}
			start := action(apptext.T("启动隧道"), "start", h.startTailcat)
			start.Disabled = func() bool { return !remoteRunning }
			actions = []core.Node{start, check}
		}
		if !state.resetting && !state.checking && state.checked {
			actions = append(actions, action(apptext.T("重置 Tailcat 配对"), "reset", h.confirmResetTailcat))
		}
		rows := []core.Node{core.Text{Content: note, Style: core.Style{FontSize: 11, LineHeight: 16}, StyleFunc: ui.Colored(colors.Muted)}}
		if len(actions) != 0 {
			rows = append(rows, core.View{Style: core.Style{Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignCenter, Gap: 6}, Children: actions})
		}
		if state.enabled {
			rows = append(rows, ui.Text(apptext.T("已记住启用状态；下次打开 PiDeck 并开启远程服务时会恢复隧道。停止后仍保留配对身份。"), 10.5, ui.Regular, colors.Faint))
			if state.phase == tailcatIdle && !state.resetting {
				rows = append(rows, action(apptext.T("停止"), "disable", func() { h.setTailcatEnabled(false) }))
			}
		}
		if state.phase == tailcatListening {
			rows = append(rows, ui.Text(apptext.T("二维码、配对链接、连接命令和浏览器链接均含凭据，请只分享给可信的使用者。"), 10.5, ui.Regular, colors.Faint))
		}
		return core.View{Style: core.Style{Gap: 5, Padding: core.Symmetric(4, 2)}, Children: rows}
	})
}
