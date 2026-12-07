//go:build !js && !android && !ios

package workbench

import (
	"bufio"
	"context"
	"errors"
	"os"
	"slices"
	"sync/atomic"
)

// Retention permits a fresh, independent target, never a restart or another
// writer for the source native session. Its owner keeps the source process,
// callbacks and writer lease alive; it makes no claim about extension idleness.
type continuationRetainedSource struct {
	sessionID  string
	segmentID  string
	generation uint64
	binding    continuationNativeBinding
	retired    atomic.Bool
}

// Only the immutable session header is required here: the retained source may
// append after the application's display snapshot has been captured.
func checkRetainedPiHeader(binding continuationNativeBinding) error {
	file, err := os.Open(binding.NativePath)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errContinuationConflict
	}
	header, ok, err := readPiTransferHeader(bufio.NewReader(file))
	if err != nil {
		return err
	}
	if !ok || header.ID != binding.NativeSessionID || !samePath(header.Cwd, binding.Cwd) {
		return errContinuationConflict
	}
	return nil
}

func (source *continuationRetainedSource) check(generation uint64) error {
	if source == nil || source.retired.Load() || source.generation != generation ||
		!validContinuationID(source.sessionID) || !validContinuationID(source.segmentID) ||
		source.binding.NativeSessionID == "" || source.binding.Target != "" {
		return errContinuationSourceBusy
	}
	return nil
}

func (source *continuationRetainedSource) inspect(ctx context.Context) (continuationSourceState, error) {
	if err := ctx.Err(); err != nil {
		return continuationSourceState{}, err
	}
	if err := source.check(source.generation); err != nil {
		return continuationSourceState{}, err
	}
	return continuationSourceState{Generation: source.generation, Loaded: true, retained: source}, nil
}

// This path hands over a bounded, attributed snapshot of committed display
// history. Later source output remains with its original runtime and segment;
// it neither changes the frozen request nor requires the source to stop.
func (st *store) prepareRetainedContinuation(ctx context.Context, revision uint64, draft continuationHandoff,
	lease *continuationWriterLease, source *continuationRetainedSource, budget continuationContextBudget,
) (c continuationSwitch, observed continuationSourceFiles, err error) {
	if lease == nil || source == nil || draft.SessionID != source.sessionID ||
		draft.SourceSegmentID != source.segmentID || draft.Generation != source.generation ||
		draft.Target.Target != "" || (draft.Target.Driver != "pi" && draft.Target.Driver != codexNativeID) {
		return c, observed, errors.New("retained continuation requires an owned source and an independent local target")
	}
	if err := source.check(draft.Generation); err != nil {
		return c, observed, err
	}
	draft.Request.Images = slices.Clone(draft.Request.Images)
	for i := range draft.Request.Images {
		draft.Request.Images[i].Data = slices.Clone(draft.Request.Images[i].Data)
	}
	m, err := st.readSessionContinuation(draft.SessionID)
	if err != nil {
		return c, observed, err
	}
	if m.Revision != revision || m.ActiveSegmentID != source.segmentID || m.PendingHandoffID != "" {
		return c, observed, errContinuationConflict
	}
	i := slices.IndexFunc(m.Segments, func(segment continuationSegment) bool { return segment.ID == source.segmentID })
	if i < 0 || m.Segments[i].Binding != source.binding {
		return c, observed, errContinuationConflict
	}
	observed = continuationSourceFiles{sessionID: m.SessionID, revision: m.Revision,
		segments: slices.Clone(m.Segments), retained: source}
	h, err := st.buildSessionHandoff(ctx, m.SessionID, m.Revision, draft, budget)
	if err != nil {
		return c, observed, err
	}
	lease.mu.Lock()
	defer lease.mu.Unlock()
	check := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := lease.validateBindings(st, m.SessionID, []continuationNativeBinding{source.binding}); err != nil {
			return err
		}
		return observed.check(ctx, m)
	}
	c, err = st.prepareContinuationSwitchWithCheck(ctx, m.Revision, h, check)
	if err == nil {
		lease.unstarted = c.token()
	}
	return c, observed, err
}
