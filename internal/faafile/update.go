// Package faafile imports the FAA Aircraft Registration Master File into
// SQLite and provides read-only registration lookups.
package faafile

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const (
	// maxArchiveSize caps the downloaded ZIP in bytes.
	maxArchiveSize int64 = 256 << 20 // 256 MiB
	// downloadTimeout bounds the request and transfer of the archive.
	downloadTimeout = 10 * time.Minute

	// maxMasterSize caps the uncompressed registration CSV in bytes.
	maxMasterSize int64 = 300 << 20 // 300 MiB

	// maxPercentSizeDifference limits the change from the last committed
	// normalized CSV size in either direction.
	maxPercentSizeDifference = 20

	// registrationDataFile is the file name of the Aircraft Registration Master File.
	registrationDataFile = "MASTER.txt"

	// userAgent uses a browser identifier for servers that reject Go's default agent.
	userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) " +
		"AppleWebKit/537.36 (KHTML, like Gecko) " +
		"Chrome/114.0.0.0 Safari/537.36"
)

var (
	// ErrFileIsADirectory is returned when a ZIP archive entry expected
	// to be a regular file is discovered to be a directory.
	ErrFileIsADirectory = errors.New("file is unexpectedly a directory")

	// ErrFileNotInArchive is returned when a specified file cannot be
	// located within a ZIP archive.
	ErrFileNotInArchive = errors.New("file not found in archive")

	// ErrSizeLimitReached is returned when decompressed data from a ZIP
	// entry exceeds the configured maximum size limit during extraction.
	ErrSizeLimitReached = errors.New("size limit reached during decompression")

	// ErrUncompressedMetaMax is returned when a ZIP entry's uncompressed
	// size, as reported by its metadata, exceeds the maximum allowed limit.
	ErrUncompressedMetaMax = errors.New("metadata reports uncompressed size exceeding maximum")

	// ErrUnexpectedStatus is returned when an HTTP download request
	// receives a response status code other than 200 OK.
	ErrUnexpectedStatus = errors.New("unexpected HTTP status")

	// ErrArchiveTooLarge is returned when the downloaded ZIP exceeds its size limit.
	ErrArchiveTooLarge = errors.New("downloaded archive exceeds size limit")
)

// downloadToTempZip streams url to a temporary file within timeout and
// maxBytes. It requires HTTP 200 and checks both the reported length and
// the bytes received. It returns the open file and its size in bytes.
// The caller closes and removes the file.
func downloadToTempZip(
	ctx context.Context, client *http.Client, url string, timeout time.Duration, maxBytes int64,
) (*os.File, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("create request: %w", err)
	}

	req.Header.Set("User-Agent", userAgent)

	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("download archive: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("%w:%s", ErrUnexpectedStatus, resp.Status)
	}

	if resp.ContentLength > maxBytes {
		return nil, 0, fmt.Errorf("%w of %d bytes (Content-Length: %d)", ErrArchiveTooLarge, maxBytes, resp.ContentLength)
	}

	zipFile, err := os.CreateTemp("", "ReleasableAircraft-*.zip")
	if err != nil {
		return nil, 0, fmt.Errorf("create temporary zip: %w", err)
	}

	// Read one extra byte to distinguish an oversized response from one at the limit.
	zipSize, err := io.Copy(zipFile, io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		removeTempFile(zipFile)

		return nil, 0, fmt.Errorf("save archive: %w", err)
	}

	if zipSize > maxBytes {
		removeTempFile(zipFile)

		return nil, 0, fmt.Errorf("%w of %d bytes", ErrArchiveTooLarge, maxBytes)
	}

	return zipFile, zipSize, nil
}

// findZipEntry returns the entry with the exact name in zipFile. The
// archive must remain open when the caller reads the entry. A missing entry
// returns [ErrFileNotInArchive], and a directory returns [ErrFileIsADirectory].
func findZipEntry(zipFile *os.File, zipSize int64, name string) (*zip.File, error) {
	zipReader, err := zip.NewReader(zipFile, zipSize)
	if err != nil {
		return nil, fmt.Errorf("open zip archive: %w", err)
	}

	for _, file := range zipReader.File {
		if file.Name == name {
			if file.FileInfo().IsDir() {
				return nil, fmt.Errorf("%w:%s", ErrFileIsADirectory, name)
			}

			return file, nil
		}
	}

	return nil, fmt.Errorf("%w:%s", ErrFileNotInArchive, name)
}

// UpdateResult describes the newly committed snapshot and its optional log.
type UpdateResult struct {
	// Records is the number of FAA data rows in the resulting snapshot.
	Records int64
	// LogPath is the intended absolute path of the optional log. It may
	// accompany an error when the database committed before publication failed.
	LogPath string
}

// Updater refreshes SQLite snapshots using the supplied HTTP client and logger.
type Updater struct {
	client *http.Client
	logger *slog.Logger
}

