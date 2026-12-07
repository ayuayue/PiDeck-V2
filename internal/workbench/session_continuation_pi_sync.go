//go:build !js && !android && !ios

package workbench

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
)

// Like adoption, synchronization does not prove native idleness. The runtime
// owner must reserve input and retain the writer lease through process retirement.
// Completed rows are immutable: a changed branch requires explicit reconciliation,
// never a journal rewrite. A failed append can leave a verified durable prefix;
// retry validates that prefix before continuing and publishing the manifest.
func (st *store) syncContinuationPi(ctx context.Context, sessionID string, revision uint64,
	lease *continuationWriterLease) (m sessionContinuation, source continuationSourceFiles, err error) {
	if !validContinuationID(sessionID) || revision == 0 || lease == nil {
		return m, source, errors.New("pi synchronization requires a logical identity, revision and writer lease")
	}
	if err := ctx.Err(); err != nil {
		return m, source, err
	}
	lease.mu.Lock()
	defer lease.mu.Unlock()
	st.continuationMu.Lock()
	defer st.continuationMu.Unlock()
	metadata, err := st.lockContinuationMetadata(ctx, sessionID)
	if err != nil {
		return m, source, err
	}
	defer metadata.Close()
	root, err := st.continuationRoot(false)
	if err != nil {
		return m, source, err
	}
	defer root.Close()
	m, err = readContinuationManifest(root, sessionID)
	if err != nil {
		return m, source, err
	}
	if m.Revision != revision || m.PendingHandoffID != "" {
		return m, source, errContinuationConflict
	}
	i := slices.IndexFunc(m.Segments, func(segment continuationSegment) bool { return segment.ID == m.ActiveSegmentID })
	segment := m.Segments[i] // The stored manifest validates the active ID.
	if segment.Binding.Driver != "pi" {
		return m, source, errors.New("pi synchronization requires an active pi segment")
	}
	if err := lease.validateBindings(st, sessionID, []continuationNativeBinding{segment.Binding}); err != nil {
		return m, source, err
	}
	observed, err := captureContinuationSource(ctx, m, root)
	if err != nil {
		return m, source, err
	}
	turns, _, err := readContinuationPiHistory(ctx, segment.Binding)
	if err != nil {
		return m, source, err
	}
	if segment.HandoffID != "" {
		h, err := readContinuationHandoff(root, sessionID, segment.HandoffID)
		if err != nil {
			return m, source, err
		}
		if h.TargetSegmentID != segment.ID || h.Phase != continuationCompleted {
			return m, source, errContinuationConflict
		}
		turns, err = continuationPiHandoffTurns(h, turns)
		if err != nil {
			return m, source, err
		}
	}
	count, err := continuationJournalPrefix(ctx, root, sessionID, segment, turns)
	if err != nil {
		return m, source, err
	}
	if err := observed.checkWithRoot(ctx, m, root); err != nil {
		return m, source, err
	}
	for _, t := range turns[count:] {
		if err := ctx.Err(); err != nil {
			return m, source, err
		}
		raw, record, err := continuationTurnRecord(sessionID, segment.ID, t)
		if err != nil {
			return m, source, err
		}
		if _, err := st.appendContinuationRecord(root, sessionID, segment.ID, raw, record); err != nil {
			return m, source, err
		}
	}
	// A changing external CLI is not covered by our lease. Never publish this
	// observation as a usable source if it changed while snapshots were saved.
	if err := observed.checkWithRoot(ctx, m, root); err != nil {
		return m, source, err
	}
	next := segment
	if len(turns) > 0 {
		next.FirstTurn, next.LastTurn = turns[0].ID, turns[len(turns)-1].ID
		for _, t := range turns {
			if t.Model != "" {
				next.Model = t.Model
			}
		}
	}
	if count != len(turns) || next.FirstTurn != segment.FirstTurn || next.LastTurn != segment.LastTurn || next.Model != segment.Model {
		updated := m
		updated.Segments = slices.Clone(m.Segments)
		updated.Segments[i] = next
		updated, err = saveContinuationManifest(root, updated)
		if err != nil {
			return m, source, err
		}
		m = updated
	}
	observed.revision = m.Revision
	observed.segments = append([]continuationSegment(nil), m.Segments...)
	return m, observed, nil
}

// The caller holds the metadata lock. Verify every existing envelope and blob,
// not just the append index, before any new rows may be written. Missing saved
// data, an inserted note, a rewritten reply or a different branch all fail closed.
func continuationJournalPrefix(ctx context.Context, root *os.Root, sessionID string,
	segment continuationSegment, native []turn) (int, error) {
	file, err := root.Open(continuationProjectionPath(sessionID, segment.ID))
	if errors.Is(err, os.ErrNotExist) && segment.FirstTurn == "" && segment.LastTurn == "" {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer file.Close()
	scanner := continuationProjectionScanner(file)
	count := 0
	lastFound := segment.LastTurn == ""
	seen := map[string]bool{}
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		record, err := decodeContinuationProjectionRecord(scanner.Bytes())
		if err != nil {
			return 0, err
		}
		if err := record.validate(sessionID, segment.ID, uint64(count)+1); err != nil {
			return 0, err
		}
		if seen[record.TurnID] || count >= len(native) || record.TurnID != native[count].ID {
			return 0, fmt.Errorf("%w: journal is not a prefix of the native display history", errContinuationConflict)
		}
		if _, err := readContinuationSnapshot(root, record); err != nil {
			return 0, err
		}
		_, expected, err := continuationTurnRecord(sessionID, segment.ID, native[count])
		if err != nil {
			return 0, err
		}
		if expected.Hash != record.Hash || expected.Bytes != record.Bytes {
			return 0, fmt.Errorf("%w: committed display content changed", errContinuationConflict)
		}
		seen[record.TurnID] = true
		lastFound = lastFound || record.TurnID == segment.LastTurn
		count++
	}
	if err := scanner.Err(); err != nil {
		return 0, err
	}
	if (segment.FirstTurn == "") != (segment.LastTurn == "") || !lastFound ||
		(segment.FirstTurn != "" && (count == 0 || segment.FirstTurn != native[0].ID)) {
		return 0, errors.New("journal does not cover the committed manifest references")
	}
	return count, nil
}
