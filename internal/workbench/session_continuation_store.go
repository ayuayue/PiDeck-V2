//go:build !js && !android && !ios

package workbench

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// This bounds metadata and frozen handoffs, not segment transcripts. Oversize
// records fail visibly; no part of a request or history is silently trimmed.
const continuationRecordBytes = 32 << 20

func (s *store) continuationRoot(create bool) (*os.Root, error) {
	if s.dir == "" {
		return nil, errors.New("session continuation store has no data directory")
	}
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if create {
		if err := root.MkdirAll("session-continuations", 0o700); err != nil {
			return nil, err
		}
	}
	return root.OpenRoot("session-continuations")
}

func (s *store) readSessionContinuation(id string) (sessionContinuation, error) {
	var m sessionContinuation
	if !validContinuationID(id) {
		return m, errors.New("invalid continuation session identity")
	}
	root, err := s.continuationRoot(false)
	if err != nil {
		return m, err
	}
	defer root.Close()
	return readContinuationManifest(root, id)
}

func readContinuationManifest(root *os.Root, id string) (sessionContinuation, error) {
	var m sessionContinuation
	if err := readContinuationRecord(root, filepath.Join(id, "manifest.json"), &m); err != nil {
		return m, err
	}
	if err := m.validate(); err != nil {
		return m, err
	}
	if m.SessionID != id || m.Revision == 0 {
		return m, errors.New("continuation manifest identity or revision does not match its directory")
	}
	return m, nil
}

// The caller supplies the revision it loaded (zero for a first conversion).
// A failed save returns no new revision and never changes a legacy session.
func (s *store) saveSessionContinuation(m sessionContinuation) (sessionContinuation, error) {
	if err := m.validate(); err != nil {
		return m, err
	}
	s.continuationMu.Lock()
	defer s.continuationMu.Unlock()
	lease, err := s.lockContinuationMetadata(context.Background(), m.SessionID)
	if err != nil {
		return m, err
	}
	defer lease.Close()
	root, err := s.continuationRoot(true)
	if err != nil {
		return m, err
	}
	defer root.Close()
	return saveContinuationManifest(root, m)
}

// The caller holds continuationMu across any related handoff writes.
func saveContinuationManifest(root *os.Root, m sessionContinuation) (sessionContinuation, error) {
	if err := m.validate(); err != nil {
		return m, err
	}
	previous, err := readContinuationManifest(root, m.SessionID)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return m, err
	}
	if previous.Revision != m.Revision || (err == nil && previous.Workspace != m.Workspace) {
		return m, errContinuationConflict
	}
	if len(m.Segments) < len(previous.Segments) {
		return m, errors.New("continuation cannot remove existing segments")
	}
	for i, existing := range previous.Segments {
		next := m.Segments[i]
		before, after := existing.Binding, next.Binding
		before.NativePath, after.NativePath = "", ""
		if existing.ID != next.ID || before != after {
			return m, errors.New("continuation segment order and native identity are immutable")
		}
	}
	// A manifest cannot publish a reference to a handoff that never made
	// it to disk. Delivery state has one owner: the handoff record.
	refs := make(map[string]string)
	if m.PendingHandoffID != "" {
		refs[m.PendingHandoffID] = ""
	}
	for _, segment := range m.Segments {
		if segment.HandoffID != "" {
			if target := refs[segment.HandoffID]; target != "" && target != segment.ID {
				return m, errors.New("handoff is referenced by multiple target segments")
			}
			refs[segment.HandoffID] = segment.ID
		}
	}
	for id, target := range refs {
		h, err := readContinuationHandoff(root, m.SessionID, id)
		if err != nil {
			return m, fmt.Errorf("read referenced handoff: %w", err)
		}
		sourceFound := false
		for _, segment := range m.Segments {
			sourceFound = sourceFound || segment.ID == h.SourceSegmentID
			if segment.ID == target {
				binding := segment.Binding
				selection := continuationBackendSelection{Target: binding.Target, Driver: binding.Driver,
					Preset: binding.Preset, Profile: binding.Profile, Cwd: binding.Cwd}
				if h.TargetSegmentID != target || h.Target != selection {
					return m, errors.New("handoff target does not match its native segment")
				}
			}
		}
		if !sourceFound {
			return m, errors.New("handoff source segment is missing")
		}
	}
	if err := validateContinuationPendingUpdate(root, previous, m); err != nil {
		return m, err
	}
	if m.Revision == ^uint64(0) {
		return m, errors.New("continuation revision exhausted")
	}
	next := m
	next.Revision++
	if err := root.MkdirAll(m.SessionID, 0o700); err != nil {
		return m, err
	}
	if err := writeContinuationRecord(root, filepath.Join(m.SessionID, "manifest.json"), next); err != nil {
		return m, err
	}
	return next, nil
}

// One invalid/unsupported manifest does not hide other readable sessions.
// Callers must surface failures rather than interpret them as legacy sessions.
func (s *store) readSessionContinuations() ([]sessionContinuation, []error) {
	manifests, failed := s.readSessionContinuationEntries()
	var failures []error
	for _, err := range failed {
		failures = append(failures, err)
	}
	return manifests, failures
}

// Failed directory IDs remain reserved during startup, so an unreadable or
// future manifest cannot silently fall back to a writable legacy session.
func (s *store) readSessionContinuationEntries() ([]sessionContinuation, map[string]error) {
	root, err := s.continuationRoot(false)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, map[string]error{"": err}
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		return nil, map[string]error{"": err}
	}
	entries, readErr := dir.ReadDir(-1)
	if err := errors.Join(readErr, dir.Close()); err != nil {
		return nil, map[string]error{"": err}
	}
	var manifests []sessionContinuation
	failures := map[string]error{}
	for _, entry := range entries {
		if !entry.IsDir() || !validContinuationID(entry.Name()) {
			continue
		}
		m, err := readContinuationManifest(root, entry.Name())
		if err != nil {
			failures[entry.Name()] = fmt.Errorf("read continuation %s: %w", entry.Name(), err)
			continue
		}
		manifests = append(manifests, m)
	}
	return manifests, failures
}

func readContinuationRecord(root *os.Root, name string, dst any) error {
	file, err := root.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, continuationRecordBytes+1))
	if err != nil {
		return err
	}
	if len(raw) > continuationRecordBytes {
		return errors.New("session continuation metadata exceeds size limit")
	}
	var header struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return fmt.Errorf("decode session continuation metadata: %w", err)
	}
	if header.Version != sessionContinuationVersion {
		return fmt.Errorf("%w: %d", errContinuationVersion, header.Version)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("decode session continuation metadata: %w", err)
	}
	return nil
}

// Keep operations relative to the open root: writeFileAtomic's absolute paths
// cannot enforce containment if a data subdirectory is replaced by a symlink.
func writeContinuationRecord(root *os.Root, name string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(raw) > continuationRecordBytes {
		return errors.New("session continuation metadata exceeds size limit")
	}
	return writeContinuationBytes(root, name, raw)
}

func writeContinuationBytes(root *os.Root, name string, raw []byte) error {
	tmpName := filepath.Join(filepath.Dir(name), ".pideck-"+rand.Text()+".tmp")
	file, err := root.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer root.Remove(tmpName)
	_, writeErr := file.Write(raw)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	return root.Rename(tmpName, name)
}
