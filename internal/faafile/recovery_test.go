// The recovery tests inject a file error between the SQLite commit and publication.
package faafile //nolint:testpackage // Recovery tests exercise the commit and publication separately.

import (
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	originalNumber    = "100AA"
	replacementNumber = "200AA"
)

func TestLogPreparationFailureKeepsSnapshot(t *testing.T) {
	t.Parallel()

	database, path := recoveryFixture(t)
	started := time.Now()

	replacement := snapshotFixture(t, replacementNumber)
	if _, err := refreshDatabase(t.Context(), database, replacement, 1,
		filepath.Join(filepath.Dir(path), "missing"), started); err == nil {
		t.Fatal("refresh succeeded without a place to prepare the log")
	}

	verifyRegistration(t, path, originalNumber)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := refreshDatabase(ctx, database, replacement, 1, "", started); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}

	verifyRegistration(t, path, originalNumber)
}

func TestRecoverCommittedLog(t *testing.T) {
	t.Parallel()

	database, path := recoveryFixture(t)
	ctx := t.Context()
	dir := filepath.Dir(path)

	prepared, err := refreshDatabase(ctx, database, snapshotFixture(t, replacementNumber), 1, dir, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Mkdir(prepared.finalPath, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := finishPendingLog(ctx, database, prepared); err == nil {
		t.Fatal("log publication unexpectedly replaced the conflicting directory")
	}

	verifyRegistration(t, path, replacementNumber)

	if _, err := os.Stat(prepared.tempPath); err != nil {
		t.Fatalf("prepared log lost after publication failure: %v", err)
	}

	if err := os.Remove(prepared.finalPath); err != nil {
		t.Fatal(err)
	}

	// The next update must recover the committed log before touching the network.
	_, err = Update(ctx, http.DefaultClient, "http://[bad-url", path, false)
	if err == nil || !strings.Contains(err.Error(), "create request") {
		t.Fatalf("expected recovery followed by download error, got %v", err)
	}

	if err := finishPendingLog(ctx, database, prepared); err != nil {
		t.Fatalf("repeat recovery: %v", err)
	}

	if _, err := os.Stat(prepared.tempPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("prepared log should have moved into place: %v", err)
	}
}

func TestLogPublicationPreservesSearchRevision(t *testing.T) {
	t.Parallel()

	database, path := recoveryFixture(t)
	ctx := t.Context()
	source := snapshotFixture(t, replacementNumber)

	prepared, err := refreshDatabase(ctx, database, source, 1, filepath.Dir(path), time.Now())
	if err != nil {
		t.Fatal(err)
	}

	const revisionQuery = `SELECT snapshot_revision FROM faadb_update_state WHERE id = 1`

	var before, after string

	if err := database.QueryRowContext(ctx, revisionQuery).Scan(&before); err != nil {
		t.Fatal(err)
	}

	if err := finishPendingLog(ctx, database, prepared); err != nil {
		t.Fatal(err)
	}

	if err := database.QueryRowContext(ctx, revisionQuery).Scan(&after); err != nil {
		t.Fatal(err)
	}

	if before == "" || before != after {
		t.Errorf("log publication changed the search revision from %q to %q", before, after)
	}
}

func TestRecoveryPreservesConflictingPublishedLog(t *testing.T) {
	t.Parallel()

	database, path := recoveryFixture(t)
	ctx := t.Context()
	source := snapshotFixture(t, replacementNumber)

	prepared, err := refreshDatabase(ctx, database, source, 1, filepath.Dir(path), time.Now())
	if err != nil {
		t.Fatal(err)
	}

	const existing = "an unrelated log\n"
	if err := os.WriteFile(prepared.finalPath, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := finishPendingLog(ctx, database, prepared); !errors.Is(err, errInvalidLog) {
		t.Fatalf("publication error = %v, want invalid log error", err)
	}

	published, err := os.ReadFile(prepared.finalPath)
	if err != nil || string(published) != existing {
		t.Errorf("conflicting log was changed: got %q, error %v", published, err)
	}

	if _, err := os.Stat(prepared.tempPath); err != nil {
		t.Errorf("prepared log is no longer available: %v", err)
	}
}

func TestRecoveryRejectsTruncatedPreparedLog(t *testing.T) {
	t.Parallel()

	database, path := recoveryFixture(t)
	ctx := t.Context()

	prepared, err := refreshDatabase(ctx, database, snapshotFixture(t, replacementNumber), 1, filepath.Dir(path), time.Now())
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Truncate(prepared.tempPath, 0); err != nil {
		t.Fatal(err)
	}

	if err := finishPendingLog(ctx, database, prepared); !errors.Is(err, errInvalidLog) {
		t.Fatalf("publishing truncated log = %v, want invalid log error", err)
	}

	if _, err := os.Stat(prepared.finalPath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("truncated log appeared at the final path: %v", err)
	}

	if info, err := os.Stat(prepared.tempPath); err != nil || info.Size() != 0 {
		t.Fatalf("truncated log was not retained: %v, error %v", info, err)
	}

	var stored pendingLog
	if err := database.QueryRowContext(ctx, `SELECT pending_path, final_path, log_sha256 FROM faadb_update_state`).
		Scan(&stored.tempPath, &stored.finalPath, &stored.digest); err != nil {
		t.Fatal(err)
	}

	if stored != prepared {
		t.Errorf("stored log = %+v, want %+v", stored, prepared)
	}

	verifyRegistration(t, path, replacementNumber)
}

func TestReserveLogFilenameCollision(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	started := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	first, expected, err := reserveLog(t.Context(), dir, started)
	if err != nil {
		t.Fatal(err)
	}
	defer removeTempFile(first)

	second, allocated, err := reserveLog(t.Context(), dir, started)
	if err != nil {
		t.Fatal(err)
	}
	defer removeTempFile(second)

	want := strings.TrimSuffix(expected.finalPath, ".jsonl") + "-1.jsonl"
	if allocated.finalPath != want {
		t.Errorf("got %q, want %q", allocated.finalPath, want)
	}
}

func recoveryFixture(t *testing.T) (*sql.DB, string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), DefaultDatabasePath)

	database, err := sql.Open("sqlite", sqliteDSN(path, "rwc", "immediate"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = database.Close() })

	initial := snapshotFixture(t, originalNumber)
	if _, err := refreshDatabase(t.Context(), database, initial, 1, "", time.Now()); err != nil {
		t.Fatal(err)
	}

	return database, path
}

func verifyRegistration(t *testing.T, path, number string) {
	t.Helper()

	registrations, err := FindByNNumber(t.Context(), path, number, true)
	if err != nil || len(registrations) != 1 {
		t.Fatalf("committed registration %q missing: %v, %v", number, registrations, err)
	}
}

func snapshotFixture(t *testing.T, number string) *os.File {
	t.Helper()

	file, err := os.CreateTemp(t.TempDir(), "snapshot-*.csv")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = file.Close() })

	row := make([]string, len(masterColumns))
	row[0], row[30] = number, "00000001"

	if err := csv.NewWriter(file).WriteAll([][]string{masterColumns[:], row}); err != nil {
		t.Fatal(err)
	}

	return file
}
