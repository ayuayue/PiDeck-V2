//go:build !js && !android && !ios

package workbench

import (
	"slices"

	"github.com/nsgo-dev/nsgo/core"
)

// sessionTurns keeps the signal's notification semantics and owns the remote
// read projection. No root computation or global cache retains that projection.
// All access, including snapshot capture, belongs to the UI goroutine.
type sessionTurns struct {
	signal          *core.Signal[[]turn]
	remote          *remoteTranscriptSnapshot
	remoteTailDirty bool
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
		s.remoteTailDirty = false
		return fn(turns)
	})
}

// Append preserves the immutable prefix and defers suffix capture until read.
func (s *sessionTurns) Append(next turn) {
	s.signal.Update(func(turns []turn) []turn {
		previous := s.remote
		s.remote = nil
		turns = append(turns, next)
		s.remote = previous
		return turns
	})
}

// UpdateTurn edits the last matching ID. Only a same-ID final turn can keep
// the historical projection; it is recaptured with any pending appended suffix
// without changing the immutable prefix or its existing source positions.
func (s *sessionTurns) UpdateTurn(id string, fn func(*turn)) {
	s.signal.Update(func(turns []turn) []turn {
		previous, tailDirty := s.remote, s.remoteTailDirty
		s.remote, s.remoteTailDirty = nil, false
		for i := len(turns) - 1; i >= 0; i-- {
			if turns[i].ID != id {
				continue
			}
			fn(&turns[i])
			if previous != nil && i == len(turns)-1 && turns[i].ID == id {
				// Coalesce writes until the next remote read. The old compact
				// sequence remains immutable for requests already using it.
				s.remote, s.remoteTailDirty = previous, true
			}
			return turns
		}
		// No callback ran, so the old projection is still current. The
		// underlying signal still publishes the same notification as Update.
		s.remote, s.remoteTailDirty = previous, tailDirty
		return turns
	})
}

func (s *sessionTurns) remoteSnapshot(before int) remoteTranscriptSnapshot {
	turns := s.GetUntracked()
	if s.remote == nil {
		snapshot := snapshotRemoteHistory(turns)
		s.remote = &snapshot
	} else if s.remote.turnCount < len(turns) {
		snapshot := appendRemoteHistory(*s.remote, turns, s.remoteTailDirty)
		s.remote = &snapshot
	} else if s.remoteTailDirty {
		snapshot := *s.remote
		snapshot.delegation = slices.Clone(snapshot.delegation)
		tail := snapshotRemoteHistory(turns[len(turns)-1:])
		snapshot.delegation[len(snapshot.delegation)-1] = tail.delegation[0]
		s.remote = &snapshot
	}
	s.remoteTailDirty = false
	snapshot := *s.remote
	start, end := remotePageRange(turns, before)
	snapshot.start = start
	snapshot.page = cloneTranscriptTurns(turns[start:end])
	return snapshot
}
