//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var errContinuationLeaseBusy = errors.New("session continuation writer is already owned")

// Locks live outside the manifest catalog. Never unlink them: another process
// may still hold the old inode. Kernel ownership ends on close or process exit,
// not on a timeout, PID probe, or a persisted sending marker.
func (s *store) lockContinuationResource(ctx context.Context, key string) (*os.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.dir == "" {
		return nil, errors.New("session continuation store has no data directory")
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	const dir = "session-continuation-locks"
	if err := root.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// Case aliases can address the same directory on Windows and common macOS
	// volumes. Conservatively serialize them on case-sensitive volumes too.
	key = strings.ToLower(key)
	file, err := root.OpenFile(filepath.Join(dir, continuationContentHash([]byte(key))+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockContinuationFile(file); err != nil {
		file.Close()
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

// Metadata operations hold continuationMu first, then this nonblocking lock.
// Runtime leases use different keys and can outlive a metadata transaction.
func (s *store) lockContinuationMetadata(ctx context.Context, sessionID string) (*os.File, error) {
	if !validContinuationID(sessionID) {
		return nil, errors.New("invalid continuation session identity")
	}
	return s.lockContinuationResource(ctx, "metadata\x00"+sessionID)
}
