//go:build !js && !android && !ios

package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"time"

	"example.com/pideck/internal/orchestration"
	"example.com/pideck/internal/remotewire"
)

const remoteWorkflowPageBytes = 256 << 10

func (h *remoteHost) registerWorkflowReadRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/workflows/snapshot", h.handleWorkflowSnapshot)
	mux.HandleFunc("/api/workflows/events", h.handleWorkflowEvents)
}

// trustedWorkflowReadEngine binds a remote bearer request to an explicitly
// selected, currently trusted local project before querying the stored run.
func (h *remoteHost) trustedWorkflowReadEngine(ctx context.Context, project string) (*orchestration.Engine, error) {
	if !filepath.IsAbs(project) || filepath.Clean(project) != project {
		return nil, errors.New("workflow project must be an absolute clean path")
	}
	trusted := false
	if !h.app.withUIContext(ctx, func() {
		ws := h.app.workspaceOf(project)
		trusted = ws != nil && ws.Path == project && localWorkflowProject(ws) && h.app.projectTrusted(ws)
	}) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, errors.New("workflow project trust could not be verified")
	}
	if !trusted {
		return nil, errors.New("workflow project is not trusted")
	}
	engine, _, err := h.app.orchestration.open()
	if err != nil {
		return nil, err
	}
	return engine, nil
}

