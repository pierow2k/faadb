// Package faafile provides utilities for working with FAA aircraft database
// files. It refreshes and queries a SQLite copy of the FAA Aircraft
// Registration Master File.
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
	maxArchiveSize  int64 = 256 << 20 // 256 MiB
	downloadTimeout       = 10 * time.Minute

	// maxMasterSize is the maximum expected file size of the uncompressed
	// registrationDataFile.
	maxMasterSize int64 = 300 << 20 // 300 MiB

	// maxPercentSizeDifference specifies the percentage difference between
	// the previous successful import and the downloaded file.
	maxPercentSizeDifference = 20

	// registrationDataFile is the file name of the Aircraft Registration Master File.
	registrationDataFile = "MASTER.txt"

	// userAgent is the HTTP User-Agent header sent with download requests.
	// Some servers reject requests with Go's default user agent, so this
	// mimics a common browser to ensure successful downloads.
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

// downloadToTempZip downloads a file from url to a temporary file and
// returns the opened file and its size. The caller is responsible for
// closing and removing the file when done.
//
// downloadToTempZip returns an error if the request cannot be created,
// the download fails, the server returns a non-200 status, or the
// file cannot be written to disk.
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

	// Write the archive to a temporary file instead of loading it into
	// memory. This avoids excessive memory consumption for large archives.
	zipFile, err := os.CreateTemp("", "ReleasableAircraft-*.zip")
	if err != nil {
		return nil, 0, fmt.Errorf("create temporary zip: %w", err)
	}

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

// findZipEntry searches zipFile for an entry matching name and returns
// the matching zip.File. It returns an error if the zip cannot be read,
// the entry is not found, or the entry is a directory.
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
	Records int64
	LogPath string
}

// Updater refreshes SQLite snapshots using the supplied HTTP client and logger.
type Updater struct {
	client *http.Client
	logger *slog.Logger
}

// NewUpdater creates an updater with the dependencies used for each refresh.
func NewUpdater(client *http.Client, logger *slog.Logger) *Updater {
	return &Updater{client: client, logger: logger}
}

// Update downloads and installs a fresh SQLite snapshot, optionally logging
// changes to the working directory. A log publish error after the commit
// leaves the prepared log available to the next update of the same database.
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

type normalizedSnapshot struct {
	file    *os.File
	records int64
	digest  string
}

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

func removeTempFile(file *os.File) {
	_ = file.Close()
	_ = os.Remove(file.Name())
}
