//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"os"
)

var errContinuationSourceChanged = errors.New("native source changed; refresh history before switching")

// Capture after importing native history and before building its handoff. This
// guards that observation, not an arbitrary file rewrite with forged metadata,
// and cannot lock a CLI which does not participate in PiDeck's writer lease.
type continuationSourceFiles struct {
	sessionID string
	revision  uint64
	segments  []continuationSegment
	files     []continuationNativeFile
}

type continuationNativeFile struct {
	path string
	info os.FileInfo
	tail string
}

func captureContinuationSource(ctx context.Context, m sessionContinuation) (continuationSourceFiles, error) {
	var snapshot continuationSourceFiles
	if err := m.validate(); err != nil {
		return snapshot, err
	}
	if m.Revision == 0 || m.PendingHandoffID != "" {
		return snapshot, errContinuationConflict
	}
	snapshot = continuationSourceFiles{sessionID: m.SessionID, revision: m.Revision,
		segments: append([]continuationSegment(nil), m.Segments...)}
	for _, segment := range m.Segments {
		if segment.Binding.Target != "" || segment.Binding.NativePath == "" {
			return continuationSourceFiles{}, errors.New("native source requires a local transcript path")
		}
		file, err := readContinuationNativeFile(ctx, segment.Binding.NativePath)
		if err != nil {
			return continuationSourceFiles{}, err
		}
		snapshot.files = append(snapshot.files, file)
	}
	return snapshot, nil
}

func readContinuationNativeFile(ctx context.Context, path string) (continuationNativeFile, error) {
	var snapshot continuationNativeFile
	if err := ctx.Err(); err != nil {
		return snapshot, err
	}
	file, err := os.Open(path)
	if err != nil {
		return snapshot, errors.Join(errContinuationSourceChanged, err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return snapshot, err
	}
	if !info.Mode().IsRegular() {
		return snapshot, errors.New("native transcript is not a regular file")
	}
	n := min(info.Size(), int64(tailProbe))
	tail := make([]byte, int(n))
	if n != 0 {
		if _, err := file.ReadAt(tail, info.Size()-n); err != nil {
			return snapshot, errors.Join(errContinuationSourceChanged, err)
		}
		if tail[len(tail)-1] != '\n' {
			return snapshot, errors.Join(errContinuationSourceChanged, errContinuationPartial)
		}
	}
	after, err := file.Stat()
	if err != nil {
		return snapshot, err
	}
	if info.Size() != after.Size() || !info.ModTime().Equal(after.ModTime()) {
		return snapshot, errContinuationSourceChanged
	}
	if err := ctx.Err(); err != nil {
		return snapshot, err
	}
	return continuationNativeFile{path: path, info: info, tail: continuationContentHash(tail)}, nil
}

func (snapshot continuationSourceFiles) check(ctx context.Context, m sessionContinuation) error {
	if snapshot.sessionID != m.SessionID || snapshot.revision == 0 || len(snapshot.files) == 0 ||
		len(snapshot.files) != len(snapshot.segments) || len(m.Segments) < len(snapshot.segments) {
		return errors.New("native source observation does not cover this continuation")
	}
	for i, segment := range snapshot.segments {
		if m.Segments[i].ID != segment.ID || m.Segments[i].Binding != segment.Binding {
			return errContinuationSourceChanged
		}
		now, err := readContinuationNativeFile(ctx, snapshot.files[i].path)
		if err != nil {
			return err
		}
		before := snapshot.files[i]
		if !os.SameFile(before.info, now.info) || before.info.Size() != now.info.Size() ||
			!before.info.ModTime().Equal(now.info.ModTime()) || before.tail != now.tail {
			return errContinuationSourceChanged
		}
	}
	return nil
}
