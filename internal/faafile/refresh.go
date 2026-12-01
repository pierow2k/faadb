package faafile

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const createUpdateState = `
CREATE TABLE IF NOT EXISTS main.faadb_update_state (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    csv_bytes INTEGER NOT NULL,
    pending_path TEXT NOT NULL,
    final_path TEXT NOT NULL,
    log_sha256 TEXT NOT NULL,
    snapshot_revision TEXT NOT NULL DEFAULT ''
)`

var (
	errMissingMaster = errors.New("existing SQLite database has no MASTER table")
	errEmptyCSV      = errors.New("FAA CSV contains no registration records")
)

type updateState struct {
	csvBytes int64
	log      pendingLog
}

// beginUpdate waits for another updater to release SQLite's writer lock.
func beginUpdate(ctx context.Context, database *sql.DB) (*sql.Tx, error) {
	const (
		primaryErrorMask = 0xff
		retryDelay       = 50 * time.Millisecond
	)

	for {
		transaction, err := database.BeginTx(ctx, nil)
		if err == nil {
			return transaction, nil
		}

		var driverError *sqlite.Error
		if !errors.As(err, &driverError) || driverError.Code()&primaryErrorMask != sqlite3.SQLITE_BUSY {
			return nil, fmt.Errorf("acquire SQLite writer: %w", err)
		}

		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("waiting for SQLite writer: %w", ctx.Err())
		case <-time.After(retryDelay):
		}
	}
}

func hasTable(ctx context.Context, transaction *sql.Tx, name string) (bool, error) {
	var exists bool

	err := transaction.QueryRowContext(ctx, `SELECT EXISTS (
	    SELECT 1 FROM main.sqlite_schema WHERE type = 'table' AND name = ? COLLATE NOCASE
	)`, name).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("inspect SQLite table %q: %w", name, err)
	}

	return exists, nil
}

func readUpdateState(ctx context.Context, transaction *sql.Tx) (updateState, error) {
	var state updateState

	exists, err := hasTable(ctx, transaction, "faadb_update_state")
	if err != nil || !exists {
		return state, err
	}

	err = transaction.QueryRowContext(ctx, `
	    SELECT csv_bytes, pending_path, final_path, log_sha256 FROM main.faadb_update_state WHERE id = 1
	`).Scan(&state.csvBytes, &state.log.tempPath, &state.log.finalPath, &state.log.digest)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return updateState{}, fmt.Errorf("read update state: %w", err)
	}

	return state, nil
}

func writeUpdateState(ctx context.Context, transaction *sql.Tx, state updateState) error {
	_, err := transaction.ExecContext(ctx, `
	    INSERT INTO main.faadb_update_state (id, csv_bytes, pending_path, final_path, log_sha256)
	    VALUES (1, ?, ?, ?, ?)
	    ON CONFLICT (id) DO UPDATE SET csv_bytes = excluded.csv_bytes,
	        pending_path = excluded.pending_path, final_path = excluded.final_path, log_sha256 = excluded.log_sha256
	`, state.csvBytes, state.log.tempPath, state.log.finalPath, state.log.digest)
	if err != nil {
		return fmt.Errorf("save update state: %w", err)
	}

	return nil
}

func validateExistingMaster(ctx context.Context, transaction *sql.Tx) (bool, error) {
	exists, err := hasTable(ctx, transaction, "MASTER")
	if err != nil {
		return false, err
	}

	if !exists {
		var hasObjects bool

		err := transaction.QueryRowContext(ctx, `SELECT EXISTS (
		    SELECT 1 FROM main.sqlite_schema WHERE name NOT GLOB 'sqlite_*'
		)`).Scan(&hasObjects)
		if err != nil {
			return false, fmt.Errorf("inspect existing database: %w", err)
		}

		if hasObjects {
			return false, errMissingMaster
		}

		return false, nil
	}

	query := selectRecords + "FROM " + masterTable + ` AS m ORDER BY m."ID" LIMIT 0`

	rows, err := transaction.QueryContext(ctx, query)
	if err != nil {
		return false, fmt.Errorf("incompatible MASTER table: %w", err)
	}

	defer func() { _ = rows.Close() }()

	rows.Next() // LIMIT 0 still lets the driver report execution errors.

	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("validate MASTER table: %w", err)
	}

	return true, nil
}

