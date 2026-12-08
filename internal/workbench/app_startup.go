//go:build !js && !android && !ios

package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"example.com/pideck/internal/appinfo"
	"github.com/nsgo-dev/nsgo/core"
)

type appStoreResult struct {
	dir           string
	store         *store
	err           error
	migration     bool // err came from the legacy profile copy
	favorites     []favoriteEntry
	tasks         *tasksFile
	announcements *announceCache
	extensions    startupExtensionPaths
	notifications []notificationRecord
	customSound   []byte
	brand         brandImage
	crash         crashSnapshot
	policyPath    string
	timings       startupTimings
}

type startupTimings struct {
	migration time.Duration
	store     time.Duration
	resources time.Duration
	records   time.Duration
}

func prepareAppStore(dir string) *appStoreResult {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return &appStoreResult{dir: dir, err: err}
	}
	started := time.Now()
	st, err := newStoreWithSessions(dir, piSessionsDir())
	result := &appStoreResult{dir: dir, store: st, err: err}
	result.timings.store = time.Since(started)
	if err == nil {
		cfg := st.config()
		// Resource installation and saved records own separate files. Join
		// before publication so the UI never sees partially prepared state.
		resourcesDone := make(chan struct{})
		go func() {
			defer close(resourcesDone)
			started := time.Now()
			ensureAddonDirs(st.dir)
			ensurePromptLibrary(filepath.Join(st.dir, "prompts"))
			result.extensions = prepareStartupExtensions(st.dir)
			result.policyPath = writeSecurityPolicyFile(st.dir, cfg.SecurityLevel)
			result.timings.resources = time.Since(started)
		}()
		started := time.Now()
		result.favorites = readFavorites(filepath.Join(st.dir, "favorites.json"))
		result.tasks = readTasksFile(filepath.Join(st.dir, "tasks.json"))
		result.announcements = readAnnouncementCache(filepath.Join(st.dir, "announcements-cache.json"))
		result.notifications = readNotificationHistory(filepath.Join(st.dir, "notifications.yaml"))
		result.crash = readCrashSnapshot(st.dir)
		if cfg.LogoCustomImage != "" {
			result.brand, _ = decodeBrandImage(cfg.LogoCustomImage)
		}
		if name := strings.TrimSpace(cfg.SoundCustom); name != "" {
			result.customSound = readCustomSound(st.dir, name)
			if len(result.customSound) == 0 {
				st.edit(func(c *config) { c.SoundCustom = "" })
			}
		}
		result.timings.records = time.Since(started)
		<-resourcesDone
	}
	return result
}

func appDataDir(cx *core.Scope) string {
	if custom := os.Getenv("PIDECK_V2_HOME"); custom != "" {
		return custom
	}
	return appinfo.ProfileDir(cx.DataDir())
}

func loadAppStore(cx *core.Scope, dir string, after func(*appStoreResult)) {
	loadAppStoreWithProgress(cx, dir, nil, after)
}

func loadAppStoreWithProgress(cx *core.Scope, dir string, progress func(string), after func(*appStoreResult)) {
	ctx := cx.Context()
	report := func(stage string) {
		if progress != nil && ctx.Err() == nil {
			cx.Post(func() {
				if ctx.Err() == nil {
					progress(stage)
				}
			})
		}
	}
	legacyDir := appinfo.LegacyProfileDir(cx.DataDir())
	customProfile := os.Getenv("PIDECK_V2_HOME") != ""
	go func() {
		if ctx.Err() != nil {
			return
		}
		var result *appStoreResult
		var migration time.Duration
		if !customProfile && appinfo.ProfileDir(legacyDir) == dir {
			report("正在准备旧版数据…")
			started := time.Now()
			if err := migrateProfile(ctx, legacyDir, dir); err != nil {
				result = &appStoreResult{dir: dir, migration: true, err: err}
			}
			migration = time.Since(started)
		}
		if result == nil {
			report("正在准备本地资源与记录…")
			result = prepareAppStore(dir)
		}
		result.timings.migration = migration
		if ctx.Err() != nil {
			return
		}
		cx.Post(func() {
			if ctx.Err() == nil {
				after(result)
			}
		})
	}()
}
