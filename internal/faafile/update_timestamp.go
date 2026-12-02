package faafile

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// hasUpdateTimestamp also reports false for a database without an update-state table.
func hasUpdateTimestamp(ctx context.Context, transaction *sql.Tx) (bool, error) {
	const query = `SELECT EXISTS (
	    SELECT 1 FROM pragma_table_info('faadb_update_state', 'main') WHERE name = 'last_updated_at'
	)`

	var present bool
	if err := transaction.QueryRowContext(ctx, query).Scan(&present); err != nil {
		return false, fmt.Errorf("inspect database update timestamp schema: %w", err)
	}

	return present, nil
}

// recordUpdateTimestamp stamps an existing metadata row under the refresh writer lock.
func recordUpdateTimestamp(ctx context.Context, transaction *sql.Tx) error {
	present, err := hasUpdateTimestamp(ctx, transaction)
	if err != nil {
		return err
	}

	if !present {
		const migration = `ALTER TABLE main.faadb_update_state ADD COLUMN last_updated_at TEXT`
		if _, err := transaction.ExecContext(ctx, migration); err != nil {
			return fmt.Errorf("add database update timestamp: %w", err)
		}
	}

	const update = `UPDATE main.faadb_update_state SET last_updated_at = ? WHERE id = 1`
	if _, err := transaction.ExecContext(ctx, update, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("record database update timestamp: %w", err)
	}

	return nil
}

// readUpdateTimestamp reads the optional timestamp from the snapshot being searched.
// A zero time means the database has no usable timestamp.
func readUpdateTimestamp(ctx context.Context, transaction *sql.Tx) (time.Time, error) {
	const query = `SELECT last_updated_at FROM main.faadb_update_state WHERE id = 1`

	var stamp sql.NullString
	if err := transaction.QueryRowContext(ctx, query).Scan(&stamp); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return time.Time{}, nil
		}

		// Databases predating this metadata can still be searched read-only.
		present, inspectErr := hasUpdateTimestamp(ctx, transaction)
		if inspectErr == nil && !present {
			return time.Time{}, nil
		}

		return time.Time{}, fmt.Errorf("read database update timestamp: %w", err)
	}

	if stamp.Valid {
		if updatedAt, err := time.Parse(time.RFC3339Nano, stamp.String); err == nil {
			return updatedAt.UTC(), nil
		}
	}

	return time.Time{}, nil
}
