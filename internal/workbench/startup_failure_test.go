//go:build !js && !android && !ios

package workbench

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestStartupStoreFailureShowsScreen: a data directory that does not open
// stops at a screen that says so. The window must not be built from a store
// that is missing — that is what panicked the picker on 2026-12-07.
func TestStartupStoreFailureShowsScreen(t *testing.T) {
	blocked := filepath.Join(t.TempDir(), "profile")
	if err := os.WriteFile(blocked, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PIDECK_V2_HOME", blocked)
	screen := nsgotest.Start(t, Root, nsgotest.Size(1200, 800))
	screen.WaitFor("id:startup-failure", 10*time.Second)
	screen.WaitFor("text:打不开数据目录", 5*time.Second)
	if screen.Exists("id:crash-screen") {
		t.Fatal("a store failure reached the crash screen")
	}
	if screen.Exists("id:startup-discard") {
		t.Fatal("a plain store failure offered to discard a profile migration")
	}
}

func TestDiscardInterruptedProfile(t *testing.T) {
	base := t.TempDir()
	destination := filepath.Join(base, "pinica")
	lock := destination + ".migration-v1.lock"
	if err := os.Mkdir(destination, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{profileMigrationIncomplete, "config.json"} {
		if err := os.WriteFile(filepath.Join(destination, name), []byte("partial"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := discardInterruptedProfile(destination); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(destination); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unfinished copy was kept: %v", err)
	}
	if _, err := os.Stat(lock); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("migration reservation was kept: %v", err)
	}
}

func TestDiscardInterruptedProfileKeepsMigratedProfile(t *testing.T) {
	base := t.TempDir()
	destination := filepath.Join(base, "pinica")
	lock := destination + ".migration-v1.lock"
	if err := os.Mkdir(destination, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destination, "config.json"), []byte("new settings"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := discardInterruptedProfile(destination); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(filepath.Join(destination, "config.json")); err != nil || string(raw) != "new settings" {
		t.Fatalf("migrated profile changed: %q, %v", raw, err)
	}
	if _, err := os.Stat(lock); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale reservation was kept: %v", err)
	}
}