func refreshDatabase(
	ctx context.Context, database *sql.DB, source *os.File, records int64, logDir string, started time.Time,
) (pendingLog, error) {
	if records == 0 {
		return pendingLog{}, errEmptyCSV
	}

	info, err := source.Stat()
	if err != nil {
		return pendingLog{}, fmt.Errorf("measure normalized CSV: %w", err)
	}

	transaction, err := beginUpdate(ctx, database)
	if err != nil {
		return pendingLog{}, fmt.Errorf("begin registration refresh: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()

	exists, err := stageIncoming(ctx, transaction, source, info.Size())
	if err != nil {
		return pendingLog{}, err
	}

	var prepared pendingLog

	committed := false

	if logDir != "" {
		slog.InfoContext(ctx, "preparing transaction log")

		prepared, err = prepareChangeLog(ctx, transaction, exists, logDir, started)
		if err != nil {
			return pendingLog{}, fmt.Errorf("prepare transaction log: %w", err)
		}

		defer func() {
			if !committed {
				_ = os.Remove(prepared.tempPath)
			}
		}()
	}

	slog.InfoContext(ctx, "installing SQLite snapshot")

	if err := installIncoming(ctx, transaction, updateState{csvBytes: info.Size(), log: prepared}); err != nil {
		return pendingLog{}, err
	}

	if err := transaction.Commit(); err != nil {
		return pendingLog{}, fmt.Errorf("commit registration refresh: %w", err)
	}

	committed = true

	return prepared, nil
}

func stageIncoming(ctx context.Context, transaction *sql.Tx, source *os.File, csvBytes int64) (bool, error) {
	state, err := readUpdateState(ctx, transaction)
	if err != nil {
		return false, err
	}

	// An updater may have committed while this run was downloading.
	if err := publishStoredLog(ctx, transaction, state, pendingLog{}); err != nil {
		return false, fmt.Errorf("recover previous transaction log: %w", err)
	}

	if err := validateSizeChange(state.csvBytes, csvBytes, maxPercentSizeDifference); err != nil {
		return false, err
	}

	exists, err := validateExistingMaster(ctx, transaction)
	if err != nil {
		return false, err
	}

	if _, err := transaction.ExecContext(ctx, createMasterSQL(incomingTable)); err != nil {
		return false, fmt.Errorf("create staging table: %w", err)
	}

	if _, err := source.Seek(0, io.SeekStart); err != nil {
		return false, fmt.Errorf("rewind normalized CSV: %w", err)
	}

	if err := importCSV(ctx, transaction, source); err != nil {
		return false, err
	}

	return exists, nil
}

func installIncoming(ctx context.Context, transaction *sql.Tx, state updateState) error {
	for _, query := range []string{
		"DROP TABLE IF EXISTS " + masterTable,
		createMasterSQL(masterTable),
		"INSERT INTO " + masterTable + " (" + quotedMasterColumns + ") SELECT " + quotedMasterColumns +
			" FROM " + incomingTable + ` ORDER BY "ID"`,
		`CREATE INDEX main.master_n_number_nocase ON MASTER ("N-NUMBER" COLLATE NOCASE)`,
		"DROP TABLE " + incomingTable,
		createUpdateState,
	} {
		if _, err := transaction.ExecContext(ctx, query); err != nil {
			return fmt.Errorf("install registration snapshot: %w", err)
		}
	}

	if err := writeUpdateState(ctx, transaction, state); err != nil {
		return err
	}

	return writeSnapshotRevision(ctx, transaction)
}

func hasSnapshotRevision(ctx context.Context, transaction *sql.Tx) (bool, error) {
	var exists bool

	err := transaction.QueryRowContext(ctx, `SELECT EXISTS (
	    SELECT 1 FROM pragma_table_info('faadb_update_state', 'main') WHERE name = 'snapshot_revision'
	)`).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("inspect database snapshot schema: %w", err)
	}

	return exists, nil
}

func writeSnapshotRevision(ctx context.Context, transaction *sql.Tx) error {
	present, err := hasSnapshotRevision(ctx, transaction)
	if err != nil {
		return err
	}

	if !present {
		const addRevision = `ALTER TABLE main.faadb_update_state ADD COLUMN snapshot_revision TEXT NOT NULL DEFAULT ''`
		if _, err := transaction.ExecContext(ctx, addRevision); err != nil {
			return fmt.Errorf("upgrade database snapshot schema: %w", err)
		}
	}

	const updateRevision = `UPDATE main.faadb_update_state SET snapshot_revision = ? WHERE id = 1`
	if _, err := transaction.ExecContext(ctx, updateRevision, rand.Text()); err != nil {
		return fmt.Errorf("record database snapshot revision: %w", err)
	}

	return nil
}
