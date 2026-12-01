package faafile

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// ErrSizeDifferenceTooLarge is returned when the new file's size differs
// from an existing file beyond the allowed threshold.
var ErrSizeDifferenceTooLarge = errors.New(
	"file size difference exceeds threshold",
)

// abs64 returns the absolute value of n. It handles the edge case of
// math.MinInt64 correctly by returning a positive value, matching the
// behavior of the standard library's math.Abs for float64.
func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}

	return n
}

// validateSizeChange checks if an existing file at destination differs in size
// from the new file by more than maxPercent. Returns nil if destination doesn't
// exist or if maxPercent is negative (validation disabled).
func validateSizeChange(existingSize, newSize int64, maxPercent float64) error {
	const fullPercentage = 100

	if maxPercent < 0 {
		return nil
	}

	if existingSize == 0 {
		return nil // Can't compute percentage of zero
	}

	diff := abs64(newSize - existingSize)
	percentDiff := (float64(diff) / float64(existingSize)) * fullPercentage

	if percentDiff > maxPercent {
		return fmt.Errorf(
			"%w: existing=%d bytes, new=%d bytes, diff=%.2f%% (max=%.2f%%)",
			ErrSizeDifferenceTooLarge,
			existingSize,
			newSize,
			percentDiff,
			maxPercent,
		)
	}

	return nil
}

// getExistingSize returns the size in bytes of the file at path.
// If the file does not exist, it returns 0 with a nil error, allowing
// callers to treat "no existing file" as a zero-size baseline for
// comparison. Returns an error for any other stat failure (e.g.,
// permission denied, path is a directory).
func getExistingSize(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}

		return 0, fmt.Errorf("stat existing file: %w", err)
	}

	return info.Size(), nil
}

// validateEntrySize checks if the ZIP entry's uncompressed size is within
// the specified maximum. Returns an error if maxSize is negative (invalid)
// or if the entry exceeds the limit. Returns nil if the entry size is
// acceptable.
func validateEntrySize(entry *zip.File, maxSize int64) error {
	if maxSize < 0 || entry.UncompressedSize64 > uint64(maxSize) {
		return fmt.Errorf(
			"%w: %s is larger than %d bytes",
			ErrUncompressedMetaMax,
			entry.Name,
			entry.UncompressedSize64,
		)
	}

	return nil
}

// atomicFileWriter implements atomic file writes using a temporary file.
// Data is first written to a temporary file, then atomically renamed to
// the final destination via Install. This ensures readers never see
// a partially-written file. Callers must call Cleanup (typically via
// defer) to remove the temporary file if Install is not called.
type atomicFileWriter struct {
	file      *os.File
	tempPath  string
	installed bool
}

// newAtomicFileWriter creates a new atomic file writer in the specified
// directory. The temporary file is created in the same directory as the
// intended destination to ensure atomic rename works (os.Rename requires
// both paths to be on the same filesystem). The temporary file uses the
// pattern ".MASTER-*.tmp" to distinguish it from regular files.
func newAtomicFileWriter(dir string) (*atomicFileWriter, error) {
	file, err := os.CreateTemp(dir, ".MASTER-*.tmp")
	if err != nil {
		return nil, fmt.Errorf("create temporary output: %w", err)
	}

	return &atomicFileWriter{
		file:     file,
		tempPath: file.Name(),
	}, nil
}

// Install makes the written data visible at the destination path. It performs
// three steps in sequence: syncs all data to disk for durability, closes the
// file handle, and renames the temporary file to the final destination.
// The rename is atomic on POSIX systems, ensuring readers never see a
// partially-written file. After Install succeeds, Cleanup becomes a no-op.
// Returns an error if sync, close, or rename fails.
func (w *atomicFileWriter) Install(destination string) error {
	if err := w.file.Sync(); err != nil {
		return fmt.Errorf("file sync failed:%w", err)
	}

	if err := w.file.Close(); err != nil {
		return fmt.Errorf("failed closing file:%w", err)
	}

	if err := os.Rename(w.tempPath, destination); err != nil {
		return fmt.Errorf("failed renaming file:%w", err)
	}

	w.installed = true

	return nil
}

