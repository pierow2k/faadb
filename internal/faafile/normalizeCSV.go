package faafile

import (
	"bufio"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
)

// bufferSize reduces the number of reads and writes for large CSV files and change logs.
const bufferSize = 1 << 20 // 1 MiB

// normalizeCSV trims trailing ASCII spaces from src and writes the CSV to dst.
// Each data row must have as many fields as the header. The returned count
// excludes the header and can be partial on error.
func normalizeCSV(
	ctx context.Context,
	src io.Reader,
	dst io.Writer,
) (int64, error) {
	reader := csv.NewReader(bufio.NewReaderSize(src, bufferSize))

	// FAA fields can contain bare quotation marks.
	reader.LazyQuotes = true

	// The writer consumes each record before the reader reuses its slice.
	reader.ReuseRecord = true

	bufferedWriter := bufio.NewWriterSize(dst, bufferSize)
	writer := csv.NewWriter(bufferedWriter)

	header, err := reader.Read()
	if err != nil {
		return 0, fmt.Errorf("read CSV header: %w", err)
	}

	reader.FieldsPerRecord = len(header)

	trimRecord(header)

	if err := writer.Write(header); err != nil {
		return 0, fmt.Errorf("write CSV header: %w", err)
	}

	recordCount, err := processRecords(ctx, reader, writer)
	if err != nil {
		return recordCount, err
	}

	// Flush the CSV writer before flushing its destination buffer.
	writer.Flush()

	if err := writer.Error(); err != nil {
		return recordCount, fmt.Errorf("flush CSV writer: %w", err)
	}

	if err := bufferedWriter.Flush(); err != nil {
		return recordCount, fmt.Errorf("flush output buffer: %w", err)
	}

	return recordCount, nil
}

// processRecords writes trimmed rows after the header and returns the count
// accepted by writer, including on error. It checks ctx before each read.
func processRecords(
	ctx context.Context,
	reader *csv.Reader,
	writer *csv.Writer,
) (int64, error) {
	var recordCount int64

	// Count the header as the first CSV record for error messages.
	for lineNumber := 2; ; lineNumber++ {
		select {
		case <-ctx.Done():
			return recordCount, fmt.Errorf("processing interrupted: %w", ctx.Err())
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

	return recordCount, nil
}

// trimRecord removes trailing ASCII spaces from each field in place.
func trimRecord(record []string) {
	for i := range record {
		record[i] = strings.TrimRight(record[i], " ")
	}
}
