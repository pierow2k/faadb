// Package faadb provides utilities for working with FAA aircraft database
// files. It supports downloading, extracting, and normalizing CSV
// data from FAA ZIP archives, with a focus on the MASTER.txt aircraft
// registration database.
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

// bufferSize is the read/write buffer size used for CSV normalization.
// A 1 MiB buffer reduces system calls when processing large files.
const bufferSize = 1 << 20 // 1 MiB

// normalizeCSV reads CSV data from src, normalizes each record by trimming
// trailing spaces from field values, and writes the normalized output to dst.
// It returns the number of data records processed (excluding the header) and
// any error encountered.
//
// The function validates that each record has the same number of fields as
// the header. Context cancellation is supported and will stop processing early.
func normalizeCSV(
	ctx context.Context,
	src io.Reader,
	dst io.Writer,
) (int64, error) {
	// Use a buffered reader to reduce system calls when reading large files.
	reader := csv.NewReader(bufio.NewReaderSize(src, bufferSize))

	// Enable LazyQuotes to handle non-standard CSV formatting, such as
	// unquoted fields containing quote characters. This prevents the
	// "bare " in non-quoted-field" error.
	reader.LazyQuotes = true

	// ReuseRecord reduces memory allocations by reusing the record slice
	// between reads. This is safe because each record is fully processed
	// before the next Read call.
	reader.ReuseRecord = true

	// Use a buffered writer to reduce system calls when writing large files.
	bufferedWriter := bufio.NewWriterSize(dst, bufferSize)
	writer := csv.NewWriter(bufferedWriter)

	// Read and process the header row first.
	header, err := reader.Read()
	if err != nil {
		return 0, fmt.Errorf("read CSV header: %w", err)
	}

	// Set the expected field count based on the header.
	reader.FieldsPerRecord = len(header)

	// Normalize header fields in place.
	trimRecord(header)

	if err := writer.Write(header); err != nil {
		return 0, fmt.Errorf("write CSV header: %w", err)
	}

	// Process remaining records, starting from line 2 (line 1 is the header).
	recordCount, err := processRecords(ctx, reader, writer)
	if err != nil {
		return recordCount, err
	}

	// Flush the CSV writer to ensure all data is written to the buffered writer.
	writer.Flush()

	if err := writer.Error(); err != nil {
		return recordCount, fmt.Errorf("flush CSV writer: %w", err)
	}

	// Flush the buffered writer to ensure all data is written to dst.
	if err := bufferedWriter.Flush(); err != nil {
		return recordCount, fmt.Errorf("flush output buffer: %w", err)
	}

	return recordCount, nil
}

// processRecords iterates through CSV records from the reader, normalizes
// each record, and writes it to the writer. It returns the number of records
// processed and any error encountered.
//
// Context cancellation is checked before each record is processed.
func processRecords(
	ctx context.Context,
	reader *csv.Reader,
	writer *csv.Writer,
) (int64, error) {
	var recordCount int64

	// Process remaining records, starting from line 2 (line 1 is the header).
	for lineNumber := 2; ; lineNumber++ {
		// Check for context cancellation before processing each record.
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

		// Normalize record fields in place.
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

// trimRecord removes trailing spaces from each field in the record slice.
// The modification is performed in place to avoid additional allocations.
func trimRecord(record []string) {
	for i := range record {
		record[i] = strings.TrimRight(record[i], " ")
	}
}
