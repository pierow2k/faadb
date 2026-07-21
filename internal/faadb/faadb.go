package faadb

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/114.0.0.0 Safari/537.36"

func DownloadMaster(ctx context.Context, url, destination string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}

	req.Header.Set("User-Agent", userAgent)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("download archive: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download archive: unexpected HTTP status %s", resp.Status)
	}

	// Store the compressed archive on disk rather than in memory.
	zipFile, err := os.CreateTemp("", "ReleasableAircraft-*.zip")
	if err != nil {
		return fmt.Errorf("create temporary zip: %w", err)
	}
	zipPath := zipFile.Name()
	defer os.Remove(zipPath)

	zipSize, err := io.Copy(zipFile, resp.Body)
	if err != nil {
		zipFile.Close()
		return fmt.Errorf("save archive: %w", err)
	}

	// *os.File implements io.ReaderAt, so it can be used directly by zip.NewReader.
	zr, err := zip.NewReader(zipFile, zipSize)
	if err != nil {
		zipFile.Close()
		return fmt.Errorf("open zip archive: %w", err)
	}
	defer zipFile.Close()

	var master *zip.File
	for _, file := range zr.File {
		if file.Name == "MASTER.txt" {
			master = file
			break
		}
	}

	if master == nil {
		return fmt.Errorf("MASTER.txt not found in archive")
	}

	if master.FileInfo().IsDir() {
		return fmt.Errorf("MASTER.txt is unexpectedly a directory")
	}

	// Optional protection against unexpectedly large output.
	const maxMasterSize = 300 << 20 // 300 MiB

	if master.UncompressedSize64 > maxMasterSize {
		return fmt.Errorf(
			"MASTER.txt is too large: %d bytes",
			master.UncompressedSize64,
		)
	}

	src, err := master.Open()
	if err != nil {
		return fmt.Errorf("open MASTER.txt: %w", err)
	}
	defer src.Close()

	dir := filepath.Dir(destination)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create destination directory: %w", err)
	}

	// Write atomically so an interrupted extraction does not leave a
	// partially written MASTER.txt at the final path.
	dst, err := os.CreateTemp(dir, ".MASTER-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary output: %w", err)
	}
	tmpDestination := dst.Name()

	committed := false
	defer func() {
		dst.Close()
		if !committed {
			os.Remove(tmpDestination)
		}
	}()

	// LimitReader also protects against incorrect or malicious ZIP metadata.
	written, err := io.Copy(
		dst,
		io.LimitReader(src, maxMasterSize+1),
	)
	if err != nil {
		return fmt.Errorf("extract MASTER.txt: %w", err)
	}
	if written > maxMasterSize {
		return fmt.Errorf("MASTER.txt exceeds %d bytes", maxMasterSize)
	}

	if err := dst.Close(); err != nil {
		return fmt.Errorf("close extracted file: %w", err)
	}

	// Windows requires removing an existing destination before Rename.
	if err := os.Remove(destination); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove old destination: %w", err)
	}

	if err := os.Rename(tmpDestination, destination); err != nil {
		return fmt.Errorf("install extracted file: %w", err)
	}

	committed = true
	return nil
}
