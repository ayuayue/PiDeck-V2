//go:build !js && !android && !ios

package workbench

import "github.com/nsgo-dev/nsgo/core"

// sessionTurns keeps the signal's notification semantics and owns the remote
// read projection. No root computation or global cache retains that projection.
// All access, including snapshot capture, belongs to the UI goroutine.
type sessionTurns struct {
	signal *core.Signal[[]turn]
	remote *remoteTranscriptSnapshot
}

func newSessionTurns(cx *core.Scope, turns []turn) *sessionTurns {
	return &sessionTurns{signal: core.NewSignalFunc(cx, turns, nil)}
}

func (s *sessionTurns) Get() []turn          { return s.signal.Get() }
func (s *sessionTurns) GetUntracked() []turn { return s.signal.GetUntracked() }

func (s *sessionTurns) Set(turns []turn) {
	s.Update(func([]turn) []turn { return turns })
}

func (s *sessionTurns) Update(fn func([]turn) []turn) {
	s.signal.Update(func(turns []turn) []turn {
		// Invalidate before fn can edit the existing backing arrays, and
		// before signal subscribers can run during Set's flush.
		s.remote = nil
		return fn(turns)
	})
}

func (s *sessionTurns) remoteSnapshot(before int) remoteTranscriptSnapshot {
	turns := s.GetUntracked()
	if s.remote == nil {
		snapshot := snapshotRemoteHistory(turns)
		s.remote = &snapshot
	}
	snapshot := *s.remote
	start, end := remotePageRange(turns, before)
	snapshot.start = start
	snapshot.page = cloneTranscriptTurns(turns[start:end])
	return snapshot
}