// NewUpdater returns an updater that retains client and logger. Both must
// be non-nil. Construct an updater before calling [Updater.Update].
func NewUpdater(client *http.Client, logger *slog.Logger) *Updater {
	return &Updater{client: client, logger: logger}
}

// Update downloads the FAA archive from url and refreshes the SQLite file
// at destination. Identical input keeps the current snapshot. If logChanges
// is true, Update writes a timestamped JSON Lines log in the working directory.
// A log publication error can accompany a committed database and a populated
// result. The next update of that database can retry publication.
func (updater *Updater) Update(ctx context.Context, url, destination string, logChanges bool) (UpdateResult, error) {
	started := time.Now()

	path, err := filepath.Abs(destination)
	if err != nil {
		return UpdateResult{}, fmt.Errorf("resolve SQLite database %q: %w", destination, err)
	}

	var logDir string
	if logChanges {
		logDir, err = os.Getwd()
		if err != nil {
			return UpdateResult{}, fmt.Errorf("resolve transaction log directory: %w", err)
		}
	}

	database, err := updater.openUpdateDatabase(ctx, path)
	if err != nil {
		return UpdateResult{}, err
	}
	defer func() { _ = database.Close() }()

	source, err := updater.downloadSnapshot(ctx, url)
	if err != nil {
		return UpdateResult{}, err
	}
	defer removeTempFile(source.file)

	prepared, err := updater.refreshDatabase(ctx, database, source, logDir, started)
	if err != nil {
		return UpdateResult{}, fmt.Errorf("refresh SQLite database %q: %w", path, err)
	}

	result := UpdateResult{Records: source.records, LogPath: prepared.finalPath}
	if prepared.finalPath != "" {
		updater.logger.InfoContext(ctx, "publishing transaction log", "path", prepared.finalPath)

		if err := updater.finishPendingLog(ctx, database, prepared); err != nil {
			return result, fmt.Errorf("database %q was updated; transaction log is pending at %q for %q: %w",
				path, prepared.tempPath, prepared.finalPath, err)
		}
	}

	return result, nil
}

// openUpdateDatabase returns a handle configured for immediate write
// transactions and recovers any pending log. The caller closes the handle.
func (updater *Updater) openUpdateDatabase(ctx context.Context, path string) (*sql.DB, error) {
	database, err := sql.Open("sqlite", sqliteDSN(path, "rwc", "immediate"))
	if err != nil {
		return nil, fmt.Errorf("open SQLite database %q: %w", path, err)
	}

	database.SetMaxOpenConns(1)

	// Recover a committed log before attempting a new download. Keep opening a
	// missing database lazy so a failed download does not create a file.
	if _, err := os.Stat(path); err == nil {
		if err := updater.finishPendingLog(ctx, database, pendingLog{}); err != nil {
			_ = database.Close()

			return nil, fmt.Errorf("recover previous transaction log: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		_ = database.Close()

		return nil, fmt.Errorf("inspect SQLite database %q: %w", path, err)
	}

	return database, nil
}

// normalizedSnapshot describes a temporary normalized CSV and its data row count.
type normalizedSnapshot struct {
	file    *os.File
	records int64
	// digest is the hex-encoded SHA-256 of the normalized CSV, including the header.
	digest string
}

// downloadSnapshot extracts and hashes the normalized master CSV from url.
// The returned temporary file is positioned at EOF. The caller closes and removes it.
func (updater *Updater) downloadSnapshot(ctx context.Context, url string) (normalizedSnapshot, error) {
	updater.logger.InfoContext(ctx, "downloading FAA registration archive")

	zipFile, zipSize, err := downloadToTempZip(ctx, updater.client, url, downloadTimeout, maxArchiveSize)
	if err != nil {
		return normalizedSnapshot{}, err
	}
	defer removeTempFile(zipFile)

	masterEntry, err := findZipEntry(zipFile, zipSize, registrationDataFile)
	if err != nil {
		return normalizedSnapshot{}, err
	}

	source, err := os.CreateTemp("", "faadb-MASTER-*.csv")
	if err != nil {
		return normalizedSnapshot{}, fmt.Errorf("create temporary CSV: %w", err)
	}

	updater.logger.InfoContext(ctx, "extracting and normalizing FAA registrations")

	hash := sha256.New()

	records, err := extractNormalized(ctx, masterEntry, io.MultiWriter(source, hash))
	if err != nil {
		removeTempFile(source)

		return normalizedSnapshot{}, err
	}

	return normalizedSnapshot{file: source, records: records, digest: hex.EncodeToString(hash.Sum(nil))}, nil
}

// removeTempFile closes and removes a temporary file on a best-effort basis.
func removeTempFile(file *os.File) {
	_ = file.Close()
	_ = os.Remove(file.Name())
}
