package appinfo

import (
	"os"
	"path/filepath"
	"runtime"
)

// ProfileDir separates the product's files from the framework's stable app ID.
// Explicit paths (including test profiles) keep their existing meaning.
func ProfileDir(frameworkDir string) string {
	name := ""
	switch filepath.Base(frameworkDir) {
	case "dev.nsgo.pideckv2":
		name = "pinica"
	case "dev.nsgo.pideckv2.dev":
		name = "pinica-dev"
	default:
		return frameworkDir
	}
	return filepath.Join(filepath.Dir(frameworkDir), name)
}

// DefaultProfileDir is also available before the desktop graph starts.
func DefaultProfileDir(appID string) string {
	if appID == "" {
		appID = "dev.nsgo.pideckv2"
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
