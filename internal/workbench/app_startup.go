//go:build !js && !android && !ios

package workbench

import (
	"os"
	"path/filepath"
	"strings"

	"example.com/pideck/internal/appinfo"
	"github.com/nsgo-dev/nsgo/core"
)

type appStoreResult struct {
	dir           string
	store         *store
	err           error
	favorites     []favoriteEntry
	tasks         *tasksFile
	announcements *announceCache
	extensions    startupExtensionPaths
	notifications []notificationRecord
	customSound   []byte
	brand         brandImage
	crash         crashSnapshot
	policyPath    string
}

func prepareAppStore(dir string) *appStoreResult {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return &appStoreResult{dir: dir, err: err}
	}
	st, err := newStoreWithSessions(dir, piSessionsDir())
	result := &appStoreResult{dir: dir, store: st, err: err}
	if err == nil {
		ensureAddonDirs(st.dir)
		ensurePromptLibrary(filepath.Join(st.dir, "prompts"))
		result.favorites = readFavorites(filepath.Join(st.dir, "favorites.json"))
		result.tasks = readTasksFile(filepath.Join(st.dir, "tasks.json"))
		result.announcements = readAnnouncementCache(filepath.Join(st.dir, "announcements-cache.json"))
		result.extensions = prepareStartupExtensions(st.dir)
		result.notifications = readNotificationHistory(filepath.Join(st.dir, "notifications.yaml"))
		result.crash = readCrashSnapshot(st.dir)
		cfg := st.config()
		result.policyPath = writeSecurityPolicyFile(st.dir, cfg.SecurityLevel)
		if cfg.LogoCustomImage != "" {
			result.brand, _ = decodeBrandImage(cfg.LogoCustomImage)
		}
		if name := strings.TrimSpace(cfg.SoundCustom); name != "" {
			result.customSound = readCustomSound(st.dir, name)
			if len(result.customSound) == 0 {
				st.edit(func(c *config) { c.SoundCustom = "" })
			}
		}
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
	ctx := cx.Context()
	legacyDir := cx.DataDir()
	customProfile := os.Getenv("PIDECK_V2_HOME") != ""
	go func() {
		if ctx.Err() != nil {
			return
		}
		var result *appStoreResult
		if !customProfile && appinfo.ProfileDir(legacyDir) == dir {
			if err := migrateProfile(ctx, legacyDir, dir); err != nil {
				result = &appStoreResult{dir: dir, err: err}
			}
		}
		if result == nil {
			result = prepareAppStore(dir)
		}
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
