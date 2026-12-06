//go:build !js && !android && !ios

package workbench

import (
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"example.com/pideck/internal/apptext"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/updater"
)

func TestUpdateBadgesAndBrandDetails(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless updater snapshot coverage")
	}
	t.Setenv("PIDECK_V2_HOME", t.TempDir())
	previous := apptext.CurrentLanguage()
	apptext.SetLanguage(apptext.LangZhCN)
	t.Cleanup(func() { apptext.SetLanguage(previous) })
	var built *app
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		built = newApp(cx)
		return built.view()
	}, nsgotest.Size(1100, 640), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}),
		nsgotest.UpdaterState(core.UpdaterState{Managed: core.UpdaterSelf, NativePreferences: true, Available: "9.9.0", Notes: "修复连接历史，改进更新提醒。"}))
	t.Cleanup(built.closeDiag)
	if got := screen.Find("id:settings-update-count").Text; got != "1" {
		t.Fatalf("app-only update badge = %q, want 1", got)
	}
	title := apptext.T("发现 Pinica 新版本 %s", "9.9.0")
	if got := len(screen.Query("text:" + title)); got != 1 {
		t.Fatalf("app update toasts = %d, want 1", got)
	}
	// A native preference report also repeats the available version. It must
	// not announce the same release again after the first toast expires.
	screen.Advance(7 * time.Second)
	screen.Post(func() { core.SetUpdaterAutomaticChecks(built.cx, false) })
	screen.Settle()
	if got := len(screen.Query("text:" + title)); got != 0 {
		t.Fatalf("repeated updater snapshot produced %d duplicate toasts", got)
	}
	screen.Post(func() {
		info := built.env.GetUntracked()
		info.PiPath, info.PiVersion, info.Probing, info.PiError = "pi", "1.6.1", false, ""
		built.env.Set(info)
		built.piUpdate.Set(piUpdateState{Path: "pi", Installed: "1.6.1", Latest: "1.7.0"})
	})
	screen.Settle()
	if got := screen.Find("id:settings-update-count").Text; got != "2" {
		t.Fatalf("combined update badge = %q, want 2", got)
	}
	screen.Press("id:rail-brand")
	for id, want := range map[string]string{"brand-update-app-version": "9.9.0", "brand-update-pi-version": "1.6.1", "brand-update-app-notes": "修复连接历史"} {
		if got := screen.Find("id:" + id).Text; !strings.Contains(got, want) {
			t.Fatalf("%s = %q, want %q", id, got, want)
		}
	}
	viewport := screen.Find("id:brand-info-scroll").Bounds()
	content := screen.Find("id:brand-info").Bounds()
	if viewport.Size.Height > 520 || content.Size.Height <= viewport.Size.Height {
		t.Fatalf("short-window update popover did not scroll: viewport=%v content=%v", viewport, content)
	}
	screen.Press("id:brand-runtime-toggle")
	screen.Focus("id:brand-runtime-toggle")
	toggleID := screen.Find("id:brand-runtime-toggle").ID
	screen.Post(func() {
		info := built.env.GetUntracked()
		info.PiVersion = "1.7.0"
		built.env.Set(info)
	})
	screen.Settle()
	if len(screen.Query("id:brand-update-pi")) != 0 || screen.Find("id:settings-update-count").Text != "1" {
		t.Fatal("installed pi update remained in the badge or popover")
	}
	if toggle := screen.Find("id:brand-runtime-toggle"); toggle.ID != toggleID || !toggle.Focused {
		t.Fatal("update refresh rebuilt or unfocused the runtime disclosure")
	}
	screen.Key("escape")
	screen.Press("id:rail-settings")
	screen.WaitFor("id:about-update-app-notes", time.Second)
	if built.settingsTab.GetUntracked() != "about" {
		t.Fatal("settings update badge did not lead to update details")
	}
	// A newer report changes the badge and announces the newly discovered release.
	screen.Update = func(bool) core.UpdateCheck {
		return core.UpdateCheck{Managed: core.UpdaterSelf, Version: "9.9.1", Notes: "改善更新体验。"}
	}
	screen.Post(func() { updater.CheckInBackground(built.cx) })
	screen.WaitFor("text:"+apptext.T("发现 Pinica 新版本 %s", "9.9.1"), time.Second)
	screen.Answer(1)
	screen.Press("text:" + apptext.T("查看更新"))
	if built.settingsTab.GetUntracked() != "about" {
		t.Fatal("app update toast did not lead to update details")
	}
	screen.Update = func(bool) core.UpdateCheck { return core.UpdateCheck{Managed: core.UpdaterSelf} }
	screen.Post(func() { updater.CheckInBackground(built.cx) })
	screen.Settle()
	if len(screen.Query("id:settings-update-count")) != 0 || len(screen.Query("id:about-update-app")) != 0 {
		t.Fatal("up-to-date report retained an update badge or version details")
	}
}

