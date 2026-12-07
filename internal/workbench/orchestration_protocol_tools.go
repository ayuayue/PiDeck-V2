//go:build !js && !android && !ios

package workbench

import "github.com/nsgo-dev/nsgo/core"

// Protocol facts outlive the UI's synthetic tool statuses at turn completion.
// This graph-owned ledger is local to one delegated execution, never an archive.
type delegationProtocolTools struct {
	completed map[string]bool
	unknown   bool
}

func (a *app) protocolTools(s *session) *core.Signal[delegationProtocolTools] {
	if s.orchestrationID == "" {
		return nil
	}
	if s.orchestrationTools == nil {
		s.orchestrationTools = core.NewSignalFunc(a.cx, delegationProtocolTools{}, nil)
	}
	return s.orchestrationTools
}

func (a *app) observeDelegationTool(s *session, u acpUpdate) {
	if u.SessionID == "" || u.SessionID != s.acpSID || (u.Kind != "tool_call" && u.Kind != "tool_call_update") {
		return
	}
	signal := a.protocolTools(s)
	if signal == nil {
		return
	}
	previous := signal.GetUntracked()
	_, known := previous.completed[u.ToolID]
	// Once the main turn ended, only receipts for already observed IDs count.
	if s.acpTurnID == "" && !known {
		return
	}
	next := delegationProtocolTools{completed: make(map[string]bool, len(previous.completed)+1), unknown: previous.unknown}
	for id, completed := range previous.completed {
		next.completed[id] = completed
	}
	if u.ToolID == "" || (!known && len(next.completed) >= 1024) {
		next.unknown = true
	} else {
		// Terminal receipts are monotonic; a duplicated start cannot reopen one.
		terminal := u.Status == "completed" || u.Status == "success" || u.Status == "failed" || u.Status == "error" || u.Status == "cancelled"
		next.completed[u.ToolID] = next.completed[u.ToolID] || terminal
	}
	signal.Set(next)
}

func (s *session) delegationToolsPending() bool {
	signal := s.orchestrationTools
	if signal == nil {
		return false
	}
	state := signal.Get()
	if state.unknown {
		return true
	}
	for _, completed := range state.completed {
		if !completed {
			return true
		}
	}
	return false
}
