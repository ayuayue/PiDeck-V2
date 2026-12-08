//go:build !js && !android && !ios

package orchstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"example.com/pideck/internal/orchestration"
)

// ErrWorkflowSnapshotRequired rejects a stale or incompatible continuation.
// Callers must discard the cursor; it never grants authority to execute work.
var ErrWorkflowSnapshotRequired = errors.New("workflow snapshot required")

const workflowEventProjection = 1

type WorkflowEventCursorPage struct {
	WorkflowEventPage
	SchemaVersion     string `json:"schemaVersion"`
	HostID            string `json:"hostId"`
	HistoryGeneration string `json:"historyGeneration"`
	ProjectionVersion int    `json:"projectionVersion"`
	NextCursor        string `json:"nextCursor"`
}

type workflowEventCursor struct {
	Version    int    `json:"version"`
	Host       string `json:"host"`
	History    string `json:"history"`
	Projection int    `json:"projection"`
	Scope      string `json:"scope"`
	After      int64  `json:"after"`
	Head       int64  `json:"head"`
	Anchor     string `json:"anchor"`
}

// WorkflowEventsSince is a read-only audit query, not a synchronized projection
// snapshot. Authorization, history identity, head and events share one read tx.
// Tokens are opaque positions, not signed capabilities; scope is checked again.
func (s *Store) WorkflowEventsSince(ctx context.Context, owner, project, id, cursor string, limit int) (WorkflowEventCursorPage, error) {
	var position workflowEventCursor
	if cursor != "" {
		if err := decodeWorkflowEventCursor(cursor, &position); err != nil {
			return WorkflowEventCursorPage{}, err
		}
	}
	if limit < 1 || limit > 200 {
		return WorkflowEventCursorPage{}, orchestration.ErrConflict
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return WorkflowEventCursorPage{}, err
	}
	defer tx.Rollback()
	// Reserve room for the bounded token and history envelope, even for escaped
	// multi-byte event data. An event is never split to fill the remaining room.
	events, err := workflowEvents(ctx, tx, owner, project, id, position.After, limit, (256<<10)-4096)
	if err != nil {
		if cursor != "" && errors.Is(err, orchestration.ErrConflict) {
			return WorkflowEventCursorPage{}, fmt.Errorf("%w: event position is ahead of history", ErrWorkflowSnapshotRequired)
		}
		return WorkflowEventCursorPage{}, err
	}
	host, history, err := workflowHistory(ctx, tx)
	if err != nil {
		return WorkflowEventCursorPage{}, err
	}
	scope, _ := json.Marshal([]string{owner, project, id})
	scopeHash := sha256.Sum256(scope)
	next := workflowEventCursor{Version: 1, Host: host, History: history, Projection: workflowEventProjection, Scope: hex.EncodeToString(scopeHash[:]), After: events.Next, Head: events.Head}
	if cursor != "" {
		if position.Host != host || position.History != history || position.Projection != next.Projection || position.Scope != next.Scope || position.Head > events.Head {
			return WorkflowEventCursorPage{}, fmt.Errorf("%w: event history scope changed", ErrWorkflowSnapshotRequired)
		}
		anchor, err := workflowEventAnchor(ctx, tx, owner, id, position.Head)
		if err != nil {
			return WorkflowEventCursorPage{}, err
		}
		if anchor != position.Anchor {
			return WorkflowEventCursorPage{}, fmt.Errorf("%w: event history checkpoint changed", ErrWorkflowSnapshotRequired)
		}
	}
	next.Anchor, err = workflowEventAnchor(ctx, tx, owner, id, events.Head)
	if err != nil {
		return WorkflowEventCursorPage{}, err
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return WorkflowEventCursorPage{}, err
	}
	page := WorkflowEventCursorPage{WorkflowEventPage: events, SchemaVersion: "workflow_events.v1", HostID: host, HistoryGeneration: history, ProjectionVersion: next.Projection, NextCursor: base64.RawURLEncoding.EncodeToString(raw)}
	encoded, err := json.Marshal(page)
	if err != nil {
		return WorkflowEventCursorPage{}, err
	}
	if len(encoded) > 256<<10 {
		return WorkflowEventCursorPage{}, errors.New("workflow event cursor page exceeds encoded byte limit")
	}
	if err := tx.Commit(); err != nil {
		return WorkflowEventCursorPage{}, err
	}
	return page, nil
}

func decodeWorkflowEventCursor(token string, cursor *workflowEventCursor) error {
	if len(token) > 2048 {
		return fmt.Errorf("%w: oversized event cursor", ErrWorkflowSnapshotRequired)
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil {
		return fmt.Errorf("%w: malformed event cursor", ErrWorkflowSnapshotRequired)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(cursor); err != nil {
		return fmt.Errorf("%w: malformed event cursor", ErrWorkflowSnapshotRequired)
	}
	if err := decoder.Decode(new(any)); err != io.EOF || cursor.Version != 1 || cursor.After < 0 || cursor.Head < cursor.After || len(cursor.Anchor) != 64 {
		return fmt.Errorf("%w: unsupported event cursor", ErrWorkflowSnapshotRequired)
	}
	return nil
}

func workflowEventAnchor(ctx context.Context, tx *sql.Tx, owner, id string, seq int64) (string, error) {
	var body []byte
	if seq > 0 {
		if err := tx.QueryRowContext(ctx, "SELECT body FROM run_events WHERE owner=? AND run_id=? AND seq=?", owner, id, seq).Scan(&body); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return "", fmt.Errorf("%w: missing event checkpoint", ErrWorkflowSnapshotRequired)
			}
			return "", err
		}
	}
	digest := sha256.Sum256(body)
	return hex.EncodeToString(digest[:]), nil
}
