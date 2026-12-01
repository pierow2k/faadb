package faafile

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
)

// ErrSizeDifferenceTooLarge reports a large change in the normalized CSV size.
var ErrSizeDifferenceTooLarge = errors.New("file size difference exceeds threshold")

// validateSizeChange compares normalized CSV sizes from successful imports.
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

// extractNormalized copies and normalizes MASTER.txt into a temporary file.
func extractNormalized(ctx context.Context, entry *zip.File, destination io.Writer) (int64, error) {
	if entry.UncompressedSize64 > uint64(maxMasterSize) {
		return 0, fmt.Errorf("%w: %s is larger than %d bytes", ErrUncompressedMetaMax, entry.Name, maxMasterSize)
	}

	src, err := entry.Open()
	if err != nil {
		return 0, fmt.Errorf("open %s: %w", entry.Name, err)
	}
	defer func() { _ = src.Close() }()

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
