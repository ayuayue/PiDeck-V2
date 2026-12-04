//go:build !js && !android && !ios

package workbench

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

const (
	continuationInlineBytes         = 256 << 10
	continuationProjectionLineBytes = continuationInlineBytes + 4096
	continuationPageTurns           = 128
)

var errContinuationCursor = errors.New("session projection cursor no longer matches its source")

// A cursor addresses a committed newline, not a turn number in another segment.
// The probe detects a truncated/replaced prefix before a page is read.
type continuationProjectionCursor struct {
	SessionID string
	SegmentID string
	Sequence  uint64
	Tail      parsedTail
}

type continuationProjectionPage struct {
	Turns []turn
	Next  continuationProjectionCursor
	More  bool
}

// Large snapshots live in content-addressed files; the journal stays pageable.
// Hash covers the exact serialized display snapshot, including source details.
type continuationProjectionRecord struct {
	Version   int             `json:"version"`
	SessionID string          `json:"sessionId"`
	SegmentID string          `json:"segmentId"`
	Sequence  uint64          `json:"sequence"`
	TurnID    string          `json:"turnId"`
	Hash      string          `json:"hash"`
	Bytes     int64           `json:"bytes"`
	External  bool            `json:"external,omitempty"`
	Turn      json.RawMessage `json:"turn,omitempty"`
}

// Keep native correlation and historical tool views without changing turn's
// existing JSON contract. Live approval callbacks and preparing state stay out.
type continuationTurnSnapshot struct {
	turn
	SourceEntryID string                     `json:"sourceEntryId,omitempty"`
	SourcePrompt  string                     `json:"sourcePrompt,omitempty"`
	Steps         []continuationStepSnapshot `json:"Steps"`
}

type continuationStepSnapshot struct {
	turnStep
	Tools []continuationToolSnapshot `json:"Tools"`
}

type continuationToolSnapshot struct {
	toolRun
	Ask        *askToolResult             `json:"Ask,omitempty"`
	FilePaths  []string                   `json:"filePaths,omitempty"`
	NestedRuns []continuationToolSnapshot `json:"NestedRuns,omitempty"`
}

func snapshotContinuationTurn(t turn) continuationTurnSnapshot {
	snapshot := continuationTurnSnapshot{turn: t, SourceEntryID: t.sourceEntryID, SourcePrompt: t.sourcePrompt}
	for _, step := range t.Steps {
		snapshot.Steps = append(snapshot.Steps, continuationStepSnapshot{turnStep: step, Tools: snapshotContinuationTools(step.Tools)})
	}
	return snapshot
}

func snapshotContinuationTools(tools []toolRun) []continuationToolSnapshot {
	var snapshots []continuationToolSnapshot
	for _, tool := range tools {
		snapshots = append(snapshots, continuationToolSnapshot{toolRun: tool, Ask: tool.Ask,
			FilePaths: tool.filePaths, NestedRuns: snapshotContinuationTools(tool.NestedRuns)})
	}
	return snapshots
}

func (snapshot continuationTurnSnapshot) restore() turn {
	t := snapshot.turn
	t.Steps = nil
	t.sourceEntryID, t.sourcePrompt = snapshot.SourceEntryID, snapshot.SourcePrompt
	for _, step := range snapshot.Steps {
		restored := step.turnStep
		restored.Tools = restoreContinuationTools(step.Tools)
		t.Steps = append(t.Steps, restored)
	}
	return t
}

func restoreContinuationTools(snapshots []continuationToolSnapshot) []toolRun {
	var tools []toolRun
	for _, snapshot := range snapshots {
		tool := snapshot.toolRun
		tool.Ask, tool.filePaths = snapshot.Ask, snapshot.FilePaths
		tool.NestedRuns = restoreContinuationTools(snapshot.NestedRuns)
		tools = append(tools, tool)
	}
	return tools
}

func (record continuationProjectionRecord) validate(sessionID, segmentID string, sequence uint64) error {
	if record.Version != sessionContinuationVersion {
		return fmt.Errorf("%w: %d", errContinuationVersion, record.Version)
	}
	if record.SessionID != sessionID || record.SegmentID != segmentID || record.Sequence != sequence || record.TurnID == "" {
		return errors.New("session projection identity or sequence mismatch")
	}
	hash, err := hex.DecodeString(record.Hash)
	if err != nil || len(hash) != sha256.Size || record.Hash != hex.EncodeToString(hash) || record.Bytes <= 0 {
		return errors.New("invalid session projection content reference")
	}
	if record.External {
		if len(record.Turn) != 0 {
			return errors.New("session projection has both inline and external content")
		}
	} else if len(record.Turn) > continuationInlineBytes || int64(len(record.Turn)) != record.Bytes || continuationContentHash(record.Turn) != record.Hash {
		return errors.New("session projection content checksum mismatch")
	}
	return nil
}

func continuationContentHash(raw []byte) string {
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:])
}
