//go:build !js && !android && !ios

package workbench

// The app's state and the actions the screen calls. Signals hold what the
// views read; pi's events are folded in here, on the UI thread.

import (
	"encoding/json"
	"time"
)

// onPiEvent folds one stdout record; deltas coalesce, everything else posts.
func (a *app) onPiEvent(s *session, ev piEvent) {
	a.onPiEventGeneration(s, s.piGeneration.Load(), ev)
}

func (a *app) onPiEventGeneration(s *session, generation uint64, ev piEvent) {
	if ev.arrived.IsZero() {
		ev.arrived = a.cx.Now()
	}
	if ev.Type == "message_update" {
		a.onDeltaGeneration(s, generation, ev)
		return
	}
	prepareToolPreviews(&ev)
	if ev.Type == "message_end" {
		var msg piMessage
		if json.Unmarshal(ev.Message, &msg) == nil && msg.Role == "toolResult" {
			run := toolRunFromResult(msg)
			ev.finishedTool = &run
			ev.Message = nil
		}
	}
	a.cx.Post(func() {
		owner, _ := continuationPiOwner(s, generation)
		if owner != nil && !owner.deleting && a.byID[owner.ID] == owner {
			a.applyEvent(owner, ev)
		}
	})
}

// onDelta buffers streaming text so the UI redraws at most ~25 times a
// second, however fast the provider talks.
func (a *app) onDelta(s *session, ev piEvent) {
	a.onDeltaGeneration(s, s.piGeneration.Load(), ev)
}

func (a *app) onDeltaGeneration(s *session, generation uint64, ev piEvent) {
	e := ev.AssistantMessageEvent
	if e == nil && ev.Usage == nil {
		return
	}
	arrived := eventArrival(ev, a.cx.Now())
	// Post timing in the same FIFO as message_start/message_end. No signal
	// changes here: flushStream publishes it at the existing flush cadence.
	a.cx.Post(func() {
		owner, _ := continuationPiOwner(s, generation)
		if owner != nil && !owner.deleting && a.byID[owner.ID] == owner {
			a.observeReplyDelta(owner, ev, arrived)
		}
	})
	a.bufferDeltaGeneration(s, generation, ev)
}

func (a *app) bufferDeltaGeneration(s *session, generation uint64, ev piEvent) {
	e := ev.AssistantMessageEvent
	kind, delta := "", ""
	if e != nil {
		kind, delta = e.Type, e.Delta
	}
	switch kind {
	case "text_delta", "thinking_delta":
		if delta == "" && ev.Usage == nil {
			return
		}
		s.mu.Lock()
		if s.piGeneration.Load() != generation {
			s.mu.Unlock()
			a.postContinuationDelta(s, generation, ev)
			return
		}
		if e.Type == "text_delta" {
			s.liveText.WriteString(e.Delta)
		} else {
			s.liveThink.WriteString(e.Delta)
		}
		due := !s.flushDue
		s.flushDue = true
		s.mu.Unlock()
		if due {
			a.postContinuationFlush(s, generation, true)
		}
	case "text_end", "thinking_end":
		s.mu.Lock()
		if s.piGeneration.Load() != generation {
			s.mu.Unlock()
			a.postContinuationDelta(s, generation, ev)
			return
		}
		s.liveText.Reset()
		s.liveThink.Reset()
		if e.Type == "text_end" {
			s.shownText.Reset()
			s.shownText.WriteString(e.Content)
		} else {
			s.shownThink.Reset()
			s.shownThink.WriteString(e.Content)
		}
		s.mu.Unlock()
		a.postContinuationFlush(s, generation, false)
	default:
		// Tool arguments can be the entire output of a model request.
		if kind == "toolcall_delta" || ev.Usage != nil {
			s.mu.Lock()
			if s.piGeneration.Load() != generation {
				s.mu.Unlock()
				a.postContinuationDelta(s, generation, ev)
				return
			}
			due := !s.flushDue
			s.flushDue = true
			s.mu.Unlock()
			if due {
				a.postContinuationFlush(s, generation, true)
			}
		}
	}
}

func (a *app) scheduleFlush(s *session) {
	generation := s.piGeneration.Load()
	a.cx.AfterFunc(40*time.Millisecond, func() {
		owner, _ := continuationPiOwner(s, generation)
		if owner != nil && !owner.deleting && a.byID[owner.ID] == owner {
			a.flushStream(owner)
		}
	})
}

// showReset clears what the stream showed; the caller holds s.mu.
func (s *session) showReset() {
	s.shownText.Reset()
	s.shownThink.Reset()
}

// flushStream publishes the buffered stream to its signals: deltas are
// appended to the shown text and the buffers taken, so a long answer stays
// linear in its size.
func (a *app) flushStream(s *session) {
	s.mu.Lock()
	s.shownText.WriteString(s.liveText.String())
	s.shownThink.WriteString(s.liveThink.String())
	s.liveText.Reset()
	s.liveThink.Reset()
	text, think := s.shownText.String(), s.shownThink.String()
	s.flushDue = false
	s.mu.Unlock()
	if text != "" || s.streamText.GetUntracked() != "" {
		s.streamText.Set(text)
	}
	a.publishReplyPerf(s)
	if think != "" || s.streamThinking.GetUntracked() != "" {
		s.streamThinking.Set(think)
	}
}
