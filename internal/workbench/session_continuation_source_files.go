//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"fmt"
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
	files     []continuationNativeFile // indexed by segment; zero for a verified unsent target
}

type continuationNativeFile struct {
	path string
	info os.FileInfo
	tail string
}

func captureContinuationSource(ctx context.Context, m sessionContinuation, root *os.Root) (continuationSourceFiles, error) {
	var snapshot continuationSourceFiles
	if err := m.validate(); err != nil {
		return snapshot, err
	}
	if m.Revision == 0 || m.PendingHandoffID != "" {
		return snapshot, errContinuationConflict
	}
	snapshot = continuationSourceFiles{sessionID: m.SessionID, revision: m.Revision,
		segments: append([]continuationSegment(nil), m.Segments...)}
	seen := make(map[string]bool, len(m.Segments))
	for _, segment := range m.Segments {
		if err := ctx.Err(); err != nil {
			return continuationSourceFiles{}, err
		}
		if segment.HandoffID != "" {
			if root == nil {
				return continuationSourceFiles{}, errContinuationConflict
			}
			h, err := readContinuationHandoff(root, m.SessionID, segment.HandoffID)
			if err != nil {
				return continuationSourceFiles{}, err
			}
			if h.Phase == continuationFailed {
				if err := checkContinuationUnsentTarget(root, m, segment, h, seen); err != nil {
					return continuationSourceFiles{}, err
				}
				snapshot.files = append(snapshot.files, continuationNativeFile{})
				continue
			}
		}
		if seen[m.ActiveSegmentID] {
			return continuationSourceFiles{}, fmt.Errorf("%w: segment after the active source is not a cancelled target", errContinuationConflict)
		}
		seen[segment.ID] = true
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

// Only failed handoffs can prove that a bound target was never sent to. Keep
// those bindings in the manifest, but require no journal or context reference
// before omitting their native files from source history.
func checkContinuationUnsentTarget(root *os.Root, m sessionContinuation, segment continuationSegment,
	h continuationHandoff, seen map[string]bool) error {
	b := segment.Binding
	selection := continuationBackendSelection{Target: b.Target, Driver: b.Driver, Preset: b.Preset, Profile: b.Profile, Cwd: b.Cwd}
	if segment.ID == m.ActiveSegmentID || h.TargetSegmentID != segment.ID || h.Target != selection || !seen[h.SourceSegmentID] ||
		(seen[m.ActiveSegmentID] && h.SourceSegmentID != m.ActiveSegmentID) || segment.FirstTurn != "" || segment.LastTurn != "" ||
		(m.ContextBoundary != nil && m.ContextBoundary.SegmentID == segment.ID) {
		return fmt.Errorf("%w: inconsistent cancelled target %s", errContinuationConflict, segment.ID)
	}
	if err := validateContinuationSwitchContext(h); err != nil {
		return err
	}
	if _, err := root.Lstat(continuationProjectionPath(m.SessionID, segment.ID)); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return err
		}
		return fmt.Errorf("%w: cancelled target %s has a projection", errContinuationConflict, segment.ID)
	}
	return nil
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
		before := snapshot.files[i]
		if before.path == "" {
			if current := m.Segments[i]; current.HandoffID != segment.HandoffID || current.FirstTurn != "" || current.LastTurn != "" {
				return errContinuationSourceChanged
			}
			continue
		}
		now, err := readContinuationNativeFile(ctx, before.path)
		if err != nil {
			return err
		}
		if !os.SameFile(before.info, now.info) || before.info.Size() != now.info.Size() ||
			!before.info.ModTime().Equal(now.info.ModTime()) || before.tail != now.tail {
			return errContinuationSourceChanged
		}
	}
	return nil
}