func TestSettingsUpdateGuidance(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless updater snapshot coverage")
	}
	t.Setenv("PIDECK_V2_HOME", t.TempDir())
	previous := apptext.CurrentLanguage()
	apptext.SetLanguage(apptext.LangZhCN)
	t.Cleanup(func() { apptext.SetLanguage(previous) })
	var built *app
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		built = newApp(cx)
		return built.view()
	}, nsgotest.Size(1100, 640), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}),
		nsgotest.UpdaterState(core.UpdaterState{Managed: core.UpdaterSelf, Available: "9.9.0"}))
	t.Cleanup(built.closeDiag)
	screen.Post(func() {
		info := built.env.GetUntracked()
		info.PiPath, info.PiVersion, info.Probing, info.PiError = "pi", "1.6.1", false, ""
		built.env.Set(info)
		built.piUpdate.Set(piUpdateState{Path: "pi", Installed: "1.6.1", Latest: "1.7.0"})
		// Keyboard/menu entry keeps the last section, unlike the badged rail button.
		built.openSettingsSection("general")
		built.openSettingsPane()
	})
	screen.Settle()
	for id, want := range map[string]string{
		"settings-update-app-version": "9.9.0", "settings-update-pi-version": "1.6.1",
		"settings-update-app-source": "GitHub Releases", "settings-update-pi-source": "npm",
	} {
		if got := screen.Find("id:" + id).Text; !strings.Contains(got, want) {
			t.Fatalf("%s = %q, want %q", id, got, want)
		}
	}
	screen.Press("id:settings-update-pi-open")
	if built.settingsTab.GetUntracked() != "env" {
		t.Fatal("pi guidance did not open runtime settings")
	}
	screen.WaitFor("id:pi-version-update", time.Second)
	if len(screen.Query("id:settings-update-pi-open")) != 0 {
		t.Fatal("runtime settings kept the pi navigation card above its update action")
	}
	settingsShellLabelFits(t, screen.Find("id:pi-version-update"), screen.Find("id:settings-page").Bounds())
	screen.Press("id:settings-update-app-open")
	if built.settingsTab.GetUntracked() != "about" {
		t.Fatal("PiDeck guidance did not open app update settings")
	}
	screen.WaitFor("id:about-update-app-open", time.Second)
	if len(screen.Query("id:settings-update-app-open")) != 0 || len(screen.Query("id:settings-update-pi-open")) != 1 {
		t.Fatal("about settings did not replace its app guidance while keeping the pi shortcut")
	}
	settingsShellLabelFits(t, screen.Find("id:about-update-app-open"), screen.Find("id:settings-page").Bounds())
	if got := screen.Find("id:settings-update-count").Text; got != "2" {
		t.Fatalf("opening update sections changed the badge to %q, want 2", got)
	}
	// When the app is the only remaining update, About needs no banner.
	screen.Post(func() {
		info := built.env.GetUntracked()
		info.PiVersion = "1.7.0"
		built.env.Set(info)
	})
	screen.Settle()
	if len(screen.Query("id:settings-update-guidance")) != 0 {
		t.Fatal("the only remaining update is already shown in About")
	}
	screen.Press("id:settings-tab-general")
	screen.WaitFor("id:settings-update-app-open", time.Second)
	screen.Update = func(bool) core.UpdateCheck { return core.UpdateCheck{Managed: core.UpdaterSelf} }
	screen.Post(func() { updater.CheckInBackground(built.cx) })
	screen.Settle()
	if len(screen.Query("id:settings-update-guidance")) != 0 {
		t.Fatal("completed updates left settings guidance behind")
	}

	// A pi-only update should remove the entire banner after navigation.
	screen.Post(func() {
		built.piUpdate.Set(piUpdateState{Path: "pi", Installed: "1.7.0", Latest: "1.8.0"})
	})
	screen.WaitFor("id:settings-update-pi-open", time.Second)
	screen.Press("id:settings-update-pi-open")
	screen.WaitFor("id:pi-version-update", time.Second)
	if len(screen.Query("id:settings-update-guidance")) != 0 {
		t.Fatal("single pi update left a redundant banner in runtime settings")
	}
}

