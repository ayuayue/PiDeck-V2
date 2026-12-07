//go:build windows && !js && !android && !ios

package workbench

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// EvalSymlinks does not expand Windows directory junctions. Resolve the actual
// handle here without changing persisted profile or writer identities.
func continuationCodexNativePath(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("empty native scope path")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	var suffix []string
	for current := filepath.Clean(absolute); ; current = filepath.Dir(current) {
		name, err := windows.UTF16PtrFromString(current)
		if err != nil {
			return "", err
		}
		handle, err := windows.CreateFile(name, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
			nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) || filepath.Dir(current) == current {
				return "", err
			}
			suffix = append(suffix, filepath.Base(current))
			continue
		}
		// Keep only one handle open, including when the name buffer must grow.
		resolved, err := func() (string, error) {
			defer windows.CloseHandle(handle)
			buf := make([]uint16, 256)
			for {
				n, err := windows.GetFinalPathNameByHandle(handle, &buf[0], uint32(len(buf)), 0)
				if err != nil {
					return "", err
				}
				if n >= uint32(len(buf)) {
					buf = make([]uint16, n+1)
					continue
				}
				return windows.UTF16ToString(buf[:n]), nil
			}
		}()
		if err != nil {
			return "", err
		}
		if strings.HasPrefix(resolved, `\\?\UNC\`) {
			resolved = `\\` + resolved[8:]
		} else if strings.HasPrefix(resolved, `\\?\`) && len(resolved) >= 6 && resolved[5] == ':' {
			resolved = resolved[4:]
		}
		for i := len(suffix) - 1; i >= 0; i-- {
			resolved = filepath.Join(resolved, suffix[i])
		}
		return filepath.Clean(resolved), nil
	}
}
