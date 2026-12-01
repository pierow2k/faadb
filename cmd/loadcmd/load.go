// Package loadcmd loads an FAA registration CSV file into a local SQLite database.
package loadcmd

import (
	"context"
	"database/sql"
	"encoding/csv"
	"fmt"
	"io"
	"log/slog"
	"os"

	_ "modernc.org/sqlite" // importing sqlite sql driver
)

// DB wraps the sql.DB connection for the aviation database.
type DB struct {
	*sql.DB
}

// newDatabase initializes a new database connection and applies the schema.
// dsn is the Data Source Name (e.g., file path like "aviation.db").
func newDatabase(ctx context.Context, dsn string) (*DB, error) {
	// modernc.org/sqlite registers its driver as "sqlite"
	database, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	// For SQLite, it is often good practice to limit connections to 1
	// to avoid database locking issues, though modernc.org/sqlite handles
	// some concurrency better than the C bindings.
	database.SetMaxOpenConns(1)

	if _, err := database.ExecContext(ctx, masterTableSchema); err != nil {
		return nil, fmt.Errorf("failed to execute schema: %w", err)
	}

	return &DB{DB: database}, nil
}

// loadCSV opens the CSV file, wraps the import in a single transaction, and
// commits the result. On any error prior to commit the transaction is rolled back.
func loadCSV(ctx context.Context, database *DB, csvPath string) error {
	csvFile, err := os.Open(csvPath)
	if err != nil {
		return fmt.Errorf("failed to open CSV file '%s': %w", csvPath, err)
	}
	defer csvFile.Close() //nolint:errcheck

	reader := csv.NewReader(csvFile)
	// Read and discard the header row. We rely on the column order in the CSV
	// matching the table schema.
	if _, err := reader.Read(); err != nil {
		return fmt.Errorf("failed to read CSV header: %w", err)
	}

	// A single transaction is CRITICAL for performance in SQLite; without it,
	// SQLite creates an implicit transaction for every row.
	txn, err := database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}

	count, err := importRecords(ctx, txn, reader)
	if err != nil {
		_ = txn.Rollback()

		return err
	}

	if err := txn.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}

	fmt.Printf("Successfully imported %d rows.\n", count)

	return nil
}

// importRecords prepares the insert statement once and streams rows from the
// CSV reader into the transaction. Rows that fail to insert are logged and
// skipped rather than aborting the whole import.
func importRecords(ctx context.Context, txn *sql.Tx, reader *csv.Reader) (int, error) {
	stmt, err := txn.PrepareContext(ctx, insertSQL)
	if err != nil {
		return 0, fmt.Errorf("failed to prepare statement: %w", err)
	}
	defer stmt.Close() //nolint:errcheck

	count := 0

	for {
		record, err := reader.Read()
		if err == io.EOF {
			return count, nil
		}

		if err != nil {
			slog.Warn("error reading CSV row", "error", err)

			continue
		}

		// Convert []string to []any for ExecContext arguments.
		args := make([]any, len(record))
		for i, v := range record {
			args[i] = v
		}

		if _, err := stmt.ExecContext(ctx, args...); err != nil {
			slog.Warn("failed to insert row", "row", count+1, "error", err)

			continue
		}

		count++
	}
}
