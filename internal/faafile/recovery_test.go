// The recovery tests inject a file error between the SQLite commit and publication.
package faafile //nolint:testpackage // Recovery tests exercise the commit and publication separately.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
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
	updater := recoveryUpdater()
	started := time.Now()

	replacement := snapshotFixture(t, replacementNumber)
	if _, err := updater.refreshDatabase(t.Context(), database, replacement,
		filepath.Join(filepath.Dir(path), "missing"), started); err == nil {
		t.Fatal("refresh succeeded without a place to prepare the log")
	}

	verifyRegistration(t, path, originalNumber)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := updater.refreshDatabase(ctx, database, replacement, "", started); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}

	verifyRegistration(t, path, originalNumber)
}

func TestInstallFailureRollsBackSnapshotAndPreparedLog(t *testing.T) {
	t.Parallel()

	database, path := recoveryFixture(t)
	updater := recoveryUpdater()
	ctx := t.Context()
	before := storedSnapshotMetadata(t, database).updatedAt

	// Reserve the name on another table so installation fails after replacing MASTER.
	if _, err := database.ExecContext(ctx, `
		DROP INDEX master_n_number_nocase;
		CREATE TABLE blocker (id INTEGER);
		CREATE INDEX master_n_number_nocase ON blocker (id);
	`); err != nil {
		t.Fatal(err)
	}

	initial := snapshotFixture(t, originalNumber)
	replacement := snapshotFixture(t, replacementNumber)
	logDir := t.TempDir()

	_, err := updater.refreshDatabase(ctx, database, replacement, logDir, time.Now())
	if err == nil || !strings.Contains(err.Error(), "index master_n_number_nocase already exists") {
		t.Fatalf("refresh should fail while creating the search index, got %v", err)
	}

	verifyRegistration(t, path, originalNumber)

	var digest, pending string
	if err := database.QueryRowContext(ctx, `SELECT csv_sha256, pending_path FROM faadb_update_state`).
		Scan(&digest, &pending); err != nil {
		t.Fatal(err)
	}

	if digest != initial.digest || pending != "" {
		t.Errorf("update metadata was changed on rollback: digest %q, pending log %q", digest, pending)
	}

	if after := storedSnapshotMetadata(t, database).updatedAt; after != before {
		t.Errorf("rollback changed the update timestamp from %q to %q", before, after)
	}

	if entries, err := os.ReadDir(logDir); err != nil || len(entries) != 0 {
		t.Errorf("log directory after rollback = (%v, %v), want empty", entries, err)
	}
}

