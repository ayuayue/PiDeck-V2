package main

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/vector"
)

func TestCommittedArtworkMatchesMaster(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join("..", "..", "assets")
	svg, err := os.ReadFile(filepath.Join(source, "pinica.svg"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "pinica.svg"), svg, 0600); err != nil {
		t.Fatal(err)
	}
	if err = generate(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Icon.png", "Icon-windows.png", "logo.png", "tray.png", "tray-logo.png", "Icon.ico"} {
		want, err := os.ReadFile(filepath.Join(source, name))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s is stale; run go run ./scripts/iconassets", name)
		}
	}
	ico, err := os.ReadFile(filepath.Join(dir, "Icon.ico"))
	if err != nil {
		t.Fatal(err)
	}
	if binary.LittleEndian.Uint16(ico[2:4]) != 1 || binary.LittleEndian.Uint16(ico[4:6]) != 7 {
		t.Fatal("invalid ICO header")
	}
	for i, side := range []int{16, 24, 32, 48, 64, 128, 256} {
		e := ico[6+i*16 : 6+(i+1)*16]
		size, offset := binary.LittleEndian.Uint32(e[8:12]), binary.LittleEndian.Uint32(e[12:16])
		if uint64(offset)+uint64(size) > uint64(len(ico)) {
			t.Fatal("ICO entry outside file")
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(ico[offset : offset+size]))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Width != side || cfg.Height != side {
			t.Errorf("ICO entry %d = %dx%d", side, cfg.Width, cfg.Height)
		}
	}
}

func TestRejectUnsupportedMasterPath(t *testing.T) {
	for _, path := range []string{"m 0 0", "M 1", "M no 0", "Q 0 0 1 1"} {
		if err := drawPath(vector.NewRasterizer(16, 16), path, 1, 0); err == nil {
			t.Errorf("accepted %q", path)
		}
	}
}
