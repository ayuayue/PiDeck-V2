//go:build !js && !android && !ios

package workbench

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// The runtime caller reserves native input and proves source idleness first,
// then keeps this writer lease until that native process is retired. Importing
// finished disk history alone does not prove there are no native background jobs.
func (st *store) adoptContinuationPi(ctx context.Context, sessionID, segmentID string,
	binding continuationNativeBinding, lease *continuationWriterLease) (m sessionContinuation, source continuationSourceFiles, err error) {
	return st.adoptContinuationPiWithCheck(ctx, sessionID, segmentID, binding, lease, ctx.Err)
}

// check runs with the writer and, at publication, metadata locks held. It must
// not reenter either; a lost reservation must not publish the staged catalog.
func (st *store) adoptContinuationPiWithCheck(ctx context.Context, sessionID, segmentID string,
	binding continuationNativeBinding, lease *continuationWriterLease, check func() error) (sessionContinuation, continuationSourceFiles, error) {
	return st.adoptContinuationPiProjection(ctx, sessionID, segmentID, binding, lease, check, nil, nil)
}

// A retained runtime imports the application's committed display snapshot. The
// strict path still imports and verifies an unchanged native branch.
func (st *store) adoptContinuationPiProjection(ctx context.Context, sessionID, segmentID string,
	binding continuationNativeBinding, lease *continuationWriterLease, check func() error,
	retained *continuationRetainedSource, snapshot []turn) (m sessionContinuation, source continuationSourceFiles, err error) {
	if !validContinuationID(sessionID) || !validContinuationID(segmentID) || lease == nil || check == nil {
		return m, source, errors.New("pi conversion requires valid logical identities and a writer lease")
	}
	lease.mu.Lock()
	defer lease.mu.Unlock()
	if err := lease.validateBindings(st, sessionID, []continuationNativeBinding{binding}); err != nil {
		return m, source, err
	}
	if err := check(); err != nil {
		return m, source, err
	}
	var turns []turn
	var native continuationNativeFile
	if retained == nil {
		turns, native, err = readContinuationPiHistory(ctx, binding)
	} else if retained.sessionID != sessionID || retained.segmentID != segmentID || retained.binding != binding || snapshot == nil {
		err = errContinuationConflict
	} else {
		err = checkRetainedPiHeader(binding)
		turns = snapshot
	}
	if err != nil {
		return m, source, err
	}
	m = sessionContinuation{Version: sessionContinuationVersion, SessionID: sessionID, Workspace: binding.Cwd,
		ActiveSegmentID: segmentID, Segments: []continuationSegment{{ID: segmentID, Binding: binding}}}
	if binding.NativeSessionID != sessionID {
		m.Segments[0].Aliases = []string{binding.NativeSessionID}
	}
	if len(turns) > 0 {
		m.Segments[0].FirstTurn = turns[0].ID
		m.Segments[0].LastTurn = turns[len(turns)-1].ID
		for _, t := range turns {
			if t.Model != "" {
				m.Segments[0].Model = t.Model
			}
		}
	}
	if err := m.validate(); err != nil {
		return m, source, err
	}
	st.continuationMu.Lock()
	defer st.continuationMu.Unlock()
	metadata, err := st.lockContinuationMetadata(ctx, sessionID)
	if err != nil {
		return m, source, err
	}
	defer metadata.Close()
	manifests, failures := st.readSessionContinuationEntries()
	if len(failures) != 0 {
		return m, source, errors.New("cannot convert while the continuation catalog has unreadable identities")
	}
	for _, existing := range manifests {
		if existing.SessionID == sessionID {
			return m, source, errContinuationConflict
		}
	}
	claims := continuationClaimErrors(append(manifests, m))
	if err := claims[sessionID]; err != nil {
		return m, source, err
	}
	data, err := os.OpenRoot(st.dir)
	if err != nil {
		return m, source, err
	}
	defer data.Close()
	if err := data.MkdirAll("session-continuations", 0o700); err != nil {
		return m, source, err
	}
	destination := filepath.Join("session-continuations", sessionID)
	if _, err := data.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
		return m, source, errors.New("pi conversion destination already exists or cannot be inspected")
	}
	// Keep incomplete work outside the startup catalog. One directory rename
	// publishes the complete manifest, journal and blobs together.
	if err := data.MkdirAll("session-continuation-staging", 0o700); err != nil {
		return m, source, err
	}
	stageName := filepath.Join("session-continuation-staging", rand.Text())
	if err := data.Mkdir(stageName, 0o700); err != nil {
		return m, source, err
	}
	defer data.RemoveAll(stageName) // Only the scratch directory created above.
	stage, err := data.OpenRoot(stageName)
	if err != nil {
		return m, source, err
	}
	defer stage.Close()
	index := &store{}
	for _, t := range turns {
		if err := ctx.Err(); err != nil {
			return m, source, err
		}
		raw, record, err := continuationTurnRecord(sessionID, segmentID, t)
		if err != nil {
			return m, source, err
		}
		if _, err := index.appendContinuationRecord(stage, sessionID, segmentID, raw, record); err != nil {
			return m, source, err
		}
	}
	m, err = saveContinuationManifest(stage, m)
	if err != nil {
		return m, source, err
	}
	source = continuationSourceFiles{sessionID: sessionID, revision: m.Revision,
		segments: append([]continuationSegment(nil), m.Segments...), retained: retained}
	if retained == nil {
		source.files = []continuationNativeFile{native}
	}
	if err := source.check(ctx, m); err != nil {
		return m, source, err
	}
	if err := stage.Close(); err != nil {
		return m, source, err
	}
	if err := check(); err != nil {
		return m, source, err
	}
	if err := source.check(ctx, m); err != nil {
		return m, source, err
	}
	if retained != nil {
		if err := checkRetainedPiHeader(binding); err != nil {
			return m, source, err
		}
	}
	if err := data.Rename(filepath.Join(stageName, sessionID), destination); err != nil {
		return m, source, fmt.Errorf("publish pi conversion: %w", err)
	}
	st.forgetContinuationProjection(sessionID, segmentID)
	return m, source, nil
}
