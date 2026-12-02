package faafile

import (
	"context"
	"crypto/rand"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// createUpdateState defines the single-row table for snapshot metadata and log recovery.
const createUpdateState = `
CREATE TABLE IF NOT EXISTS main.faadb_update_state (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    csv_bytes INTEGER NOT NULL,
    csv_sha256 TEXT NOT NULL,
    pending_path TEXT NOT NULL,
    final_path TEXT NOT NULL,
    log_sha256 TEXT NOT NULL,
    snapshot_revision TEXT NOT NULL,
    last_updated_at TEXT
)`

var (
	// errMissingMaster reports a database that lacks a registration table.
	errMissingMaster = errors.New("existing SQLite database has no MASTER table")
	// errEmptyCSV reports a normalized CSV with a header and no registrations.
	errEmptyCSV = errors.New("FAA CSV contains no registration records")
)

// updateState tracks the last committed snapshot and any log awaiting publication.
type updateState struct {
	// csvBytes is the size of the normalized CSV in bytes. Zero means no baseline is available.
	csvBytes int64
	// csvDigest is the hex-encoded SHA-256 of the normalized CSV.
	csvDigest string
	// revision is the opaque snapshot ID used to reject stale search cursors.
	revision string
	log      pendingLog
}

// transactionStarter lets refreshes begin a transaction through a database
// handle or the pinned connection that owns the staging attachment.
type transactionStarter interface {
	// BeginTx starts a transaction using ctx for its lifetime. The caller completes it.
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

// beginUpdate acquires the SQLite writer lock, retrying SQLITE_BUSY until
// the lock is available or ctx is canceled. database must use immediate transactions.
func beginUpdate(ctx context.Context, database transactionStarter) (*sql.Tx, error) {
	const (
		// Mask off extended SQLite result bits before checking the primary code.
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

// hasTable reports whether the main schema contains a table with name, ignoring case.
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

// readUpdateState reads the last committed metadata. It returns zero state
// if the table or its metadata row is absent.
func readUpdateState(ctx context.Context, transaction *sql.Tx) (updateState, error) {
	var state updateState

	exists, err := hasTable(ctx, transaction, "faadb_update_state")
	if err != nil || !exists {
		return state, err
	}

	err = transaction.QueryRowContext(ctx, `
	    SELECT csv_bytes, csv_sha256, snapshot_revision, pending_path, final_path, log_sha256
	    FROM main.faadb_update_state WHERE id = 1
	`).Scan(
		&state.csvBytes, &state.csvDigest, &state.revision, &state.log.tempPath, &state.log.finalPath, &state.log.digest,
	)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return updateState{}, fmt.Errorf("read update state: %w", err)
	}

	return state, nil
}

// writeUpdateState inserts or replaces the single metadata row in transaction.
func writeUpdateState(ctx context.Context, transaction *sql.Tx, state updateState) error {
	_, err := transaction.ExecContext(ctx, `
	    INSERT INTO main.faadb_update_state (
	        id, csv_bytes, csv_sha256, snapshot_revision, pending_path, final_path, log_sha256
	    )
	    VALUES (1, ?, ?, ?, ?, ?, ?)
	    ON CONFLICT (id) DO UPDATE SET csv_bytes = excluded.csv_bytes,
	        csv_sha256 = excluded.csv_sha256, snapshot_revision = excluded.snapshot_revision,
	        pending_path = excluded.pending_path, final_path = excluded.final_path, log_sha256 = excluded.log_sha256
	`, state.csvBytes, state.csvDigest, state.revision, state.log.tempPath, state.log.finalPath, state.log.digest)
	if err != nil {
		return fmt.Errorf("save update state: %w", err)
	}

	return nil
}

// validateExistingMaster reports whether a compatible MASTER table exists.
// An empty database is ready for a first import. It rejects an incompatible
// table or a populated schema unrelated to registrations.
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

// refreshDatabase checks for identical input and stages changed rows outside
// the writer transaction. It returns any prepared log for the caller to publish.
func (updater *Updater) refreshDatabase(
	ctx context.Context, database *sql.DB, source normalizedSnapshot, logDir string, started time.Time,
) (pendingLog, error) {
	if source.records == 0 {
		return pendingLog{}, errEmptyCSV
	}

	info, err := source.file.Stat()
	if err != nil {
		return pendingLog{}, fmt.Errorf("measure normalized CSV: %w", err)
	}

	proposed := updateState{csvBytes: info.Size(), csvDigest: source.digest}

	prepared, complete, err := updater.applySnapshot(ctx, database, proposed, false, logDir, started)
	if err != nil || complete {
		return prepared, err
	}

	updater.logger.InfoContext(ctx, "loading registrations into SQLite", "aircraft records", source.records)

	stageDir, err := os.MkdirTemp("", "faadb-staging-")
	if err != nil {
		return pendingLog{}, fmt.Errorf("create staging directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(stageDir) }()

	staging := filepath.Join(stageDir, "registrations.sqlite")
	if err := buildStagingDatabase(ctx, staging, source.file); err != nil {
		return pendingLog{}, err
	}

	// ATTACH is connection-local. Pin the connection through the install and detach.
	connection, err := database.Conn(ctx)
	if err != nil {
		return pendingLog{}, fmt.Errorf("open SQLite writer connection: %w", err)
	}
	defer func() { _ = connection.Close() }()

	if _, err := connection.ExecContext(ctx, "ATTACH DATABASE ? AS staging", sqliteDSN(staging, "ro", "")); err != nil {
		return pendingLog{}, fmt.Errorf("attach staging database: %w", err)
	}
	defer detachStagingDatabase(ctx, connection)

	prepared, _, err = updater.applySnapshot(ctx, connection, proposed, true, logDir, started)

	return prepared, err
}

// detachStagingDatabase removes the private attachment even if ctx is canceled.
// It discards the connection if the attachment cannot be removed.
func detachStagingDatabase(ctx context.Context, connection *sql.Conn) {
	if _, err := connection.ExecContext(context.WithoutCancel(ctx), "DETACH DATABASE staging"); err != nil {
		// Discard the pooled connection if its private attachment could not be removed.
		_ = connection.Raw(func(any) error { return driver.ErrBadConn })
	}
}

// buildStagingDatabase rewinds source and imports it into a private database
// at path. It commits and closes the staging database before returning success.
func buildStagingDatabase(ctx context.Context, path string, source io.ReadSeeker) error {
	if _, err := source.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("rewind normalized CSV: %w", err)
	}

	database, err := sql.Open("sqlite", sqliteDSN(path, "rwc", ""))
	if err != nil {
		return fmt.Errorf("open staging database: %w", err)
	}
	defer func() { _ = database.Close() }()

	transaction, err := database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin staging import: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()

	if _, err := transaction.ExecContext(ctx, createMasterSQL(masterTable)); err != nil {
		return fmt.Errorf("create staging table: %w", err)
	}

	if err := importCSV(ctx, transaction, source); err != nil {
		return err
	}

	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("commit staging import: %w", err)
	}

	return nil
}

// applySnapshot checks the latest state under the writer lock and installs
// staged changes or records an unchanged refresh. A false result without
// an error means the changed input still needs staging.
func (updater *Updater) applySnapshot(
	ctx context.Context, database transactionStarter, proposed updateState, staged bool, logDir string, started time.Time,
) (pendingLog, bool, error) {
	transaction, err := beginUpdate(ctx, database)
	if err != nil {
		return pendingLog{}, false, fmt.Errorf("begin registration refresh: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()

	// Another updater may have installed a snapshot while we downloaded or staged.
	previous, exists, err := updater.refreshBase(ctx, transaction, proposed.csvBytes)
	if err != nil {
		return pendingLog{}, false, err
	}

	unchanged := exists && previous.csvDigest == proposed.csvDigest
	if !staged && !unchanged {
		// Commit any recovered log state before releasing the lock for staging.
		return pendingLog{}, false, commitRefresh(transaction)
	}

	if unchanged {
		updater.logger.InfoContext(ctx, "registration snapshot unchanged")
	}

	prepared, err := updater.prepareChangeLog(ctx, transaction, exists, !unchanged, logDir, started)
	if err != nil {
		return pendingLog{}, false, fmt.Errorf("prepare transaction log: %w", err)
	}

	if err := updater.commitSnapshot(ctx, transaction, previous, proposed, prepared, unchanged); err != nil {
		if prepared.tempPath != "" {
			_ = os.Remove(prepared.tempPath)
		}

		return pendingLog{}, false, err
	}

	return prepared, true, nil
}

// refreshBase recovers any pending log and checks the proposed CSV size and
// existing schema. Its bool reports whether a compatible MASTER table exists.
func (updater *Updater) refreshBase(
	ctx context.Context, transaction *sql.Tx, csvBytes int64,
) (updateState, bool, error) {
	state, err := readUpdateState(ctx, transaction)
	if err != nil {
		return updateState{}, false, err
	}

	if err := updater.publishStoredLog(ctx, transaction, state, pendingLog{}); err != nil {
		return updateState{}, false, fmt.Errorf("recover previous transaction log: %w", err)
	}

	if err := validateSizeChange(state.csvBytes, csvBytes, maxPercentSizeDifference); err != nil {
		return updateState{}, false, err
	}

	exists, err := validateExistingMaster(ctx, transaction)

	return state, exists, err
}

// commitSnapshot records the refresh time in the same transaction as the
// snapshot and its metadata. An unchanged snapshot retains its revision.
func (updater *Updater) commitSnapshot(
	ctx context.Context, transaction *sql.Tx, previous, proposed updateState, prepared pendingLog, unchanged bool,
) error {
	switch {
	case !unchanged:
		updater.logger.InfoContext(ctx, "installing SQLite snapshot")

		proposed.log = prepared
		proposed.revision = rand.Text()

		if err := installIncoming(ctx, transaction, proposed); err != nil {
			return err
		}
	case prepared.finalPath != "":
		previous.log = prepared
		if err := writeUpdateState(ctx, transaction, previous); err != nil {
			return err
		}
	}

	if err := recordUpdateTimestamp(ctx, transaction); err != nil {
		return err
	}

	return commitRefresh(transaction)
}

// commitRefresh commits transaction and labels errors at the registration refresh boundary.
func commitRefresh(transaction *sql.Tx) error {
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("commit registration refresh: %w", err)
	}

	return nil
}

// installIncoming rebuilds MASTER in import order and records the new
// snapshot metadata in the same transaction.
func installIncoming(ctx context.Context, transaction *sql.Tx, state updateState) error {
	for _, query := range []string{
		"DROP TABLE IF EXISTS " + masterTable,
		createMasterSQL(masterTable),
		"INSERT INTO " + masterTable + " (" + quotedMasterColumns + ") SELECT " + quotedMasterColumns +
			" FROM " + incomingTable + ` ORDER BY "ID"`,
		`CREATE INDEX main.master_n_number_nocase ON MASTER ("N-NUMBER" COLLATE NOCASE)`,
		createUpdateState,
	} {
		if _, err := transaction.ExecContext(ctx, query); err != nil {
			return fmt.Errorf("install registration snapshot: %w", err)
		}
	}

	return writeUpdateState(ctx, transaction, state)
}

// hasSnapshotRevision reports whether the main update-state table has a
// snapshot_revision column. An absent table also returns false.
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
