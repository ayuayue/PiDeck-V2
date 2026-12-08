//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func TestProfileMigrationCopiesAndRetainsSource(t *testing.T) {
	base := t.TempDir()
	source, destination := filepath.Join(base, "dev.nsgo.pideckv2"), filepath.Join(base, "pinica")
	if err := os.MkdirAll(filepath.Join(source, "acp"), 0o700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"config.json": `{"theme":"dark"}`, "acp/presets.json": `{"private":"saved"}`}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(source, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrateProfile(t.Context(), source, destination); err != nil {
		t.Fatal(err)
	}
	for name, data := range files {
		for _, dir := range []string{source, destination} {
			if raw, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(raw) != data {
				t.Fatalf("%s: %q, %v", dir, raw, err)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(destination, profileMigrationIncomplete)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("completed migration retained marker: %v", err)
	}
	if err := os.WriteFile(filepath.Join(destination, "config.json"), []byte("new settings"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := migrateProfile(t.Context(), source, destination); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(destination, "config.json")); string(raw) != "new settings" {
		t.Fatal("existing profile was overwritten")
	}
}

func TestProfileMigrationRefusesUnsafeOrInterruptedCopy(t *testing.T) {
	for _, kind := range []string{"existing", "incomplete", "locked", "cancelled", "overlap", "source-link"} {
		t.Run(kind, func(t *testing.T) {
			base := t.TempDir()
			source, destination := filepath.Join(base, "old"), filepath.Join(base, "pinica")
			if err := os.Mkdir(source, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(source, "config.json"), []byte("old settings"), 0o600); err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()
			switch kind {
			case "existing", "incomplete":
				if err := os.Mkdir(destination, 0o700); err != nil {
					t.Fatal(err)
				}
				name := "keep"
				if kind == "incomplete" {
					name = profileMigrationIncomplete
				}
				if err := os.WriteFile(filepath.Join(destination, name), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			case "locked":
				if err := os.Mkdir(destination+".migration-v1.lock", 0o700); err != nil {
					t.Fatal(err)
				}
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "overlap":
				destination = filepath.Join(source, "pinica")
			case "source-link":
				link := filepath.Join(base, "linked")
				if err := os.Symlink(source, link); err != nil {
					t.Skipf("symlink creation unavailable: %v", err)
				}
				source = link
			}
			err := migrateProfile(ctx, source, destination)
			if kind == "existing" {
				if err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Join(destination, "config.json")); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("existing destination was merged")
				}
			} else if err == nil {
				t.Fatal("unsafe migration succeeded")
			}
		})
	}
}

func TestProfileMigrationFailureBlocksRetry(t *testing.T) {
	base := t.TempDir()
	source, destination := filepath.Join(base, "old"), filepath.Join(base, "pinica")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "config.json"), []byte("old settings"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, profileMigrationIncomplete), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := migrateProfile(t.Context(), source, destination); err == nil {
		t.Fatal("copy over the reserved marker unexpectedly succeeded")
	}
	if err := migrateProfile(t.Context(), source, destination); err == nil {
		t.Fatal("interrupted profile was accepted on retry")
	}
	if raw, err := os.ReadFile(filepath.Join(source, "config.json")); err != nil || string(raw) != "old settings" {
		t.Fatalf("failed migration altered the source: %q, %v", raw, err)
	}
}

func TestProfileStoreRejectsInterruptedMigration(t *testing.T) {
	t.Setenv("PIDECK_V2_HOME", "")
	legacy := filepath.Join(t.TempDir(), "dev.nsgo.pideckv2")
	if err := os.Mkdir(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	posts := make(chan func(), 1)
	cx := core.NewRoot(core.RootOptions{DataDir: legacy, Post: func(fn func()) { posts <- fn }})
	defer cx.Dispose()
	destination := appDataDir(cx)
	if err := os.Mkdir(destination+".migration-v1.lock", 0o700); err != nil {
		t.Fatal(err)
	}
	var result *appStoreResult
	loadAppStore(cx, destination, func(r *appStoreResult) { result = r })
	select {
	case publish := <-posts:
		publish()
	case <-time.After(5 * time.Second):
		t.Fatal("migration error was not published in 5s")
	}
	if result == nil || result.err == nil || result.store != nil {
		t.Fatalf("interrupted migration opened a store: %+v", result)
	}
	if !result.migration {
		t.Fatal("a copy failure was reported as a plain store failure")
	}
	if _, err := os.Stat(destination); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("migration failure created a fresh profile: %v", err)
	}
}

func TestProfileStoreIndependentIdentity(t *testing.T) {
	t.Setenv("PIDECK_V2_HOME", "")
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", t.TempDir())
	t.Setenv("PIDECK_V2_PI_CONFIG", t.TempDir())
	for _, tc := range []struct{ id, legacy, profile string }{
		{"app.pinica", "dev.nsgo.pideckv2", "pinica"},
		{"app.pinica.dev", "dev.nsgo.pideckv2.dev", "pinica-dev"},
	} {
		for _, existing := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/existing=%t", tc.id, existing), func(t *testing.T) {
				base := t.TempDir()
				legacy := filepath.Join(base, tc.legacy)
				if err := os.Mkdir(legacy, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{"theme":"dark"}`), 0o600); err != nil {
					t.Fatal(err)
				}
				destination := filepath.Join(base, tc.profile)
				if existing {
					if err := os.Mkdir(destination, 0o700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(destination, "config.json"), []byte(`{"theme":"light"}`), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				posts := make(chan func(), 1)
				cx := core.NewRoot(core.RootOptions{DataDir: filepath.Join(base, tc.id), Post: func(fn func()) { posts <- fn }})
				defer cx.Dispose()
				if got := appDataDir(cx); got != destination {
					t.Fatalf("profile = %q, want %q", got, destination)
				}
				var result *appStoreResult
				loadAppStore(cx, destination, func(r *appStoreResult) { result = r })
				select {
				case publish := <-posts:
					publish()
				case <-time.After(5 * time.Second):
					t.Fatal("independent profile did not open in 5s")
				}
				wantTheme := "dark"
				if existing {
					wantTheme = "light"
				}
				if result == nil || result.err != nil || result.store == nil || result.store.config().Theme != wantTheme {
					t.Fatalf("independent startup = %+v, want theme %s", result, wantTheme)
				}
			})
		}
	}
}

func TestProfileStoreMigratesBeforeBackgroundOpen(t *testing.T) {
	t.Setenv("PIDECK_V2_HOME", "")
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", t.TempDir())
	t.Setenv("PIDECK_V2_PI_CONFIG", t.TempDir())
	legacy := filepath.Join(t.TempDir(), "dev.nsgo.pideckv2")
	if err := os.Mkdir(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "config.json"), []byte(`{"theme":"dark","titles":{"saved":"Retained"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	posts := make(chan func(), 1)
	cx := core.NewRoot(core.RootOptions{DataDir: legacy, Post: func(fn func()) { posts <- fn }})
	defer cx.Dispose()
	destination := appDataDir(cx)
	if destination != filepath.Join(filepath.Dir(legacy), "pinica") {
		t.Fatalf("default profile = %q", destination)
	}
	var result *appStoreResult
	loadAppStore(cx, destination, func(r *appStoreResult) { result = r })
	select {
	case publish := <-posts:
		if result != nil {
			t.Fatal("worker modified the graph before Post")
		}
		publish()
	case <-time.After(5 * time.Second):
		t.Fatal("migration did not finish in 5s")
	}
	if result == nil || result.err != nil || result.store == nil || result.store.config().Titles["saved"] != "Retained" {
		t.Fatalf("migrated startup = %+v", result)
	}
	custom := t.TempDir()
	t.Setenv("PIDECK_V2_HOME", custom)
	if got := appDataDir(cx); got != custom {
		t.Fatalf("explicit profile changed: %q", got)
	}
}
