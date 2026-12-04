//go:build !js && !android && !ios

package workbench

import (
	"fmt"
	"math"
	"testing"
	"time"

	"example.com/pideck/internal/viewkit"
	"github.com/nsgo-dev/nsgo/core"
)

func TestProviderListSearchAndSelectionMode(t *testing.T) {
	a, screen := startNativeSettingsApp(t)
	onNativeUI(t, screen, a, func() { a.openSettingsPane(); a.openSettingsSection("models") })
	screen.WaitFor("id:provider-open-fixture", 5*time.Second)
	if len(screen.QueryMounted("id:provider-select-fixture")) != 0 {
		t.Fatal("a provider checkbox was shown outside selection mode")
	}
	screen.Type("id:provider-filter", "Fixture Chat")
	screen.Find("id:provider-open-fixture")
	screen.Type("id:provider-filter", " no match")
	screen.WaitFor("id:provider-empty", 5*time.Second)
	screen.Clear("id:provider-filter")
	screen.Press("id:provider-select-mode")
	screen.Press("id:provider-open-fixture")
	onNativeUI(t, screen, a, func() {
		if !a.providerManager.selectedProviders.GetUntracked()["fixture"] || a.providerOpen.GetUntracked() {
			t.Error("activating the row in selection mode must select it without opening an editor")
		}
	})
	screen.Press("id:provider-select-mode")
	screen.WaitForGone("id:provider-select-fixture", 5*time.Second)
	onNativeUI(t, screen, a, func() {
		if len(a.providerManager.selectedProviders.GetUntracked()) != 0 {
			t.Error("leaving selection mode retained selected providers")
		}
	})
	row := screen.Find("id:provider-open-fixture").Bounds()
	screen.PressAt("id:provider-open-fixture", core.Point{X: row.Size.Width - 4, Y: row.Size.Height / 2})
	screen.WaitFor("id:provider-base", 5*time.Second)
}

func TestProviderListActionsFitAndRemainReachable(t *testing.T) {
	a, screen := startNativeSettingsApp(t)
	onNativeUI(t, screen, a, func() { a.openSettingsPane(); a.openSettingsSection("models") })
	screen.WaitFor("id:provider-open-fixture", 5*time.Second)
	onNativeUI(t, screen, a, func() {
		providers := append([]providerInfo(nil), a.providers.GetUntracked()...)
		for i := 0; i < 12; i++ {
			providers = append(providers, providerInfo{ID: fmt.Sprintf("long-provider-name-%02d", i), Configured: true})
		}
		a.providers.Set(providers)
	})
	for _, width := range []core.Points{1520, 900} {
		screen.Resize(width, 640)
		viewport := screen.Find("id:settings-content").Bounds()
		row := screen.Find("id:provider-open-fixture").Bounds()
		more := screen.Find("id:provider-expand-fixture").Bounds()
		if more.Origin.Y < row.Origin.Y || more.Origin.Y+more.Size.Height > row.Origin.Y+row.Size.Height || more.Origin.X+more.Size.Width > viewport.Origin.X+viewport.Size.Width-viewkit.PanelInset {
			t.Fatalf("row action wraps or overlaps the scrollbar at width %.0f: row=%v action=%v viewport=%v", width, row, more, viewport)
		}
		screen.Press("id:provider-expand-fixture")
		first := screen.Find("id:provider-order-up-fixture").Bounds()
		for _, id := range []string{"provider-order-down-fixture", "provider-clone-fixture", "provider-delete-fixture"} {
			action := screen.Find("id:" + id).Bounds()
			if math.Abs(float64(action.Origin.Y-first.Origin.Y)) > 1 || action.Origin.X+action.Size.Width > viewport.Origin.X+viewport.Size.Width-viewkit.PanelInset {
				t.Fatalf("provider action wraps or overlaps the scrollbar at width %.0f: %s=%v", width, id, action)
			}
		}
		shot(screen, fmt.Sprintf("providers/list-%.0f", width))
		screen.Press("id:provider-expand-fixture")
		const lastAction = "id:provider-expand-long-provider-name-11"
		screen.ScrollIntoView(lastAction)
		last := screen.Find(lastAction).WindowFrame()
		visible := screen.Find("id:settings-content").WindowFrame()
		if last.Origin.Y < visible.Origin.Y || last.Origin.Y+last.Size.Height > visible.Origin.Y+visible.Size.Height {
			t.Fatalf("last provider's action is unreachable at width %.0f: action=%v viewport=%v", width, last, visible)
		}
		screen.Scroll("id:settings-content", -10000)
	}
}
