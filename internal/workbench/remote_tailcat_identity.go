//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

var errTailcatIdentity = errors.New("Tailcat identity is unavailable; check permissions or reset the identity")

// The private identity is excluded from backups and diagnostics. A corrupt
// existing file is never replaced implicitly: that would strand paired phones.
func tailcatIdentity(ctx context.Context, executable, directory string) (string, error) {
	if err := privateTailcatDirectory(directory); err != nil {
		return "", errTailcatIdentity
	}
	path := filepath.Join(directory, "identity.private.json")
	if _, err := os.Lstat(path); err == nil {
		return path, validateTailcatIdentity(path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", errTailcatIdentity
	}
	stage, err := os.MkdirTemp(directory, ".identity-")
	if err != nil {
		return "", errTailcatIdentity
	}
	defer os.RemoveAll(stage)
	generated := filepath.Join(stage, "identity.private.json")
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, "genkey", "--key="+generated, "--fixed-region")
	cmd.Env = append(toolEnvironment(), "TAILCAT_ADDR_FILE=")
	hideWindow(cmd)
	// genkey prints the capability. Neither stream may enter diagnostics.
	if err := cmd.Run(); err != nil {
		return "", errTailcatIdentity
	}
	if err := validateTailcatIdentity(generated); err != nil {
		return "", err
	}
	// Publish without overwriting another process's identity. Both candidates
	// live on the same private filesystem; a competing publication wins.
	if err := os.Link(generated, path); err != nil && !errors.Is(err, os.ErrExist) {
		return "", errTailcatIdentity
	}
	return path, validateTailcatIdentity(path)
}

func validateTailcatIdentity(path string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > 65536 {
		return errTailcatIdentity
	}
	if err := restrictTailcatIdentity(path); err != nil {
		return errTailcatIdentity
	}
	file, err := os.Open(path)
	if err != nil {
		return errTailcatIdentity
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 65537))
	var key struct {
		Private string
		Public  struct {
			RegionID     int
			PresharedKey string
		}
	}
	if err != nil || len(data) > 65536 || json.Unmarshal(data, &key) != nil || key.Private == "" || key.Public.RegionID <= 0 || key.Public.PresharedKey == "" {
		return errTailcatIdentity
	}
	// Tailcat itself validates key material when loading the saved file.
	return nil
}

func privateTailcatDirectory(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errTailcatIdentity
	}
	return restrictTailcatDirectory(path)
}
