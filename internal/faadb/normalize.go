package faadb

import (
	"bufio"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
)

func normalizeCSV(
	ctx context.Context,
	src io.Reader,
	dst io.Writer,
) (int64, error) {
	// Larger buffers can reduce system calls for a large file.
	reader := csv.NewReader(bufio.NewReaderSize(src, 1024*1024))

	// Safe because each record is completely processed before the next Read.
	reader.ReuseRecord = true

	bufferedWriter := bufio.NewWriterSize(dst, 1024*1024)
	writer := csv.NewWriter(bufferedWriter)

	header, err := reader.Read()
	if err != nil {
		return 0, fmt.Errorf("read CSV header: %w", err)
	}

	expectedFields := len(header)
	reader.FieldsPerRecord = expectedFields

	trimRecord(header)

	if err := writer.Write(header); err != nil {
		return 0, fmt.Errorf("write CSV header: %w", err)
	}

	var recordCount int64

	for lineNumber := 2; ; lineNumber++ {
		select {
		case <-ctx.Done():
			return recordCount, ctx.Err()
		default:
		}

		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return recordCount, fmt.Errorf(
				"read CSV record near line %d: %w",
				lineNumber,
				err,
			)
		}

		trimRecord(record)

		if err := writer.Write(record); err != nil {
			return recordCount, fmt.Errorf(
				"write CSV record near line %d: %w",
				lineNumber,
				err,
			)
		}

		recordCount++
	}

	writer.Flush()
	if err := writer.Error(); err != nil {
		return recordCount, fmt.Errorf("flush CSV writer: %w", err)
	}

	if err := bufferedWriter.Flush(); err != nil {
		return recordCount, fmt.Errorf("flush output buffer: %w", err)
	}

	return recordCount, nil
}

func trimRecord(record []string) {
	for i := range record {
		// This most closely matches removing padding before commas.
		record[i] = strings.TrimRight(record[i], " ")
	}
}
