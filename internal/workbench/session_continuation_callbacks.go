//go:build !js && !android && !ios

package workbench

// Routes are installed on the graph before advancing a logical chat's native
// generation. Already-posted callbacks keep their original process owner; a
// later close of that owner still invalidates them normally.
type continuationRuntimeOwner struct {
	session    *session
	generation uint64
}

func continuationPiOwner(s *session, generation uint64) (*session, uint64) {
	if s.piGeneration.Load() == generation {
		return s, generation
	}
	route, ok := s.continuationPiOwners[generation]
	if !ok || route.session.piGeneration.Load() != route.generation {
		return nil, 0
	}
	return route.session, route.generation
}

func continuationACPOwner(s *session, generation uint64) (*session, uint64) {
	if s.acpGeneration == generation {
		return s, generation
	}
	route, ok := s.continuationACPOwners[generation]
	if !ok || route.session.acpGeneration != route.generation {
		return nil, 0
	}
	return route.session, route.generation
}

func (a *app) postContinuationDelta(s *session, generation uint64, ev piEvent) {
	a.cx.Post(func() {
		owner, current := continuationPiOwner(s, generation)
		if owner != nil && !owner.deleting && a.byID[owner.ID] == owner {
			a.bufferDeltaGeneration(owner, current, ev)
		}
	})
}

func (a *app) postContinuationFlush(s *session, generation uint64, schedule bool) {
	a.cx.Post(func() {
		owner, _ := continuationPiOwner(s, generation)
		if owner == nil || owner.deleting || a.byID[owner.ID] != owner {
			return
		}
		if schedule {
			a.scheduleFlush(owner)
		} else {
			a.flushStream(owner)
		}
	})
}
