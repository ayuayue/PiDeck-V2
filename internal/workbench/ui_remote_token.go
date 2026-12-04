//go:build !js && !android && !ios

package workbench

import (
	"example.com/pideck/internal/apptext"
	"example.com/pideck/internal/viewkit"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

// remoteTokenSettings keeps an unsaved token separate from the active one.
func (a *app) remoteTokenSettings() core.Node {
	return core.Func(func(cx *core.Scope) core.Node {
		colors := ui.ColorsOf(cx)
		editing := core.NewSignal(cx, false)
		draft := core.NewSignal(cx, "")
		failure := core.NewSignal(cx, "")
		save := func() {
			if !a.remote.setToken(draft.GetUntracked()) {
				failure.Set(apptext.T("令牌不能为空，且只能包含英文字母、数字和英文符号（不含空格）。"))
				return
			}
			editing.Set(false)
			draft.Set("")
			a.toast(ui.ToastInfo, "访问令牌已更新", "旧手机会在下一次请求时断开。")
		}
		return core.View{Style: core.Style{Gap: 5, Padding: core.Symmetric(6, 2)}, Children: []core.Node{
			setRow("访问令牌", "手机端连接时需要；修改或重新生成后，旧令牌立即失效。", nil),
			core.Show{When: func() bool { return !editing.Get() }, Then: func(*core.Scope) core.Node {
				return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6}, Children: []core.Node{
					core.Text{ContentFunc: func() string {
						token := a.remote.state.Get().Token
						if token == "" {
							return apptext.T("启用后生成")
						}
						return token
					}, TestID: "remote-token-current", MaxLines: 2, EllipsizeMode: core.EllipsizeMiddle,
						Style:     core.Style{FontFamily: viewkit.MonoFont(), FontSize: 10, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
						StyleFunc: ui.Colored(colors.Muted)},
					ui.Button{Text: apptext.T("编辑"), Variant: ui.ButtonGhost, Size: ui.SizeSmall, TestID: "remote-token-edit", OnPress: func() {
						draft.Set(a.remote.currentToken())
						failure.Set("")
						editing.Set(true)
					}},
					ui.Button{Text: apptext.T("复制"), Variant: ui.ButtonGhost, Size: ui.SizeSmall, TestID: "remote-token-copy",
						Disabled: func() bool { return a.remote.state.Get().Token == "" },
						OnPress:  func() { a.copyText(a.remote.currentToken(), "访问令牌") }},
					ui.Button{Text: apptext.T("重新生成"), Variant: ui.ButtonGhost, Size: ui.SizeSmall, TestID: "remote-token-regenerate", OnPress: func() {
						a.remote.rotateToken()
						a.toast(ui.ToastInfo, "访问令牌已重新生成", "旧手机会在下一次请求时断开。")
					}},
				}}
			}},
			core.Show{When: editing.Get, Then: func(*core.Scope) core.Node {
				return core.View{Style: core.Style{Gap: 4}, Children: []core.Node{
					core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6}, Children: []core.Node{
						ui.Input{Value: draft.Get, OnChange: func(v string) { draft.Set(v); failure.Set("") }, OnSubmit: func(string) { save() },
							Label: apptext.T("访问令牌"), TestID: "remote-token-input", AutoFocus: true,
							Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}},
						ui.Button{Text: apptext.T("保存"), Variant: ui.ButtonPrimary, Size: ui.SizeSmall, TestID: "remote-token-save", OnPress: save,
							Disabled: func() bool { return draft.Get() == a.remote.state.Get().Token }},
						ui.Button{Text: apptext.T("取消"), Variant: ui.ButtonGhost, Size: ui.SizeSmall, TestID: "remote-token-cancel", OnPress: func() {
							editing.Set(false)
							draft.Set("")
						}},
					}},
					core.Text{ContentFunc: failure.Get, TestID: "remote-token-error", Style: core.Style{FontSize: 10.5, LineHeight: 15}, StyleFunc: ui.Colored(colors.Danger)},
				}}
			}},
		}}
	})
}
