//go:build !js && !android && !ios

package workbench

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

var errContinuationPartial = errors.New("session projection has an incomplete final record")

func continuationProjectionPath(sessionID, segmentID string) string {
	return filepath.Join(sessionID, "segments", segmentID+".jsonl")
}

func continuationBlobPath(sessionID, hash string) string {
	return filepath.Join(sessionID, "blobs", hash+".json")
}

// Refuse a conflicting/corrupt existing blob rather than overwrite evidence.
// A missing blob may be recreated from the exact source snapshot being saved.
func ensureContinuationBlob(root *os.Root, sessionID, hash string, raw []byte) error {
	path := continuationBlobPath(sessionID, hash)
	file, err := root.Open(path)
	if err == nil {
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			return err
		}
		digest := sha256.New()
		if info.Size() != int64(len(raw)) {
			return errors.New("session projection blob size mismatch")
		}
		if _, err := io.Copy(digest, file); err != nil {
			return err
		}
		if hex.EncodeToString(digest.Sum(nil)) != hash {
			return errors.New("session projection blob checksum mismatch")
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := root.MkdirAll(filepath.Join(sessionID, "blobs"), 0o700); err != nil {
		return err
	}
	return writeContinuationBytes(root, path, raw)
}

func readContinuationSnapshot(root *os.Root, record continuationProjectionRecord) (turn, error) {
	var snapshot continuationTurnSnapshot
	if !record.External {
		if err := decodeContinuationProjection(record.Turn, &snapshot); err != nil {
			return turn{}, err
		}
	} else {
		file, err := root.Open(continuationBlobPath(record.SessionID, record.Hash))
		if err != nil {
			return turn{}, err
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			return turn{}, err
		}
		if info.Size() != record.Bytes {
			return turn{}, errors.New("session projection blob size mismatch")
		}
		digest := sha256.New()
		reader := io.TeeReader(io.LimitReader(file, record.Bytes), digest)
		decoder := json.NewDecoder(reader)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&snapshot); err != nil {
			return turn{}, fmt.Errorf("decode session projection blob: %w", err)
		}
		var extra json.RawMessage
		if err := decoder.Decode(&extra); err != io.EOF {
			return turn{}, errors.New("session projection blob contains trailing data")
		}
		if hex.EncodeToString(digest.Sum(nil)) != record.Hash {
			return turn{}, errors.New("session projection blob checksum mismatch")
		}
	}
	t := snapshot.restore()
	if t.ID != record.TurnID || t.running() {
		return turn{}, errors.New("session projection is not the expected finished turn")
	}
	return t, nil
}

func decodeContinuationProjectionRecord(raw []byte) (continuationProjectionRecord, error) {
	var record continuationProjectionRecord
	var header struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return record, fmt.Errorf("decode session projection header: %w", err)
	}
	if header.Version != sessionContinuationVersion {
		return record, fmt.Errorf("%w: %d", errContinuationVersion, header.Version)
	}
	err := decodeContinuationProjection(raw, &record)
	return record, err
}

func decodeContinuationProjection(raw []byte, dst any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return fmt.Errorf("decode session projection: %w", err)
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("session projection contains trailing data")
	}
	return nil
}

// JSONL records are bounded because large snapshots use blobs. Unlike ScanLines,
// this does not accept a crash-truncated last line as a committed record.
func continuationProjectionScanner(reader io.Reader) *bufio.Scanner {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64<<10), continuationProjectionLineBytes)
	scanner.Split(func(raw []byte, atEOF bool) (int, []byte, error) {
		if at := bytes.IndexByte(raw, '\n'); at >= 0 {
			return at + 1, raw[:at], nil
		}
		if atEOF && len(raw) != 0 {
			return 0, nil, errContinuationPartial
		}
		return 0, nil, nil
	})
	return scanner
}

func validateContinuationCursor(file *os.File, size int64, sessionID, segmentID string, cursor continuationProjectionCursor) error {
	if cursor.Tail.Consumed == 0 {
		if cursor != (continuationProjectionCursor{}) && cursor != (continuationProjectionCursor{SessionID: sessionID, SegmentID: segmentID}) {
			return errContinuationCursor
		}
		return nil
	}
	if cursor.SessionID != sessionID || cursor.SegmentID != segmentID || cursor.Tail.Consumed < 0 ||
		cursor.Tail.Consumed > size || cursor.Sequence == 0 || tailProbeAt(file, cursor.Tail.Consumed) != cursor.Tail.Probe {
		return errContinuationCursor
	}
	var end [1]byte
	if _, err := file.ReadAt(end[:], cursor.Tail.Consumed-1); err != nil || end[0] != '\n' {
		return errContinuationCursor
	}
	return nil
}
