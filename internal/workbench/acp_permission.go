//go:build !js && !android && !ios

package workbench

import (
	"fmt"
	"time"

	"example.com/pideck/internal/apptext"
)

// askACPPermission waits on the reader goroutine. Resolve the process owner
// when its dialog reaches the graph, including callbacks queued at handoff.
func (a *app) askACPPermission(s *session, generation uint64, req acpPermission) string {
	if len(req.Options) == 0 {
		return ""
	}
	key := req.Title
	if key == "" {
		key = req.ToolID
	}
	if decision := s.acpPermissionFor(key); decision != "" {
		if id := acpDecisionOption(req, decision); id != "" {
			return id
		}
	}
	type permissionAnswer struct {
		name  string
		owner *session
	}
	answer := make(chan permissionAnswer, 1)
	ask := acpPermissionAsk(req, fmt.Sprintf("acp-%d-%d", generation, req.ID),
		firstNonEmpty(req.Title, apptext.T("工具调用")))
	a.cx.Post(func() {
		owner, current := continuationACPOwner(s, generation)
		ask.ACPReply = func(name string) {
			select {
			case answer <- permissionAnswer{name, owner}:
			default:
			}
		}
		if owner == nil || owner.deleting || a.byID[owner.ID] != owner || owner.acpGeneration != current ||
			owner.acpTurnID == "" || (req.SessionID != "" && req.SessionID != owner.acpSID) {
			ask.ACPReply("")
			return
		}
		ask.Title = apptext.T("工具权限：%s", acpPermissionName(owner, req))
		a.enqueueAsk(owner, ask)
	})
	defer a.cx.Post(func() {
		if owner, _ := continuationACPOwner(s, generation); owner != nil {
			a.dropAsk(owner, ask)
		}
	})
	timer := time.NewTimer(2 * time.Minute)
	defer timer.Stop()
	select {
	case reply := <-answer:
		if o, ok := acpPermissionReplyOption(req, reply.name); ok && reply.owner != nil {
			if decision := acpOptionDecision(o.Kind); decision != "" {
				reply.owner.acpRememberPermission(key, decision)
				a.cx.Post(func() { a.saveACPArchive(reply.owner) })
			}
			return o.ID
		}
		return ""
	case <-timer.C:
		return ""
	case <-req.Done:
		return ""
	}
}
