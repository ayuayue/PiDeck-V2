//go:build !js && !android && !ios

package workbench

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

// Keep only a few append indexes. A restart scans journal envelopes once; own
// appends update the index, and external appends scan only the validated tail.
// Access is serialized by store.continuationMu, not by UI state.
type continuationProjectionIndex struct {
	Cursor  continuationProjectionCursor
	ModTime time.Time
	Hashes  map[string]string
}

func (s *store) continuationProjectionIndex(file *os.File, info os.FileInfo, sessionID, segmentID string) (continuationProjectionIndex, error) {
	index := continuationProjectionIndex{Cursor: continuationProjectionCursor{SessionID: sessionID, SegmentID: segmentID}, Hashes: map[string]string{}}
	for _, cached := range s.continuationIndexes {
		if cached.Cursor.SessionID != sessionID || cached.Cursor.SegmentID != segmentID {
			continue
		}
		if cached.Cursor.Tail.Consumed == info.Size() && cached.ModTime.Equal(info.ModTime()) {
			return cached, nil
		}
		if info.Size() > cached.Cursor.Tail.Consumed && validateContinuationCursor(file, info.Size(), sessionID, segmentID, cached.Cursor) == nil {
			index = cached
		}
		break
	}
	scanner := continuationProjectionScanner(io.NewSectionReader(file, index.Cursor.Tail.Consumed, info.Size()-index.Cursor.Tail.Consumed))
	for scanner.Scan() {
		record, err := decodeContinuationProjectionRecord(scanner.Bytes())
		if err != nil {
			return index, err
		}
		if index.Cursor.Sequence == ^uint64(0) {
			return index, errors.New("session projection sequence exhausted")
		}
		if err := record.validate(sessionID, segmentID, index.Cursor.Sequence+1); err != nil {
			return index, err
		}
		if !record.External {
			var snapshot continuationTurnSnapshot
			if err := decodeContinuationProjection(record.Turn, &snapshot); err != nil {
				return index, err
			}
			if snapshot.ID != record.TurnID || snapshot.turn.running() {
				return index, errors.New("invalid finished turn in session projection")
			}
		}
		if _, exists := index.Hashes[record.TurnID]; exists {
			return index, fmt.Errorf("duplicate turn identity in session projection: %s", record.TurnID)
		}
		index.Hashes[record.TurnID] = record.Hash
		index.Cursor.Sequence++
		index.Cursor.Tail.Consumed += int64(len(scanner.Bytes())) + 1
	}
	if err := scanner.Err(); err != nil {
		return index, err
	}
	index.Cursor.Tail.Probe = tailProbeAt(file, index.Cursor.Tail.Consumed)
	index.ModTime = info.ModTime()
	return index, nil
}

func (s *store) cacheContinuationProjection(index continuationProjectionIndex) {
	kept := s.continuationIndexes[:0]
	for _, cached := range s.continuationIndexes {
		if cached.Cursor.SessionID != index.Cursor.SessionID || cached.Cursor.SegmentID != index.Cursor.SegmentID {
			kept = append(kept, cached)
		}
	}
	s.continuationIndexes = append(kept, index)
	if len(s.continuationIndexes) > 8 {
		s.continuationIndexes = append([]continuationProjectionIndex(nil), s.continuationIndexes[1:]...)
	}
}

func (s *store) forgetContinuationProjection(sessionID, segmentID string) {
	kept := s.continuationIndexes[:0]
	for _, cached := range s.continuationIndexes {
		if cached.Cursor.SessionID != sessionID || cached.Cursor.SegmentID != segmentID {
			kept = append(kept, cached)
		}
	}
	s.continuationIndexes = kept
}
