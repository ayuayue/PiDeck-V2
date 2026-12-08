//go:build !js && !android && !ios

package workbench

// The desktop and phone builds' entry: the workbench, or the remote client
// when the target is iOS, Android or a preview (PIDECK_V2_MOBILE=1).

import (
	"errors"

	"example.com/pideck/internal/apptext"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

// Root builds the app once; signals drive everything after that. The
// phone build shows the remote client instead of the desktop workbench.
// The whole interface sits under an error boundary, so a panic in one
// screen becomes a crash screen and a crash log instead of a dead app.
func Root(cx *core.Scope) core.Node {
	ready := core.NewSignal(cx, (*app)(nil))
	stage := core.NewSignal(cx, "正在读取…")
	failure := core.NewSignal(cx, (*appStoreResult)(nil))
	started := cx.Now()
	attempt := 0
	load := func() {
		attempt++
		mine := attempt
		loadAppStoreWithProgress(cx, appDataDir(cx), stage.Set, func(result *appStoreResult) {
			if mine != attempt {
				// A retry replaced this attempt while it was loading.
				return
			}
			if result.err != nil {
				// No window can be built from a store that did not open: the
				// screens below read state only the store prepares. Say why
				// instead of publishing a half-built app.
				failure.Set(result)
				return
			}
			opening := cx.Now()
			a := newAppWithStore(cx, result)
			if a.st != nil {
				t := result.timings
				a.logEvent("info", "startup", "", "启动耗时：旧版数据 %s · 配置 %s · 本地资源 %s · 本地记录 %s · 界面初始化 %s · 总计 %s（资源与记录并行）",
					t.migration, t.store, t.resources, t.records, cx.Now().Sub(opening), cx.Now().Sub(started))
			}
			ready.Set(a)
		})
	}
	load()
	restart := func() {
		failure.Set(nil)
		ready.Set(nil)
		stage.Set("正在读取…")
		load()
	}
	return core.Dynamic(func(cx *core.Scope) core.Node {
		if f := failure.Get(); f != nil {
			return startupFailureScreen(cx, f, restart, func() {
				if err := discardInterruptedProfile(f.dir); err != nil {
					failure.Set(&appStoreResult{dir: f.dir, migration: f.migration, err: errors.Join(f.err, err)})
					return
				}
				restart()
			})
		}
		a := ready.Get()
		if a == nil {
			style := ui.FillRest
			style.AlignItems, style.JustifyContent = core.AlignCenter, core.JustifyCenter
			style.Direction, style.Gap = core.Column, 12
			label := func() string { return apptext.T(stage.Get()) }
			return core.View{TestID: "app-startup-loading", Style: style,
				Children: []core.Node{ui.Spinner{LabelFunc: label}, core.Text{TestID: "app-startup-stage", ContentFunc: label}}}
		}
		return a.rootView()
	})
}

func (a *app) rootView() core.Node {
	return core.Catch{
		Try: func(*core.Scope) core.Node {
			return core.Dynamic(func(cx *core.Scope) core.Node {
				// Rebuild dialogs as well as the shell when the language changes.
				a.langRev.Get()
				font := a.uiFont.Get()
				// The reading sizes are built into the views below, so a
				// changed size rebuilds the window.
				a.chatFont.Get()
				a.chatLine.Get()
				a.inputFont.Get()
				img := a.bgImage.Get()
				if img == "" {
					return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), FontFamily: font},
						Children: []core.Node{a.view()}}
				}
				fill := core.Style{Position: core.Absolute, Top: core.Pt(0), Left: core.Pt(0), Right: core.Pt(0), Bottom: core.Pt(0)}
				mask := core.Dynamic(func(cx *core.Scope) core.Node {
					// The veil keeps the picture quiet enough for the panels to
					// read over it. A dark room needs more of it: a light picture
					// under translucent dark panels would come out grey.
					return core.View{Style: fill.Merge(core.Style{Background: wallpaperVeil(cx.Env().Dark(), a.bgOpacity.Get()),
						PointerEvents: core.PointerEventsNone})}
				})
				wallpaperStyle := fill.Merge(core.Style{PointerEvents: core.PointerEventsNone})
				var wallpaper core.Node = core.Image{Source: core.ImageSource{URI: img}, ResizeMode: core.Cover, Style: wallpaperStyle}
				if wallpaperVideo(img) {
					wallpaper = core.Video{Source: img, Muted: true, Repeat: true, ResizeMode: core.Cover, Style: wallpaperStyle,
						PausedFunc: func() bool {
							return cx.Env().Minimized() || a.reduceEffects.Get() || cx.Env().ReduceMotion() || a.bgOpacity.Get() == 0
						},
						OnError: func(err error) { a.toast(ui.ToastError, "视频壁纸播放失败", err.Error()) }, TestID: "video-wallpaper"}
				}
				return core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100), FontFamily: font}, Children: []core.Node{
					wallpaper,
					mask,
					core.View{Style: core.Style{Width: core.Pct(100), Height: core.Pct(100)}, Children: []core.Node{a.view()}},
				}}
			})
		},
		Fallback: func(cx *core.Scope, err error, reset func()) core.Node {
			return a.crashScreen(cx, err, reset)
		},
	}
}