func (h *remoteHost) handleWorkflowSnapshot(w http.ResponseWriter, r *http.Request) {
	if r.Context().Err() != nil {
		return
	}
	if r.Method != http.MethodGet {
		writeWorkflowReadJSON(w, r.Context(), http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	project, id, err := workflowReadQuery(r.URL.RawQuery)
	if err != nil {
		writeWorkflowReadJSON(w, r.Context(), http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	engine, err := h.trustedWorkflowReadEngine(ctx, project)
	if err != nil {
		writeWorkflowReadError(w, ctx, err)
		return
	}
	snapshot, err := engine.WorkflowSnapshot(ctx, desktopWorkflowOwner, project, id)
	if err != nil {
		writeWorkflowReadError(w, ctx, err)
		return
	}
	out := workflowSnapshotWire(snapshot)
	writeWorkflowReadJSON(w, ctx, http.StatusOK, out)
}

func (h *remoteHost) handleWorkflowEvents(w http.ResponseWriter, r *http.Request) {
	if r.Context().Err() != nil {
		return
	}
	if r.Method != http.MethodGet {
		writeWorkflowReadJSON(w, r.Context(), http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	project, id, err := workflowReadQuery(r.URL.RawQuery)
	if err != nil {
		writeWorkflowReadJSON(w, r.Context(), http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if len(raw) > 3 {
			writeWorkflowReadJSON(w, r.Context(), http.StatusBadRequest, map[string]string{"error": "workflow event limit must be between 1 and 200"})
			return
		}
		limit, err = strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 200 {
			writeWorkflowReadJSON(w, r.Context(), http.StatusBadRequest, map[string]string{"error": "workflow event limit must be between 1 and 200"})
			return
		}
	}
	cursor := r.URL.Query().Get("cursor")
	if len(cursor) > 2048 {
		writeWorkflowReadJSON(w, r.Context(), http.StatusBadRequest, map[string]string{"error": "workflow event cursor exceeds limit"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	engine, err := h.trustedWorkflowReadEngine(ctx, project)
	if err != nil {
		writeWorkflowReadError(w, ctx, err)
		return
	}
	page, err := engine.WorkflowEventsSince(ctx, desktopWorkflowOwner, project, id, cursor, limit)
	if err != nil {
		writeWorkflowReadError(w, ctx, err)
		return
	}
	writeWorkflowReadJSON(w, ctx, http.StatusOK, workflowEventsWire(page))
}

func workflowReadQuery(raw string) (string, string, error) {
	query, err := url.ParseQuery(raw)
	if err != nil {
		return "", "", errors.New("invalid workflow query encoding")
	}
	project, id := query.Get("project"), query.Get("id")
	if project == "" || id == "" {
		return "", "", errors.New("workflow project and ID are required")
	}
	for key, values := range query {
		switch key {
		case "project", "id", "cursor", "limit":

			if len(values) != 1 {
				return "", "", errors.New("duplicate workflow query parameter")
			}
		default:
			return "", "", errors.New("unknown workflow query parameter")
		}
	}
	if len(project) > 4096 || len(id) > 128 {
		return "", "", errors.New("workflow query parameter exceeds limit")
	}
	return project, id, nil
}

func writeWorkflowReadError(w http.ResponseWriter, ctx context.Context, err error) {
	if ctx.Err() != nil {
		return
	}
	status := http.StatusServiceUnavailable
	switch {
	case errors.Is(err, orchestration.ErrWorkflowSnapshotRequired):
		status = http.StatusConflict
	case errors.Is(err, orchestration.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return
	case err.Error() == "workflow project is not trusted":
		status = http.StatusForbidden
	case err.Error() == "workflow project must be an absolute clean path", err.Error() == "workflow project and ID are required", err.Error() == "workflow query parameter exceeds limit":
		status = http.StatusBadRequest
	default:
		writeWorkflowReadJSON(w, ctx, status, map[string]string{"error": "workflow read unavailable"})
		return
	}
	writeWorkflowReadJSON(w, ctx, status, map[string]string{"error": err.Error()})
}

func writeWorkflowReadJSON(w http.ResponseWriter, ctx context.Context, status int, body any) {
	if ctx.Err() != nil {
		return
	}
	encoded, err := json.Marshal(body)
	if err != nil || len(encoded)+1 > remoteWorkflowPageBytes {
		status = http.StatusRequestEntityTooLarge
		encoded, _ = json.Marshal(map[string]string{"error": "workflow response exceeds limit"})
	}
	if ctx.Err() != nil || len(encoded)+1 > remoteWorkflowPageBytes {
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(append(encoded, '\n'))
}

func workflowSnapshotWire(in orchestration.WorkflowSnapshot) remotewire.WorkflowSnapshot {
	out := remotewire.WorkflowSnapshot{
		SchemaVersion: in.SchemaVersion, HostID: in.HostID, HistoryGeneration: in.HistoryGeneration,
		ProjectionVersion: in.ProjectionVersion, LastSeq: in.LastSeq, NextCursor: in.NextCursor,
		Run: remotewire.WorkflowRun{ID: in.Run.ID, Revision: in.Run.Revision, State: string(in.Run.State),
			Generation: in.Run.Generation, Template: in.Run.Template, Nodes: make([]remotewire.WorkflowNode, 0, len(in.Run.Nodes))},
		Tasks: make([]remotewire.WorkflowTask, 0, len(in.Tasks)),
	}
	for _, node := range in.Run.Nodes {
		out.Run.Nodes = append(out.Run.Nodes, remotewire.WorkflowNode{ID: node.ID, TaskID: node.TaskID, DependsOn: append([]string(nil), node.DependsOn...)})
	}
	for _, task := range in.Tasks {
		var attempt json.RawMessage
		if task.Attempt != nil {
			attempt, _ = json.Marshal(task.Attempt)
		}
		out.Tasks = append(out.Tasks, remotewire.WorkflowTask{ID: task.ID, Revision: task.Revision, State: string(task.State),
			Generation: task.Generation, Role: task.Role, Attempt: attempt, ConfigurationConfirmed: task.ConfigurationConfirmed, Stopped: task.Stopped})
	}
	return out
}

func workflowEventsWire(in orchestration.WorkflowEventCursorPage) remotewire.WorkflowEventCursorPage {
	out := remotewire.WorkflowEventCursorPage{
		RunID: in.RunID, Head: in.Head, Next: in.Next, HasMore: in.HasMore, SchemaVersion: in.SchemaVersion,
		HostID: in.HostID, HistoryGeneration: in.HistoryGeneration, ProjectionVersion: in.ProjectionVersion,
		NextCursor: in.NextCursor, Events: make([]remotewire.WorkflowEvent, 0, len(in.Events)),
	}
	for _, event := range in.Events {
		out.Events = append(out.Events, remotewire.WorkflowEvent{Seq: event.Seq, Data: append(json.RawMessage(nil), event.Data...)})
	}
	return out
}
