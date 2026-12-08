//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func migrateWorkflowEvents(ctx context.Context, tx *sql.Tx) error {
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version >= 9 {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE run_events (
		owner TEXT NOT NULL, run_id TEXT NOT NULL, seq INTEGER NOT NULL CHECK(seq>0),
		body TEXT NOT NULL CHECK(length(CAST(body AS BLOB))<=16384),
		PRIMARY KEY(owner,run_id,seq)) WITHOUT ROWID`); err != nil {
		return err
	}
	// Attach the journal to the actual projection writes, including recovery,
	// generation replacement and autocommit SaveWorkflow. Trigger failure aborts
	// that write; a later transaction failure also rolls back its allocated seq.
	// Existing rows are not replayed or assigned fictitious historical events.
	for _, entity := range []struct {
		table, kind, runID, condition, request string
	}{
		{"tasks", "task", "json_extract(NEW.body,'$.workflowId')", "COALESCE(json_extract(NEW.body,'$.workflowId'),'')<>''",
			"COALESCE(json_extract(NEW.body,'$.retry.requestId'),json_extract(NEW.body,'$.configuration.requested.requestId'),'')"},
		{"workflows", "workflow", "NEW.id", "1",
			"COALESCE(json_extract(NEW.body,'$.resume.request.requestId'),json_extract(NEW.body,'$.repairRequestId'),NEW.request_id)"},
	} {
		for _, operation := range []string{"INSERT", "UPDATE"} {
			previous, changed := "NULL", ""
			if operation == "UPDATE" {
				previous, changed = "OLD.state", " AND OLD.body<>NEW.body"
			}
			statement := fmt.Sprintf(`CREATE TRIGGER run_events_%s_%s AFTER %s ON %s
				WHEN %s%s BEGIN
				INSERT INTO run_events(owner,run_id,seq,body)
				SELECT NEW.owner,%s,COALESCE(MAX(seq),0)+1,
				json_object('schemaVersion','run_event.v1','type','%s.%s',
					'entityId',NEW.id,'revision',NEW.revision,'state',NEW.state,'previousState',%s,
					'project',json_extract(NEW.body,'$.scope.project'),
					'generation',COALESCE(json_extract(NEW.body,'$.generation'),0),
					'requestId',%s,'attemptId',json_extract(NEW.body,'$.attempt.id'),
					'attemptNumber',json_extract(NEW.body,'$.attempt.number'),'fence',json_extract(NEW.body,'$.attempt.fence'),
					'configurationConfirmed',json(COALESCE(json_type(NEW.body,'$.configuration.confirmed'),'null')),
					'processStopped',json(COALESCE(json_type(NEW.body,'$.processStopped'),'null')),
					'recordedAt',strftime('%%Y-%%m-%%dT%%H:%%M:%%fZ','now'))
				FROM run_events WHERE owner=NEW.owner AND run_id=%s;
				END`, entity.table, operation, operation, entity.table, entity.condition, changed,
				entity.runID, entity.kind, strings.ToLower(operation), previous, entity.request, entity.runID)
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return err
			}
		}
	}
	return nil
}
