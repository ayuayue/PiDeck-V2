// Command iconassets regenerates Pinica's artwork from assets/pinica.svg.
// Run from the repository root: go run ./scripts/iconassets
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/image/vector"
)

var ink = color.NRGBA{R: 32, G: 35, B: 38, A: 255}
var copper = color.NRGBA{R: 181, G: 107, B: 70, A: 255}

func main() {
	if err := generate("assets"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func generate(dir string) error {
	raw, err := os.ReadFile(filepath.Join(dir, "pinica.svg"))
	if err != nil {
		return err
	}
	var svg struct {
		ViewBox string `xml:"viewBox,attr"`
		Paths   []struct {
			D string `xml:"d,attr"`
		} `xml:"path"`
	}
	if err = xml.Unmarshal(raw, &svg); err != nil {
		return err
	}
	if svg.ViewBox != "0 0 256 256" || len(svg.Paths) != 1 {
		return fmt.Errorf("pinica.svg must have viewBox 0 0 256 256 and one path")
	}
	path := svg.Paths[0].D
	for _, spec := range []struct {
		name          string
		side          int
		tile, windows bool
		fill          color.NRGBA
	}{
		{"Icon.png", 1024, true, false, ink},
		{"Icon-windows.png", 1024, true, true, ink},
		{"logo.png", 512, true, false, ink},
		{"tray.png", 44, false, false, color.NRGBA{A: 255}},
		{"tray-logo.png", 128, false, false, copper},
	} {
		img, err := artwork(path, spec.side, spec.tile, spec.windows, spec.fill)
		if err != nil {
			return err
		}
		var data bytes.Buffer
		if err = png.Encode(&data, img); err != nil {
			return err
		}
		if err = os.WriteFile(filepath.Join(dir, spec.name), data.Bytes(), 0644); err != nil {
			return err
		}
		fmt.Println(filepath.Join(dir, spec.name))
	}
	return writeICO(filepath.Join(dir, "Icon.ico"), path)
}

func artwork(path string, side int, tile, windows bool, fill color.NRGBA) (*image.RGBA, error) {
	dst := image.NewRGBA(image.Rect(0, 0, side, side))
	if tile {
		// Dock-style padding on shared artwork; Windows fills the canvas.
		inset := float32(side) / 16
		if windows {
			inset = 0
		}
		roundedTile(dst, inset, float32(side)-inset, float32(side)*0.20)
	}
	// The silhouette's source bounds are approximately 16..240. A bare
	// tray mark fills its canvas, while a tile leaves breathing room.
	scale, offset := float32(side)/256, float32(0)
	if tile {
		scale, offset = float32(side)*0.71/256, float32(side)*0.145
	}
	r := vector.NewRasterizer(side, side)
	if err := drawPath(r, path, scale, offset); err != nil {
		return nil, err
	}
	r.Draw(dst, dst.Bounds(), image.NewUniform(fill), image.Point{})
	return dst, nil
}

// The master deliberately uses only absolute M/L/C/Z commands. Fail on any
// other syntax rather than silently exporting a different silhouette.
func drawPath(r *vector.Rasterizer, path string, scale, offset float32) error {
	fields := strings.Fields(path)
	for i := 0; i < len(fields); {
		cmd := fields[i]
		i++
		n := 0
		switch cmd {
		case "M", "L":
			n = 2
		case "C":
			n = 6
		case "Z":
			r.ClosePath()
			continue
		default:
			return fmt.Errorf("unsupported SVG command %q", cmd)
		}
		if len(fields)-i < n {
			return fmt.Errorf("incomplete SVG command %s", cmd)
		}
		var p [6]float32
		for j := 0; j < n; j++ {
			v, err := strconv.ParseFloat(fields[i+j], 32)
			if err != nil {
				return err
			}
			p[j] = float32(v)*scale + offset
		}
		i += n
		switch cmd {
		case "M":
			r.MoveTo(p[0], p[1])
		case "L":
			r.LineTo(p[0], p[1])
		case "C":
			r.CubeTo(p[0], p[1], p[2], p[3], p[4], p[5])
		}
	}
	return nil
}

func roundedTile(dst *image.RGBA, lo, hi, radius float32) {
	r := vector.NewRasterizer(dst.Bounds().Dx(), dst.Bounds().Dy())
	k := radius * 0.55228475
	r.MoveTo(lo+radius, lo)
	r.LineTo(hi-radius, lo)
	r.CubeTo(hi-radius+k, lo, hi, lo+radius-k, hi, lo+radius)
	r.LineTo(hi, hi-radius)
	r.CubeTo(hi, hi-radius+k, hi-radius+k, hi, hi-radius, hi)
	r.LineTo(lo+radius, hi)
	r.CubeTo(lo+radius-k, hi, lo, hi-radius+k, lo, hi-radius)
	r.LineTo(lo, lo+radius)
	r.CubeTo(lo, lo+radius-k, lo+radius-k, lo, lo+radius, lo)
	r.ClosePath()
	r.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{})
}

func writeICO(name, path string) error {
	sizes := []int{16, 24, 32, 48, 64, 128, 256}
	payloads := make([][]byte, len(sizes))
	for i, side := range sizes {
		img, err := artwork(path, side, true, true, ink)
		if err != nil {
			return err
		}
		var b bytes.Buffer
		if err = png.Encode(&b, img); err != nil {
			return err
		}
		payloads[i] = b.Bytes()
	}
	var out bytes.Buffer
	for _, v := range []uint16{0, 1, uint16(len(sizes))} {
		if err := binary.Write(&out, binary.LittleEndian, v); err != nil {
			return err
		}
	}
	offset := uint32(6 + 16*len(sizes))
	for i, side := range sizes {
		out.Write([]byte{byte(side % 256), byte(side % 256), 0, 0})
		for _, v := range []uint16{1, 32} {
			_ = binary.Write(&out, binary.LittleEndian, v)
		}
		_ = binary.Write(&out, binary.LittleEndian, uint32(len(payloads[i])))
		_ = binary.Write(&out, binary.LittleEndian, offset)
		offset += uint32(len(payloads[i]))
	}
	for _, p := range payloads {
		out.Write(p)
	}
	if err := os.WriteFile(name, out.Bytes(), 0644); err != nil {
		return err
	}
	fmt.Println(name)
	return nil
}
