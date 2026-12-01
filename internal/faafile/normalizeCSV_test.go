package faafile //nolint:testpackage // Exercises cancellation and write failures in the streaming normalizer.

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

var errNormalizeOutput = errors.New("test CSV output unavailable")

type failingCSVOutput struct{}

func (failingCSVOutput) Write([]byte) (int, error) {
	return 0, errNormalizeOutput
}

func TestNormalizeCSVReportsCancellation(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	rows, err := normalizeCSV(ctx, strings.NewReader("N-NUMBER\n100AA\n"), io.Discard)
	if rows != 0 || !errors.Is(err, context.Canceled) {
		t.Errorf("normalizeCSV = (%d rows, %v), want zero rows and cancellation", rows, err)
	}
}

func TestNormalizeCSVReportsBufferedWriteFailure(t *testing.T) {
	t.Parallel()

	rows, err := normalizeCSV(t.Context(), strings.NewReader("N-NUMBER\n100AA\n"), failingCSVOutput{})
	if rows != 1 || !errors.Is(err, errNormalizeOutput) {
		t.Errorf("normalizeCSV = (%d rows, %v), want one processed row and the output error", rows, err)
	}
}
