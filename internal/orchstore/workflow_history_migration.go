//go:build !js && !android && !ios

package orchstore

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
)

func migrateWorkflowHistory(ctx context.Context, tx *sql.Tx) error {
	var version int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version < 10 {
		if _, err := tx.ExecContext(ctx, `CREATE TABLE workflow_history (
			singleton INTEGER PRIMARY KEY CHECK(singleton=1),
			host_id TEXT NOT NULL CHECK(length(host_id)=32),
			history_generation TEXT NOT NULL CHECK(length(history_generation)=32))`); err != nil {
			return err
		}
		// Created once inside the migration transaction, never on ordinary open.
		// Controlled backup restore must rotate history separately under quarantine.
		identity := make([]byte, 32)
		if _, err := rand.Read(identity); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO workflow_history VALUES(1,?,?)", hex.EncodeToString(identity[:16]), hex.EncodeToString(identity[16:])); err != nil {
			return err
		}
	}
	_, _, err := workflowHistory(ctx, tx)
	return err
}

func workflowHistory(ctx context.Context, tx *sql.Tx) (string, string, error) {
	var host, history string
	if err := tx.QueryRowContext(ctx, "SELECT host_id,history_generation FROM workflow_history WHERE singleton=1").Scan(&host, &history); err != nil {
		return "", "", err
	}
	for _, value := range []string{host, history} {
		decoded, err := hex.DecodeString(value)
		if err != nil || len(decoded) != 16 || hex.EncodeToString(decoded) != value {
			return "", "", errors.New("invalid workflow history identity")
		}
	}
	return host, history, nil
}
