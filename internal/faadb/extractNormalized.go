package faadb

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// validateEntrySize checks if the ZIP entry's uncompressed size is within limits.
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

// atomicFileWriter manages atomic file writes using a temporary file.
type atomicFileWriter struct {
	file      *os.File
	tempPath  string
	installed bool
}

// newAtomicFileWriter creates a new atomic file writer in the specified directory.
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

// Install syncs data to disk, closes the file, and atomically renames to destination.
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

// Cleanup closes the file and removes the temporary file if not installed.
func (w *atomicFileWriter) Cleanup() {
	_ = w.file.Close()
	if !w.installed {
		_ = os.Remove(w.tempPath)
	}
}

// checkSizeLimit verifies the reader didn't exceed the maximum allowed bytes.
func checkSizeLimit(limited *io.LimitedReader, name string, maxSize int64) error {
	if limited.N == 0 {
		return fmt.Errorf("%w: %s exceeds %d bytes", ErrSizeLimitReached, name, maxSize)
	}

	return nil
}

// extractNormalized extracts entry from a zip archive, normalizes its
// CSV content, and writes the result to destination. The write is atomic:
// output is first written to a temporary file, then renamed to destination
// only after successful completion. The maxSize parameter limits the
// maximum uncompressed bytes to read from the entry.
func extractNormalized(ctx context.Context, entry *zip.File, destination string, maxSize int64) (int64, error) {
	if err := validateEntrySize(entry, maxSize); err != nil {
		return 0, err
	}

	src, err := entry.Open()
	if err != nil {
		return 0, fmt.Errorf("open %s: %w", entry.Name, err)
	}
	defer func() { _ = src.Close() }()

	destinationDir := filepath.Dir(destination)
	if err := os.MkdirAll(destinationDir, destinationDirPerms); err != nil {
		return 0, fmt.Errorf("create destination directory: %w", err)
	}

	writer, err := newAtomicFileWriter(destinationDir)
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

	if err := writer.Install(destination); err != nil {
		return 0, fmt.Errorf("install normalized %s: %w", entry.Name, err)
	}

	return records, nil
}