// Cleanup releases resources associated with the writer. It closes the
// file handle (idempotent, safe to call multiple times) and removes the
// temporary file if Install was not successfully called. This method is
// designed to be called via defer immediately after newAtomicFileWriter.
// If Install succeeds before Cleanup runs, the temporary file will have
// already been renamed to the destination, and Cleanup will simply close
// the already-closed file handle without attempting to remove anything.
func (w *atomicFileWriter) Cleanup() {
	_ = w.file.Close()
	if !w.installed {
		_ = os.Remove(w.tempPath)
	}
}

// checkSizeLimit verifies that an io.LimitedReader did not exhaust its read
// limit, indicating the source data exceeded the expected maximum. The caller
// should initialize the LimitedReader with N = maxSize + 1 so that after
// reading exactly maxSize bytes, N remains positive. If N reaches zero, the
// source was larger than maxSize and was truncated by the LimitedReader.
// Returns ErrSizeLimitReached wrapped with context if the limit was exceeded.
func checkSizeLimit(limited *io.LimitedReader, name string, maxSize int64) error {
	if limited.N == 0 {
		return fmt.Errorf("%w: %s exceeds %d bytes", ErrSizeLimitReached, name, maxSize)
	}

	return nil
}

// prepareDestination sets up the directory and temporary file for extraction.
// It returns an atomic writer, the size of any existing file at destination
// (for validation), and any error encountered during setup.
func prepareDestination(destination string) (*atomicFileWriter, int64, error) {
	destinationDir := filepath.Dir(destination)
	if err := os.MkdirAll(destinationDir, destinationDirPerms); err != nil {
		return nil, 0, fmt.Errorf("create destination directory: %w", err)
	}

	existingSize, err := getExistingSize(destination)
	if err != nil {
		return nil, 0, err
	}

	writer, err := newAtomicFileWriter(destinationDir)
	if err != nil {
		return nil, 0, err
	}

	return writer, existingSize, nil
}

// extractNormalized extracts entry from a zip archive, normalizes its
// CSV content, and writes the result to destination. The write is atomic.
// maxSize limits uncompressed bytes. maxSizeDiffPercent validates that
// existing files aren't replaced by files differing in size by more than
// this percentage (negative to disable).
func extractNormalized(
	ctx context.Context,
	entry *zip.File,
	destination string,
	maxSize int64,
	maxSizeDiffPercent float64,
) (int64, error) {
	if err := validateEntrySize(entry, maxSize); err != nil {
		return 0, err
	}

	src, err := entry.Open()
	if err != nil {
		return 0, fmt.Errorf("open %s: %w", entry.Name, err)
	}
	defer func() { _ = src.Close() }()

	writer, existingSize, err := prepareDestination(destination)
	if err != nil {
		return 0, err
	}
	defer writer.Cleanup()

	limited := &io.LimitedReader{R: src, N: maxSize + 1}

	records, err := normalizeCSV(ctx, limited, writer.file)
	if err != nil {
		return 0, fmt.Errorf("normalize %s: %w", entry.Name, err)
	}

	if err := checkSizeLimit(limited, entry.Name, maxSize); err != nil {
		return 0, err
	}

	// Validate size change before atomic install
	newSize, err := getExistingSize(writer.tempPath)
	if err != nil {
		return 0, fmt.Errorf("stat temp file: %w", err)
	}

	if err := validateSizeChange(existingSize, newSize, maxSizeDiffPercent); err != nil {
		return 0, err
	}

	if err := writer.Install(destination); err != nil {
		return 0, fmt.Errorf("install normalized %s: %w", entry.Name, err)
	}

	return records, nil
}