func TestRecoverCommittedLog(t *testing.T) {
	t.Parallel()

	database, path := recoveryFixture(t)
	updater := recoveryUpdater()
	ctx := t.Context()
	dir := filepath.Dir(path)

	prepared, err := updater.refreshDatabase(ctx, database, snapshotFixture(t, replacementNumber), dir, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Mkdir(prepared.finalPath, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := updater.finishPendingLog(ctx, database, prepared); err == nil {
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
	_, err = updater.Update(ctx, "http://[bad-url", path, false)
	if err == nil || !strings.Contains(err.Error(), "create request") {
		t.Fatalf("expected recovery followed by download error, got %v", err)
	}

	if err := updater.finishPendingLog(ctx, database, prepared); err != nil {
		t.Fatalf("repeat recovery: %v", err)
	}

	if _, err := os.Stat(prepared.tempPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("prepared log should have moved into place: %v", err)
	}
}

type snapshotMetadata struct {
	revision  string
	updatedAt string
}

func storedSnapshotMetadata(t *testing.T, database *sql.DB) snapshotMetadata {
	t.Helper()

	var metadata snapshotMetadata
	if err := database.QueryRowContext(t.Context(), `
		SELECT snapshot_revision, last_updated_at FROM faadb_update_state WHERE id = 1
	`).Scan(&metadata.revision, &metadata.updatedAt); err != nil {
		t.Fatal(err)
	}

	if _, err := time.Parse(time.RFC3339Nano, metadata.updatedAt); err != nil ||
		!strings.HasSuffix(metadata.updatedAt, "Z") {
		t.Fatalf("stored update timestamp %q is not RFC 3339 UTC", metadata.updatedAt)
	}

	return metadata
}

func TestLogPublicationPreservesSnapshotMetadata(t *testing.T) {
	t.Parallel()

	database, path := recoveryFixture(t)
	updater := recoveryUpdater()
	ctx := t.Context()
	before := storedSnapshotMetadata(t, database)

	prepared, err := updater.refreshDatabase(
		ctx, database, snapshotFixture(t, replacementNumber), filepath.Dir(path), time.Now(),
	)
	if err != nil {
		t.Fatal(err)
	}

	committed := storedSnapshotMetadata(t, database)
	if committed.updatedAt == before.updatedAt || committed.revision == before.revision {
		t.Fatalf("refresh did not advance timestamp and revision: before %+v, after %+v", before, committed)
	}

	if err := os.Mkdir(prepared.finalPath, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := updater.finishPendingLog(ctx, database, prepared); err == nil {
		t.Fatal("publication unexpectedly succeeded despite the conflicting directory")
	}

	if after := storedSnapshotMetadata(t, database); after != committed {
		t.Errorf("failed log publication changed the snapshot metadata from %+v to %+v", committed, after)
	}

	if err := os.Remove(prepared.finalPath); err != nil {
		t.Fatal(err)
	}

	if err := updater.finishPendingLog(ctx, database, prepared); err != nil {
		t.Fatal(err)
	}

	if after := storedSnapshotMetadata(t, database); after != committed {
		t.Errorf("log recovery changed the snapshot metadata from %+v to %+v", committed, after)
	}
}

func TestRecoveryPreservesConflictingPublishedLog(t *testing.T) {
	t.Parallel()

	database, path := recoveryFixture(t)
	updater := recoveryUpdater()
	ctx := t.Context()
	source := snapshotFixture(t, replacementNumber)

	prepared, err := updater.refreshDatabase(ctx, database, source, filepath.Dir(path), time.Now())
	if err != nil {
		t.Fatal(err)
	}

	const existing = "an unrelated log\n"
	if err := os.WriteFile(prepared.finalPath, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := updater.finishPendingLog(ctx, database, prepared); !errors.Is(err, errInvalidLog) {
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
	updater := recoveryUpdater()
	ctx := t.Context()

	prepared, err := updater.refreshDatabase(ctx, database, snapshotFixture(t, replacementNumber),
		filepath.Dir(path), time.Now())
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Truncate(prepared.tempPath, 0); err != nil {
		t.Fatal(err)
	}

	if err := updater.finishPendingLog(ctx, database, prepared); !errors.Is(err, errInvalidLog) {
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

func recoveryUpdater() *Updater {
	return NewUpdater(http.DefaultClient, slog.New(slog.DiscardHandler))
}

func recoveryFixture(t *testing.T) (*sql.DB, string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), DatabaseFilename)

	database, err := sql.Open("sqlite", sqliteDSN(path, "rwc", "immediate"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = database.Close() })

	updater := recoveryUpdater()
	initial := snapshotFixture(t, originalNumber)

	if _, err := updater.refreshDatabase(t.Context(), database, initial, "", time.Now()); err != nil {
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

func snapshotFixture(t *testing.T, number string) normalizedSnapshot {
	t.Helper()

	file, err := os.CreateTemp(t.TempDir(), "snapshot-*.csv")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = file.Close() })

	row := make([]string, len(masterColumns))
	row[0], row[30] = number, "00000001"

	hash := sha256.New()
	if err := csv.NewWriter(io.MultiWriter(file, hash)).WriteAll([][]string{masterColumns[:], row}); err != nil {
		t.Fatal(err)
	}

	return normalizedSnapshot{file: file, records: 1, digest: hex.EncodeToString(hash.Sum(nil))}
}
