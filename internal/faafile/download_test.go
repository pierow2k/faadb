package faafile //nolint:testpackage // Tests need small private download budgets.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

type downloadTransport func(*http.Request) (*http.Response, error)

func (transport downloadTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

type stalledDownload <-chan struct{}

func (body stalledDownload) Read([]byte) (int, error) {
	<-body

	return 0, context.DeadlineExceeded
}

//nolint:paralleltest // These tests use a private TMPDIR to check download cleanup.
func TestArchiveDownloadLimits(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)

	const maxBytes = 4

	tests := []struct {
		name   string
		length int64
		body   io.Reader
		want   error
	}{
		{"oversized content length", maxBytes + 1, iotest.ErrReader(io.ErrClosedPipe), ErrArchiveTooLarge},
		{"unknown content length", -1, strings.NewReader("12345"), ErrArchiveTooLarge},
		{"underreported content length", 2, strings.NewReader("12345"), ErrArchiveTooLarge},
		{"exact limit", -1, strings.NewReader("1234"), nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := &http.Client{Transport: downloadTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode:    http.StatusOK,
					ContentLength: test.length,
					Body:          io.NopCloser(test.body),
				}, nil
			})}

			file, size, err := downloadToTempZip(t.Context(), client, "https://example.test/archive", time.Second, maxBytes)
			if file != nil {
				removeTempFile(file)
			}

			if !errors.Is(err, test.want) || (test.want == nil && size != maxBytes) {
				t.Errorf("download = (%d bytes, %v), want error %v", size, err, test.want)
			}

			assertNoDownloadFiles(t, dir)
		})
	}
}

func TestArchiveDownloadDeadline(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)

	const maxBytes = 4

	client := &http.Client{Transport: downloadTransport(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode:    http.StatusOK,
			ContentLength: -1,
			Body:          io.NopCloser(stalledDownload(req.Context().Done())),
		}, nil
	})}

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	_, _, err := downloadToTempZip(ctx, client, "https://example.test/archive", 20*time.Millisecond, maxBytes)
	if !errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		t.Errorf("download error = %v, parent context = %v", err, ctx.Err())
	}

	assertNoDownloadFiles(t, dir)
}

func assertNoDownloadFiles(t *testing.T, dir string) {
	t.Helper()

	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Errorf("temporary directory after download = (%v, %v), want empty", entries, err)
	}
}
