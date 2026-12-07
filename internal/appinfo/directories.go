package appinfo

import (
	"os"
	"path/filepath"
	"runtime"
)

// ProfileDir keeps the product's files in the same location across app IDs.
// Explicit paths (including test profiles) keep their existing meaning.
func ProfileDir(frameworkDir string) string {
	name := ""
	switch filepath.Base(frameworkDir) {
	case ID, "dev.nsgo.pideckv2":
		name = "pinica"
	case ID + ".dev", "dev.nsgo.pideckv2.dev":
		name = "pinica-dev"
	default:
		return frameworkDir
	}
	return filepath.Join(filepath.Dir(frameworkDir), name)
}

// LegacyProfileDir locates the original native profile for the one-time copy.
// New framework caches are never treated as business data to migrate.
func LegacyProfileDir(frameworkDir string) string {
	switch filepath.Base(frameworkDir) {
	case ID:
		return filepath.Join(filepath.Dir(frameworkDir), "dev.nsgo.pideckv2")
	case ID + ".dev":
		return filepath.Join(filepath.Dir(frameworkDir), "dev.nsgo.pideckv2.dev")
	default:
		return frameworkDir
	}
}

// DefaultProfileDir is also available before the desktop graph starts.
func DefaultProfileDir(appID string) string {
	if appID == "" {
		appID = ID
	}
	var base string
	if runtime.GOOS == "linux" {
		base = os.Getenv("XDG_DATA_HOME")
		if base == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return ""
			}
			base = filepath.Join(home, ".local", "share")
		}
	} else {
		var err error
		base, err = os.UserConfigDir()
		if err != nil {
			return ""
		}
	}
	return ProfileDir(filepath.Join(base, appID))
}
