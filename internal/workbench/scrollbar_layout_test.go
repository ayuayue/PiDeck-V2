//go:build !js && !android && !ios

package workbench

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui/chat"
)

func TestSettingsControlsLeaveScrollbarGutter(t *testing.T) {
	built, screen, _ := newAskApp(t)
	onNativeUI(t, screen, built, func() {
		built.openSettingsPane()
		built.settingsTab.Set("general")
	})
	screen.WaitFor("id:language-select", 5*time.Second)
	page := screen.Find("id:settings-page").Bounds()
	for _, selector := range []string{"id:language-select", "id:close-to-tray"} {
		control := screen.Find(selector).Bounds()
		gap := page.Origin.X + page.Size.Width - control.Origin.X - control.Size.Width
		if gap < 14 {
			t.Errorf("%s leaves only %.1fpt at the scrollbar edge, want at least 14pt", selector, gap)
		}
	}
	shot(screen, "73-settings-scrollbar-gutter")
}

func TestRemoteSettingsLeaveScrollbarGutter(t *testing.T) {
	built, screen := startNativeSettingsApp(t)
	screen.Resize(960, 600)
	onNativeUI(t, screen, built, func() {
		built.openSettingsPane()
		built.settingsTab.Set("remote")
	})
	const page = "id:settings-page"
	screen.WaitFor("id:remote-enabled", 5*time.Second)
	screen.Scroll(page, 240)
	if screen.Find(page).Offset.Y <= 0 {
		t.Fatal("fixture must overflow the remote settings viewport")
	}
	for _, selector := range []string{"id:remote-enabled", "id:remote-public-apply", "id:remote-relay"} {
		screen.ScrollIntoView(selector)
		settingsScrollbarGutter(t, screen.Find(page).Bounds(), screen.Find(selector))
	}
}

func TestSettingsUpdateCardLeavesScrollbarGutter(t *testing.T) {
	if nsgotest.Target() != "" {
		t.Skip("headless updater snapshot coverage")
	}
	t.Setenv("PATH", t.TempDir())
	t.Setenv("PIDECK_V2_HOME", t.TempDir())
	t.Setenv("PIDECK_V2_PI_CONFIG", t.TempDir())
	var built *app
	screen := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		built = newApp(cx)
		built.settingsTab.Set("general")
		return built.settingsPane()
	}, nsgotest.Size(960, 600), nsgotest.Environment(core.Environment{OS: core.OSWindows, Idiom: core.IdiomDesktop}),
		nsgotest.UpdaterState(core.UpdaterState{Managed: core.UpdaterSelf, Available: "9.9.0"}))
	t.Cleanup(built.closeDiag)
	settingsScrollbarGutter(t, screen.Find("id:settings-update-guidance").Bounds(), screen.Find("id:settings-update-app-open"))
}

func settingsScrollbarGutter(t *testing.T, viewport core.Bounds, control *nsgotest.View) {
	t.Helper()
	bounds := control.Bounds()
	gap := viewport.Origin.X + viewport.Size.Width - bounds.Origin.X - bounds.Size.Width
	if bounds.Size.Width <= 0 || bounds.Origin.X < viewport.Origin.X || gap < scrollbarGutter-1 {
		t.Errorf("control leaves %.1fpt at the scrollbar edge, want at least %dpt: control=%v viewport=%v", gap, scrollbarGutter-1, bounds, viewport)
	}
}

func TestProcessAndToolOutputLeaveScrollbarGutter(t *testing.T) {
	built, screen, s := newAskApp(t)
	const line = "工具输出的这一行需要一直保留到滚动条左侧。"
	onNativeUI(t, screen, built, func() {
		s.loaded.Set(true)
		s.readySig.Set(true)
		s.turns.Set([]turn{{ID: "gutter", Prompt: "检查滚动区域", Status: chat.Running, Start: built.cx.Now(), Tools: 1,
			Steps: []turnStep{{ID: "gutter-step", Tools: []toolRun{{CallID: "gutter-tool", Name: "read", Action: "读取",
				Detail: "scrollbar-demo.txt", Output: strings.Repeat(line+"\n", 40), Status: chat.Running, Start: built.cx.Now()}}}}}})
		s.runningSig.Set(true)
	})
	screen.WaitFor("id:tool-output", 5*time.Second)
	group := screen.Find("id:process-body").Bounds()
	row := screen.Find("label:读取 scrollbar-demo.txt").Bounds()
	if gap := group.Origin.X + group.Size.Width - row.Origin.X - row.Size.Width; gap < 14 {
		t.Errorf("tool row leaves %.1fpt at the group scrollbar, want at least 14pt", gap)
	}
	output := screen.Find("id:tool-output").Bounds()
	text := screen.Find("text:" + line).Bounds()
	if gap := output.Origin.X + output.Size.Width - text.Origin.X - text.Size.Width; gap < 14 {
		t.Errorf("output leaves %.1fpt at its scrollbar, want at least 14pt", gap)
	}
	shot(screen, "74-process-scrollbar-gutters")
}

func TestImageControlsLeaveScrollbarGutter(t *testing.T) {
	built, screen, _ := newAskApp(t)
	onNativeUI(t, screen, built, func() {
		built.imageBusy.Set(true)
		built.imageOpen.Set(true)
	})
	screen.WaitFor("id:image-prompt", 5*time.Second)
	body := screen.Find("id:image-scroll").Bounds()
	for _, selector := range []string{"id:image-prompt", "id:image-model", "id:image-ref-pick"} {
		control := screen.Find(selector).Bounds()
		if gap := body.Origin.X + body.Size.Width - control.Origin.X - control.Size.Width; gap < 14 {
			t.Errorf("%s leaves %.1fpt at the image scrollbar, want at least 14pt", selector, gap)
		}
	}
	shot(screen, "75-image-scrollbar-gutter")
}
