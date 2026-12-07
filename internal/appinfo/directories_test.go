package appinfo

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestProfileDir(t *testing.T) {
	base := t.TempDir()
	for _, tc := range []struct{ old, want string }{
		{"app.pinica", "pinica"},
		{"app.pinica.dev", "pinica-dev"},
		{"dev.nsgo.pideckv2", "pinica"},
		{"dev.nsgo.pideckv2.dev", "pinica-dev"},
		{"explicit-profile", "explicit-profile"},
		{"pinica", "pinica"},
	} {
		if got := ProfileDir(filepath.Join(base, tc.old)); got != filepath.Join(base, tc.want) {
			t.Errorf("ProfileDir(%q) = %q, want %q", tc.old, got, tc.want)
		}
	}
}

func TestLegacyProfileDir(t *testing.T) {
	base := t.TempDir()
	for _, tc := range []struct{ id, legacy string }{
		{"app.pinica", "dev.nsgo.pideckv2"},
		{"app.pinica.dev", "dev.nsgo.pideckv2.dev"},
		{"dev.nsgo.pideckv2", "dev.nsgo.pideckv2"},
		{"dev.nsgo.pideckv2.dev", "dev.nsgo.pideckv2.dev"},
		{"explicit-profile", "explicit-profile"},
	} {
		if got := LegacyProfileDir(filepath.Join(base, tc.id)); got != filepath.Join(base, tc.legacy) {
			t.Errorf("LegacyProfileDir(%q) = %q, want %q", tc.id, got, tc.legacy)
		}
	}
}

func TestDefaultProfileDir(t *testing.T) {
	base := t.TempDir()
	switch runtime.GOOS {
	case "windows":
		t.Setenv("APPDATA", base)
	case "darwin":
		t.Setenv("HOME", base)
		base = filepath.Join(base, "Library", "Application Support")
	case "linux":
		t.Setenv("XDG_DATA_HOME", base)
	default:
		t.Skip("desktop profile platform only")
	}
	for _, tc := range []struct{ id, name string }{
		{"", "pinica"},
		{"app.pinica", "pinica"},
		{"app.pinica.dev", "pinica-dev"},
		{"dev.nsgo.pideckv2", "pinica"},
		{"dev.nsgo.pideckv2.dev", "pinica-dev"},
	} {
		if got := DefaultProfileDir(tc.id); got != filepath.Join(base, tc.name) {
			t.Errorf("DefaultProfileDir(%q) = %q", tc.id, got)
		}
	}
	if runtime.GOOS == "linux" {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("XDG_DATA_HOME", "")
		if got := DefaultProfileDir(""); got != filepath.Join(home, ".local", "share", "pinica") {
			t.Errorf("default XDG profile = %q", got)
		}
	}
}
