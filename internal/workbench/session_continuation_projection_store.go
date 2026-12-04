//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"
)

// Only finished turns are frozen. Live events stay with their native owner;
// persisted snapshots never create a second source of running state.
// Callers hand over an immutable snapshot before running this off the UI thread.
func (s *store) appendContinuationTurn(sessionID, segmentID string, t turn) (cursor continuationProjectionCursor, err error) {
	raw, record, err := continuationTurnRecord(sessionID, segmentID, t)
	if err != nil {
		return cursor, err
	}
	s.continuationMu.Lock()
	defer s.continuationMu.Unlock()
	lease, err := s.lockContinuationMetadata(context.Background(), sessionID)
	if err != nil {
		return cursor, err
	}
	defer lease.Close()
	root, err := s.continuationRoot(true)
	if err != nil {
		return cursor, err
	}
	defer root.Close()
	return s.appendContinuationRecord(root, sessionID, segmentID, raw, record)
}

// The caller holds the store mutex and logical-session metadata lock. This
// lets a verified native terminal snapshot commit before transaction cleanup.
func (s *store) appendContinuationRecord(root *os.Root, sessionID, segmentID string, raw []byte,
	record continuationProjectionRecord) (cursor continuationProjectionCursor, err error) {
	defer func() {
		if err != nil {
			s.forgetContinuationProjection(sessionID, segmentID)
		}
	}()
	path := continuationProjectionPath(sessionID, segmentID)
	if err := root.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return cursor, err
	}
	file, err := root.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return cursor, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return cursor, err
	}
	index, err := s.continuationProjectionIndex(file, info, sessionID, segmentID)
	if err != nil {
		return cursor, err
	}
	if previous, exists := index.Hashes[record.TurnID]; exists && previous != record.Hash {
		return cursor, fmt.Errorf("%w: finished projection turn changed", errContinuationConflict)
	}
	if record.External {
		if err := ensureContinuationBlob(root, sessionID, record.Hash, raw); err != nil {
			return cursor, err
		}
	}
	if _, exists := index.Hashes[record.TurnID]; exists {
		s.cacheContinuationProjection(index)
		return index.Cursor, nil
	}
	if index.Cursor.Sequence == ^uint64(0) {
		return cursor, errors.New("session projection sequence exhausted")
	}
	record.Sequence = index.Cursor.Sequence + 1
	line, err := json.Marshal(record)
	if err != nil {
		return cursor, err
	}
	line = append(line, '\n')
	if len(line) >= continuationProjectionLineBytes {
		return cursor, errors.New("session projection envelope exceeds size limit")
	}
	if _, err := file.Write(line); err != nil {
		return cursor, err
	}
	if err := file.Sync(); err != nil {
		return cursor, err
	}
	info, err = file.Stat()
	if err != nil {
		return cursor, err
	}
	index.Cursor.Sequence = record.Sequence
	index.Cursor.Tail.Consumed += int64(len(line))
	index.Cursor.Tail.Probe = tailProbeAt(file, index.Cursor.Tail.Consumed)
	if err := file.Close(); err != nil {
		return cursor, err
	}
	index.ModTime = info.ModTime()
	index.Hashes[record.TurnID] = record.Hash
	s.cacheContinuationProjection(index)
	return index.Cursor, nil
}

func continuationTurnRecord(sessionID, segmentID string, t turn) ([]byte, continuationProjectionRecord, error) {
	if !validContinuationID(sessionID) || !validContinuationID(segmentID) || t.ID == "" || !utf8.ValidString(t.ID) || t.running() {
		return nil, continuationProjectionRecord{}, errors.New("invalid or unfinished session projection turn")
	}
	raw, err := json.Marshal(snapshotContinuationTurn(t))
	record := continuationProjectionRecord{Version: sessionContinuationVersion, SessionID: sessionID,
		SegmentID: segmentID, TurnID: t.ID, Hash: continuationContentHash(raw), Bytes: int64(len(raw)),
		External: len(raw) > continuationInlineBytes}
	if !record.External {
		record.Turn = raw
	}
	return raw, record, err
}

// Return good rows before a damaged tail together with an error. Never advance
// the cursor past a row that could not be verified/restored from its own source.
func (s *store) readContinuationTurns(sessionID, segmentID string, cursor continuationProjectionCursor, limit int) (page continuationProjectionPage, err error) {
	page.Next = cursor
	if !validContinuationID(sessionID) || !validContinuationID(segmentID) || limit <= 0 || limit > continuationPageTurns {
		return page, errors.New("invalid session projection page request")
	}
	s.continuationMu.Lock()
	defer s.continuationMu.Unlock()
	root, err := s.continuationRoot(false)
	if err != nil {
		return page, err
	}
	defer root.Close()
	file, err := root.Open(continuationProjectionPath(sessionID, segmentID))
	if err != nil {
		return page, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return page, err
	}
	if err := validateContinuationCursor(file, info.Size(), sessionID, segmentID, cursor); err != nil {
		return page, err
	}
	page.Next.SessionID, page.Next.SegmentID = sessionID, segmentID
	scanner := continuationProjectionScanner(io.NewSectionReader(file, cursor.Tail.Consumed, info.Size()-cursor.Tail.Consumed))
	seen := make(map[string]bool)
	defer func() {
		page.Next.Tail.Probe = tailProbeAt(file, page.Next.Tail.Consumed)
		page.More = page.Next.Tail.Consumed < info.Size()
	}()
	for len(page.Turns) < limit && scanner.Scan() {
		record, err := decodeContinuationProjectionRecord(scanner.Bytes())
		if err != nil {
			return page, err
		}
		if page.Next.Sequence == ^uint64(0) {
			return page, errors.New("session projection sequence exhausted")
		}
		if err := record.validate(sessionID, segmentID, page.Next.Sequence+1); err != nil {
			return page, err
		}
		if seen[record.TurnID] {
			return page, errors.New("duplicate turn identity in session projection page")
		}
		t, err := readContinuationSnapshot(root, record)
		if err != nil {
			return page, err
		}
		seen[record.TurnID] = true
		page.Turns = append(page.Turns, t)
		page.Next.Sequence++
		page.Next.Tail.Consumed += int64(len(scanner.Bytes())) + 1
	}
	return page, scanner.Err()
}
