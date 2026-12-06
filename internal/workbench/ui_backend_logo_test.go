//go:build !js && !android && !ios

package workbench

import (
	"reflect"
	"testing"
	"time"

	"example.com/pideck/internal/viewkit/brands"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

func TestBackendPickerAgentLogos(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			screen, a, s := acpChoicesUIFixture(t, "backend")
			screen.SetEnvironment(core.Environment{Dark: dark})
			var textColor, mutedColor core.Color
			screen.Post(func() {
				colors := ui.ColorsOf(a.cx)
				textColor, mutedColor = colors.Text(), colors.Muted()
			})
			screen.WaitFor(`id:backend-picker >> text:"Custom one"`, 5*time.Second)
			assertBackendLogo(t, screen.Find("id:backend-picker"), "", lucide.Plug(), mutedColor)
			screen.Press("id:backend-picker")
			screen.WaitFor("role:dialog >> label:Claude Agent", 5*time.Second)
			for _, preset := range acpPresets() {
				screen.ScrollIntoView("role:dialog >> label:" + preset.Name)
				assertBackendLogo(t, screen.Find("role:dialog >> label:"+preset.Name), preset.ID, nil, textColor)
			}
			screen.ScrollIntoView("role:dialog >> label:Custom one")
			assertBackendLogo(t, screen.Find("role:dialog >> label:Custom one"), "", lucide.Plug(), mutedColor)
			screen.Screenshot("backend-picker/" + name + "-menu")
			screen.Key("escape")
			screen.WaitForGone("role:dialog", 5*time.Second)
			presets := append(acpPresets(), nativeCodexPreset())
			for _, preset := range presets {
				screen.Post(func() {
					s.acpPreset = preset.ID
					s.uiSeq.Update(func(v int) int { return v + 1 })
				})
				screen.WaitFor(`id:backend-picker >> text:"`+preset.Name+`"`, 5*time.Second)
				assertBackendLogo(t, screen.Find("id:backend-picker"), preset.ID, nil, textColor)
			}
			screen.Screenshot("backend-picker/" + name + "-selected")
			screen.Post(func() {
				s.backend = "pi"
				s.uiSeq.Update(func(v int) int { return v + 1 })
			})
			screen.WaitFor(`id:backend-picker >> text:"pi"`, 5*time.Second)
			assertBackendLogo(t, screen.Find("id:backend-picker"), "", lucide.Terminal(), mutedColor)
		})
	}
}

// Compare the mounted vector drawing, not just the presence of an icon: a
// generic plug has the same layout but does not identify the selected agent.
func assertBackendLogo(t *testing.T, row *nsgotest.View, preset string, fallback *core.SVG, tint core.Color) {
	t.Helper()
	var firstCanvas func(*nsgotest.View) *nsgotest.View
	firstCanvas = func(view *nsgotest.View) *nsgotest.View {
		if view.Kind == nsgotest.KindCanvas {
			return view
		}
		for _, child := range view.Children {
			if found := firstCanvas(child); found != nil {
				return found
			}
		}
		return nil
	}
	icon := firstCanvas(row)
	if icon == nil || icon.Drawing == nil {
		t.Fatal("backend has no mounted logo drawing")
	}
	svg := fallback
	if preset != "" {
		svg = brands.SVG(preset)
		if mark, ok := brands.Mark(preset, 14, func() core.Color { return tint }).(core.Icon); ok {
			tint = mark.StyleFunc().Color
		}
	}
	if svg == nil {
		t.Fatalf("preset %q has no brand resource", preset)
	}
	drawing := core.NewDrawing(core.ApproxTextEngine{})
	svg.Draw(drawing, icon.Bounds().Size, tint)
	if !reflect.DeepEqual(icon.Drawing.Ops, drawing.Ops) {
		t.Fatalf("backend %q drew a different logo: got %d operations, want %d", preset, len(icon.Drawing.Ops), len(drawing.Ops))
	}
}