func TestSettingsUpdateGuidanceLayout(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless updater snapshot coverage")
	}
	previous := apptext.CurrentLanguage()
	t.Cleanup(func() { apptext.SetLanguage(previous) })
	for _, width := range []float32{700, 1100} {
		for _, scale := range []float32{1, 2} {
			t.Run(fmt.Sprintf("width%g/font%g", width, scale), func(t *testing.T) {
				t.Setenv("PIDECK_V2_HOME", t.TempDir())
				t.Setenv("PIDECK_V2_LANG", "fr-FR")
				var built *app
				screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
					built = newApp(cx)
					built.settingsTab.Set("general")
					info := built.env.GetUntracked()
					info.PiPath, info.PiVersion, info.Probing, info.PiError = "pi", "1.6.1", false, ""
					built.env.Set(info)
					built.piUpdate.Set(piUpdateState{Path: "pi", Installed: "1.6.1", Latest: "1.7.0"})
					return built.settingsPane()
				}, nsgotest.Size(core.Points(width), 640), nsgotest.Environment(core.Environment{
					OS: core.OSWindows, Idiom: core.IdiomDesktop, FontScale: scale, Locale: "fr-FR",
				}), nsgotest.UpdaterState(core.UpdaterState{Managed: core.UpdaterSelf, Available: "9.9.0"}))
				t.Cleanup(built.closeDiag)
				window := screen.Find("id:settings").Bounds()
				if scale == 1 {
					banner := screen.Find("id:settings-update-guidance").Bounds()
					for _, id := range []string{"settings-update-app-source", "settings-update-pi-source"} {
						settingsShellLabelFits(t, screen.Find("id:"+id), banner)
					}
				}
				for _, id := range []string{"settings-update-app-open", "settings-update-pi-open"} {
					screen.ScrollIntoView("id:" + id)
					settingsShellLabelFits(t, screen.Find("id:"+id), screen.Find("id:settings-update-guidance").Bounds())
				}
				settingsShellLabelFits(t, screen.Find("id:settings-save-hint"), window)
				body, footer := screen.Find("id:settings-page").Bounds(), screen.Find("id:settings-save-hint").Bounds()
				if body.Size.Height < 20*core.Points(scale) || body.Origin.Y+body.Size.Height > footer.Origin.Y+1 {
					t.Fatalf("guidance left no usable settings body: body=%v footer=%v", body, footer)
				}
			})
		}
	}
}

func TestPiUpdateNoticeSurvivesDeniedSystemNotification(t *testing.T) {
	var unavailable atomic.Bool
	var requests atomic.Int32
	previous := appHTTPClient
	appHTTPClient = &http.Client{Transport: piUpdateTestTransport{unavailable: &unavailable, requests: &requests}}
	t.Cleanup(func() { appHTTPClient = previous })
	t.Setenv("PIDECK_V2_HOME", t.TempDir())
	previousLanguage := apptext.CurrentLanguage()
	apptext.SetLanguage(apptext.LangZhCN)
	t.Cleanup(func() { apptext.SetLanguage(previousLanguage) })
	var built *app
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		built = newApp(cx)
		return built.view()
	}, nsgotest.Size(1100, 800), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}))
	t.Cleanup(built.closeDiag)
	screen.NotificationPermission = core.NotificationsDenied
	screen.Post(func() {
		info := built.env.GetUntracked()
		info.PiPath, info.PiVersion, info.Probing, info.PiError = "pi", "1.6.1", false, ""
		built.env.Set(info)
		if !built.checkPiVersion(true) {
			t.Fatal("background version check did not start")
		}
	})
	title := apptext.T("发现 pi 新版本 %s", "1.7.0")
	screen.WaitFor("text:"+title, 5*time.Second)
	if len(screen.Notifications) != 0 || len(screen.Query("text:"+title)) != 1 {
		t.Fatal("denied system notification lost or duplicated the in-app notice")
	}
	screen.Post(func() { built.checkPiVersion(true) })
	screen.WaitUntil(5*time.Second, func() bool { return requests.Load() == 2 && !built.piUpdate.GetUntracked().Checking })
	if got := len(screen.Query("text:" + title)); got != 1 {
		t.Fatalf("repeated pi check produced %d update toasts, want 1", got)
	}
	screen.Press("text:" + apptext.T("查看更新"))
	if built.settingsTab.GetUntracked() != "env" || !built.paneVisible() {
		t.Fatal("pi update toast did not lead to runtime settings")
	}
}
