//go:build !js && !android && !ios

package workbench

// Built-in presets must keep distinct artwork, and missing custom images
// must use the current default rather than one of the legacy pi presets.

import (
	"encoding/xml"
	"math"
	"reflect"
	"testing"

	"example.com/pideck/assets"
	"github.com/nsgo-dev/nsgo/core"
)

// TestLogoStylesAreDistinct checks each built-in preset draws its own
// mark, so the settings offer a real choice.
func TestLogoStylesAreDistinct(t *testing.T) {
	pinica := svgOf(t, logoMark(logoStylePinica, brandImage{}, 30, ""))
	tui := svgOf(t, logoMark(logoStyleTUI, brandImage{}, 30, ""))
	classic := svgOf(t, logoMark(logoStyleClassic, brandImage{}, 30, ""))
	if pinica == nil || tui == nil || classic == nil {
		t.Fatal("a preset draws no vector mark")
	}
	if pinica != pinicaLogo || tui != piTUILogo || classic != piClassicLogo {
		t.Fatal("a preset does not draw its own artwork")
	}
	if pinica == tui || pinica == classic || tui == classic {
		t.Fatal("built-in presets share one mark")
	}
}

func TestLogoDefaultsAndCustomFallback(t *testing.T) {
	for _, style := range []string{"", "unknown", logoStylePinica, logoStyleCustom} {
		if got := svgOf(t, logoMark(style, brandImage{}, 30, "")); got != pinicaLogo {
			t.Errorf("style %q draws %p, want Pinica %p", style, got, pinicaLogo)
		}
	}
}

func TestLogoCustomImagesKeepArtwork(t *testing.T) {
	vector := brandImage{svg: piClassicLogo}
	if mark, ok := logoMark(logoStyleCustom, vector, 30, "custom").(core.SVGView); !ok || mark.SVG != vector.svg {
		t.Fatal("custom vector was replaced by a built-in tile")
	}
	raster := brandImage{data: assets.LogoPNG}
	if mark, ok := logoMark(logoStyleCustom, raster, 30, "custom").(core.Image); !ok || !reflect.DeepEqual(mark.Source.Data, raster.data) {
		t.Fatal("custom raster was replaced by a built-in tile")
	}
}

func TestLogoPinicaUsesEmbeddedVector(t *testing.T) {
	var source struct {
		XMLName xml.Name `xml:"svg"`
		ViewBox string   `xml:"viewBox,attr"`
		Paths   []struct {
			Fill string `xml:"fill,attr"`
			Data string `xml:"d,attr"`
		} `xml:"path"`
		Images []struct{} `xml:"image"`
	}
	if err := xml.Unmarshal(assets.PinicaSVG, &source); err != nil {
		t.Fatal(err)
	}
	if source.ViewBox != "0 0 256 256" || len(source.Paths) != 1 || len(source.Images) != 0 {
		t.Fatalf("Pinica SVG must be a square vector silhouette: %+v", source)
	}
	if path := source.Paths[0]; path.Fill != "currentColor" || path.Data == "" {
		t.Fatalf("Pinica silhouette must have a currentColor path: %+v", path)
	}
	want, err := core.ParseSVG(assets.PinicaSVG)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(pinicaLogo, want) {
		t.Fatal("Pinica does not use the embedded vector master")
	}
}

func TestLogoPinicaUsesDarkInkOnWhiteTile(t *testing.T) {
	view := logoMark(logoStylePinica, brandImage{}, 40, "").(core.View)
	mark := view.Children[0].(core.SVGView)
	if view.Style.Background != core.RGB(0xffffff) || mark.Style.Color != core.RGB(0x18181b) {
		t.Fatalf("Pinica must set dark currentColor ink on white: ink %v, tile %v", mark.Style.Color, view.Style.Background)
	}
	linear := func(v float64) float64 {
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	r, g, b, alpha := mark.Style.Color.Components()
	contrast := 1.05 / (0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b) + 0.05)
	if alpha != 1 || contrast < 7 {
		t.Errorf("Pinica ink alpha = %v, contrast on white = %.2f:1, want opaque and at least 7:1", alpha, contrast)
	}
}

// TestLogoClassicIsDark checks the classic preset uses the dark mark required
// for contrast on the shared white tile.
func TestLogoClassicIsDark(t *testing.T) {
	classic := svgOf(t, logoMark(logoStyleClassic, brandImage{}, 30, ""))
	if classic == nil {
		t.Fatal("the classic preset draws no vector mark")
	}
	if classic == piTUILogo {
		t.Fatal("the classic preset is the TUI colors")
	}
	if classic != piClassicLogo {
		t.Fatal("the classic preset is not the dark mark")
	}
}

func TestLogoMarksUseWhiteTileAnd65PercentGlyph(t *testing.T) {
	const size core.Points = 40
	for _, style := range []string{logoStylePinica, logoStyleTUI, logoStyleClassic, logoStyleCustom} {
		view, ok := logoMark(style, brandImage{}, size, "").(core.View)
		if !ok {
			t.Fatalf("style %q did not render a tile", style)
		}
		if view.Style.Background != core.RGB(0xffffff) {
			t.Errorf("style %q background = %v, want white", style, view.Style.Background)
		}
		if view.Style.CornerRadius != size*228/1024 {
			t.Errorf("style %q corner radius = %v, want %v", style, view.Style.CornerRadius, size*228/1024)
		}
		if len(view.Children) != 1 {
			t.Fatalf("style %q has %d children, want one mark", style, len(view.Children))
		}
		mark, ok := view.Children[0].(core.SVGView)
		if !ok {
			t.Fatalf("style %q child = %T, want SVGView", style, view.Children[0])
		}
		wantGlyph := core.Pt(size * 0.65)
		if mark.Style.Width != wantGlyph || mark.Style.Height != wantGlyph {
			t.Errorf("style %q glyph = %v x %v, want %v square", style, mark.Style.Width, mark.Style.Height, wantGlyph)
		}
	}
}

// svgOf is the SVG a logo mark draws, or nil when it draws none.
func svgOf(t *testing.T, node core.Node) *core.SVG {
	t.Helper()
	var find func(core.Node, int) *core.SVG
	find = func(n core.Node, depth int) *core.SVG {
		if depth > 3 {
			return nil
		}
		switch v := n.(type) {
		case core.SVGView:
			return v.SVG
		case core.View:
			for _, child := range v.Children {
				if svg := find(child, depth+1); svg != nil {
					return svg
				}
			}
		}
		return nil
	}
	return find(node, 0)
}
