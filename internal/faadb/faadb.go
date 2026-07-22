// Package faadb provides utilities for working with FAA aircraft database
// files. It supports downloading, extracting, and normalizing CSV data
// from FAA ZIP archives, with a focus on the Aircraft Registration Master
// File.
package faadb

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

const (
	// destinationDirPerms is the permission mode used when creating
	// destination directories (rwxr-x---).
	destinationDirPerms os.FileMode = 0o750

	// maxMasterSize is the maximum expected file size of the uncompressed
	// registrationDataFile.
	maxMasterSize int64 = 300 << 20 // 300 MiB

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
)

// DownloadFAAData downloads the FAA aircraft database archive from url,
// extracts and normalizes the Aircraft Registration Master File, and saves
// the result to destination. The function performs an atomic install by
// writing to a temporary file first, then renaming it to destination only
// after successful processing.
//
// The ctx parameter allows cancellation of the download operation.
// The url parameter specifies the source ZIP archive location.
// The destination parameter specifies the output file path for the
// normalized Aircraft Registration Master File data.
//
// DownloadFAAData returns an error if any step in the download,
// extraction, normalization, or installation process fails.
func DownloadFAAData(ctx context.Context, url, destination string) (int64, error) {
	zipFile, zipSize, err := downloadToTempZip(ctx, url)
	if err != nil {
		return 0, err
	}
	defer func() {
		zipFile.Close()
		os.Remove(zipFile.Name())
	}()

	masterEntry, err := findZipEntry(zipFile, zipSize, registrationDataFile)
	if err != nil {
		return 0, err
	}

	records, err := extractNormalized(ctx, masterEntry, destination, maxMasterSize)
	if err != nil {
		return 0, err
	}

	return records, nil
}

// downloadToTempZip downloads a file from url to a temporary file and
// returns the opened file and its size. The caller is responsible for
// closing and removing the file when done.
//
// downloadToTempZip returns an error if the request cannot be created,
// the download fails, the server returns a non-200 status, or the
// file cannot be written to disk.
func downloadToTempZip(ctx context.Context, url string) (*os.File, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("create request: %w", err)
	}

	req.Header.Set("User-Agent", userAgent)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("download archive: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("%w:%s", ErrUnexpectedStatus, resp.Status)
	}

	// Write the archive to a temporary file instead of loading it into
	// memory. This avoids excessive memory consumption for large archives.
	zipFile, err := os.CreateTemp("", "ReleasableAircraft-*.zip")
	if err != nil {
		return nil, 0, fmt.Errorf("create temporary zip: %w", err)
	}

	zipSize, err := io.Copy(zipFile, resp.Body)
	if err != nil {
		zipFile.Close()

		return nil, 0, fmt.Errorf("save archive: %w", err)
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

// extractNormalized extracts entry from a zip archive, normalizes its
// CSV content, and writes the result to destination. The write is atomic:
// output is first written to a temporary file, then renamed to destination
// only after successful completion. The maxSize parameter limits the
// maximum uncompressed bytes to read from the entry.
//
// extractNormalized returns the number of records written and an error
// if the entry cannot be opened, exceeds maxSize, or if normalization
// or file operations fail.
func extractNormalized(ctx context.Context, entry *zip.File, destination string, maxSize int64) (int64, error) {
	// Validate uncompressed size against the limit using ZIP metadata.
	// The LimitedReader below provides a runtime safeguard if metadata
	// is inaccurate or tampered with.
	if maxSize < 0 || entry.UncompressedSize64 > uint64(maxSize) {
		return 0, fmt.Errorf(
			"%w:%s is larger than %d bytes",
			ErrUncompressedMetaMax,
			entry.Name,
			entry.UncompressedSize64,
		)
	}

	src, err := entry.Open()
	if err != nil {
		return 0, fmt.Errorf("open %s: %w", entry.Name, err)
	}
	defer src.Close()

	destinationDir := filepath.Dir(destination)
	if err := os.MkdirAll(destinationDir, destinationDirPerms); err != nil {
		return 0, fmt.Errorf("create destination directory: %w", err)
	}

	// Write normalized output to a temporary file in the destination
	// directory. This enables atomic installation via rename.
	dst, err := os.CreateTemp(destinationDir, ".MASTER-*.tmp")
	if err != nil {
		return 0, fmt.Errorf("create temporary output: %w", err)
	}

	tempPath := dst.Name()
	installed := false

	defer func() {
		_ = dst.Close()

		if !installed {
			_ = os.Remove(tempPath)
		}
	}()

	// Limit decompressed input to detect files that exceed maxSize.
	limited := &io.LimitedReader{R: src, N: maxSize + 1}

	// Normalize the CSV data and write to the temporary file.
	records, err := normalizeCSV(ctx, limited, dst)
	if err != nil {
		return 0, fmt.Errorf("normalize %s: %w", entry.Name, err)
	}

	// Reject the file if it reached the size limit during decompression.
	if limited.N == 0 {
		return 0, fmt.Errorf("%w:%s exceeds %d bytes", ErrSizeLimitReached, entry.Name, maxSize)
	}

	// Persist buffered data to disk before closing the file handle.
	if err := dst.Sync(); err != nil {
		return 0, fmt.Errorf("sync normalized %s: %w", entry.Name, err)
	}

	// Close the file handle before the atomic rename operation.
	if err := dst.Close(); err != nil {
		return 0, fmt.Errorf("close normalized %s: %w", entry.Name, err)
	}

	// Atomically install the normalized file to the destination path.
	if err := os.Rename(tempPath, destination); err != nil {
		return 0, fmt.Errorf("install normalized %s: %w", entry.Name, err)
	}

	installed = true

	return records, nil
}
