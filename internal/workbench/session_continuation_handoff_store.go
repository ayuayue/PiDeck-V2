//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

func (s *store) readSessionHandoff(sessionID, id string) (continuationHandoff, error) {
	var h continuationHandoff
	if !validContinuationID(sessionID) || !validContinuationID(id) {
		return h, errors.New("invalid continuation handoff path")
	}
	root, err := s.continuationRoot(false)
	if err != nil {
		return h, err
	}
	defer root.Close()
	return readContinuationHandoff(root, sessionID, id)
}

func readContinuationHandoff(root *os.Root, sessionID, id string) (continuationHandoff, error) {
	var h continuationHandoff
	if err := readContinuationRecord(root, filepath.Join(sessionID, "handoffs", id+".json"), &h); err != nil {
		return h, err
	}
	if err := h.validate(); err != nil {
		return h, err
	}
	if h.SessionID != sessionID || h.ID != id || h.Revision == 0 {
		return h, errors.New("handoff identity or revision does not match its record")
	}
	return h, nil
}

// The frozen payload cannot change while delivery is retried or reconciled.
// Phase transitions and native acknowledgements are applied by the sender.
func (s *store) saveSessionHandoff(h continuationHandoff) (continuationHandoff, error) {
	if err := h.validate(); err != nil {
		return h, err
	}
	s.continuationMu.Lock()
	defer s.continuationMu.Unlock()
	lease, err := s.lockContinuationMetadata(context.Background(), h.SessionID)
	if err != nil {
		return h, err
	}
	defer lease.Close()
	root, err := s.continuationRoot(true)
	if err != nil {
		return h, err
	}
	defer root.Close()
	return saveContinuationHandoff(root, h)
}

// The caller holds continuationMu, including compound manifest operations.
func saveContinuationHandoff(root *os.Root, h continuationHandoff) (continuationHandoff, error) {
	if err := h.validate(); err != nil {
		return h, err
	}
	previous, err := readContinuationHandoff(root, h.SessionID, h.ID)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return h, err
	}
	if previous.Revision != h.Revision {
		return h, errContinuationConflict
	}
	if err == nil && !sameContinuationHandoffPayload(previous, h) {
		return h, errors.New("cannot change frozen handoff payload")
	}
	if err := validateContinuationHandoffUpdate(previous, h); err != nil {
		return h, err
	}
	if h.Revision == ^uint64(0) {
		return h, errors.New("handoff revision exhausted")
	}
	next := h
	next.Revision++
	dir := filepath.Join(h.SessionID, "handoffs")
	if err := root.MkdirAll(dir, 0o700); err != nil {
		return h, err
	}
	if err := writeContinuationRecord(root, filepath.Join(dir, h.ID+".json"), next); err != nil {
		return h, err
	}
	return next, nil
}

func sameContinuationHandoffPayload(a, b continuationHandoff) bool {
	a.Revision, b.Revision = 0, 0
	a.Phase, b.Phase = "", ""
	a.NativeTurnID, b.NativeTurnID = "", ""
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	return err == nil && string(left) == string(right)
}
