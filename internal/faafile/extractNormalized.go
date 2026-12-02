package faafile

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
)

// ErrSizeDifferenceTooLarge reports an import whose normalized CSV size is outside the allowed change.
var ErrSizeDifferenceTooLarge = errors.New("file size difference exceeds threshold")

// validateSizeChange rejects an increase or decrease greater than maxPercent
// of existingSize. Both sizes are in bytes. A zero existingSize skips the check.
func validateSizeChange(existingSize, newSize int64, maxPercent float64) error {
	if existingSize == 0 {
		return nil
	}

	diff := newSize - existingSize
	if diff < 0 {
		diff = -diff
	}

	const fullPercentage = 100

	percentDiff := float64(diff) / float64(existingSize) * fullPercentage
	if percentDiff > maxPercent {
		return fmt.Errorf(
			"%w: existing=%d bytes, new=%d bytes, diff=%.2f%% (max=%.2f%%)",
			ErrSizeDifferenceTooLarge, existingSize, newSize, percentDiff, maxPercent,
		)
	}

	return nil
}

// extractNormalized writes normalized CSV from entry to destination and returns
// the number of data rows. It checks both the reported uncompressed size and
// the bytes read against the extraction limit.
func extractNormalized(ctx context.Context, entry *zip.File, destination io.Writer) (int64, error) {
	if entry.UncompressedSize64 > uint64(maxMasterSize) {
		return 0, fmt.Errorf("%w: %s is larger than %d bytes", ErrUncompressedMetaMax, entry.Name, maxMasterSize)
	}

	src, err := entry.Open()
	if err != nil {
		return 0, fmt.Errorf("open %s: %w", entry.Name, err)
	}
	defer func() { _ = src.Close() }()

	// Reading one extra byte distinguishes an oversized entry from one at the limit.
	limited := &io.LimitedReader{R: src, N: maxMasterSize + 1}

	records, err := normalizeCSV(ctx, limited, destination)
	if limited.N == 0 {
		return 0, fmt.Errorf("%w: %s exceeds %d bytes", ErrSizeLimitReached, entry.Name, maxMasterSize)
	}

	if err != nil {
		return 0, fmt.Errorf("normalize %s: %w", entry.Name, err)
	}

	return records, nil
}
