//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// A failed copy must never be opened as a fresh or successfully migrated store.
const profileMigrationIncomplete = ".pinica-migration-incomplete-v1"

// migrateProfile copies a stopped legacy profile once. Existing destinations
// are authoritative and are never merged. Files are created exclusively under
// rooted handles, so links cannot redirect a copy outside either profile.
func migrateProfile(ctx context.Context, source, destination string) error {
	if source == destination {
		return nil
	}
	lock := destination + ".migration-v1.lock"
	if _, err := os.Lstat(lock); err == nil {
		return fmt.Errorf("Pinica profile migration is already in progress or was interrupted: %s", lock)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := os.Lstat(filepath.Join(destination, profileMigrationIncomplete)); err == nil {
		return fmt.Errorf("incomplete Pinica profile migration: %s; keep the old profile and inspect the new directory before retrying", destination)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if info, err := os.Lstat(destination); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("Pinica profile is not a regular directory: %s", destination)
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	info, err := os.Lstat(source)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || pathWithin(source, destination) || pathWithin(destination, source) {
		return fmt.Errorf("unsafe Pinica profile migration paths")
	}
	src, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer src.Close()
	if err := ctx.Err(); err != nil {
		return err
	}
	// Reserve migration before publishing the directory. Another app launch
	// must not open it in the gap before the incomplete marker is created.
	if err := os.Mkdir(lock, 0o700); err != nil {
		return err
	}
	if err := os.Mkdir(destination, 0o700); err != nil {
		return errors.Join(err, os.Remove(lock))
	}
	dst, err := os.OpenRoot(destination)
	if err != nil {
		return err
	}
	defer dst.Close()
	marker, err := dst.OpenFile(profileMigrationIncomplete, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := marker.Close(); err != nil {
		return err
	}
	err = fs.WalkDir(src.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if entry.IsDir() {
			return dst.Mkdir(name, 0o700)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("cannot migrate non-regular profile entry: %s", name)
		}
		return copyProfileFile(ctx, src, dst, name)
	})
	if err != nil {
		return fmt.Errorf("Pinica profile migration stopped (old data retained): %w", err)
	}
	if err := dst.Remove(profileMigrationIncomplete); err != nil {
		return err
	}
	return os.Remove(lock)
}

// discardInterruptedProfile drops what a stopped migration left behind: the
// unfinished copy and its reservation. The legacy source is never touched,
// so the next attempt copies it again from the start. It refuses to delete
// a profile that was not left in the incomplete state.
func discardInterruptedProfile(destination string) error {
	lock := destination + ".migration-v1.lock"
	marker, err := os.Lstat(filepath.Join(destination, profileMigrationIncomplete))
	switch {
	case err == nil:
		if !marker.Mode().IsRegular() {
			return fmt.Errorf("incomplete migration marker is not a regular file: %s", destination)
		}
		if err := os.RemoveAll(destination); err != nil {
			return err
		}
	case errors.Is(err, os.ErrNotExist):
		// The copy never published anything; only the reservation is stale.
	default:
		return err
	}
	if err := os.Remove(lock); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func copyProfileFile(ctx context.Context, src, dst *os.Root, name string) error {
	in, err := src.Open(name)
	if err != nil {
		return err
	}
	defer in.Close()
	before, err := in.Stat()
	if err != nil {
		return err
	}
	if !before.Mode().IsRegular() {
		return fmt.Errorf("profile entry changed type: %s", name)
	}
	out, err := dst.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600|before.Mode().Perm()&0o100)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, &profileCopyReader{ctx: ctx, reader: in})
	syncErr := out.Sync()
	closeErr := out.Close()
	after, statErr := in.Stat()
	if err := errors.Join(copyErr, syncErr, closeErr, statErr); err != nil {
		return err
	}
	if before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		return fmt.Errorf("profile changed during migration; exit the old app before retrying: %s", name)
	}
	return nil
}

type profileCopyReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *profileCopyReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}
