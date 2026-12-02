package faafile_test

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/pierow2k/faadb/internal/faafile"
)

const masterEntryName = "MASTER.txt"

var errReadFixture = errors.New("test archive read failed")

func TestUpdateRejectsBadArchives(t *testing.T) {
	t.Parallel()

	const oversizedEntry = 301 << 20

	directory := zip.FileHeader{Name: masterEntryName}
	directory.SetMode(os.ModeDir | 0o700)

	const payload = "N-NUMBER\n100AA\n"

	corrupt := zip.FileHeader{
		Name:               masterEntryName,
		CRC32:              1,
		UncompressedSize64: uint64(len(payload)),
		CompressedSize64:   uint64(len(payload)),
	}

	tests := []struct {
		name string
		body io.Reader
		want error
	}{
		{"response read fails", iotest.ErrReader(errReadFixture), errReadFixture},
		{"invalid ZIP", strings.NewReader("not a ZIP archive"), zip.ErrFormat},
		{"missing MASTER.txt", rawZip(t, zip.FileHeader{Name: "OTHER.txt"}, ""), faafile.ErrFileNotInArchive},
		{"directory entry", rawZip(t, directory, ""), faafile.ErrFileIsADirectory},
		{
			"oversized metadata", rawZip(t, zip.FileHeader{Name: masterEntryName, UncompressedSize64: oversizedEntry}, ""),
			faafile.ErrUncompressedMetaMax,
		},
		{"CRC mismatch", rawZip(t, corrupt, payload), zip.ErrChecksum},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), faafile.DefaultDatabasePath)
			client := archiveBodyClient(test.body)

			_, err := newTestUpdater(client).Update(t.Context(), fixtureURL, path, false)
			if !errors.Is(err, test.want) {
				t.Errorf("update error = %v, want %v", err, test.want)
			}

			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("failed archive should leave database absent, stat error = %v", err)
			}
		})
	}
}

func TestUpdateRejectsIncompatibleDatabase(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		table string
		want  string
	}{
		{"unrelated database", "notes", "no MASTER table"},
		{"incompatible MASTER", "MASTER", "incompatible MASTER table"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), faafile.DefaultDatabasePath)
			// Table names come from the fixed test cases above.
			fixtureExec(t, path, "CREATE TABLE "+test.table+" (note TEXT); INSERT INTO "+test.table+" VALUES ('keep this')")

			client := archiveClient(t, fixtureHeader, fixtureRow("00000001", "100AA"))

			_, err := newTestUpdater(client).Update(t.Context(), fixtureURL, path, false)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("update error = %v, want %q", err, test.want)
			}

			assertExistingNote(t, path, test.table)
		})
	}
}

func assertExistingNote(t *testing.T, path, table string) {
	t.Helper()

	database, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()

	var note string

	if err := database.QueryRowContext(t.Context(), "SELECT note FROM "+table).Scan(&note); err != nil {
		t.Fatal(err)
	}

	if note != "keep this" {
		t.Errorf("existing table contained %q after failed update", note)
	}
}

func rawZip(t *testing.T, header zip.FileHeader, payload string) io.Reader {
	t.Helper()

	var archive bytes.Buffer

	writer := zip.NewWriter(&archive)

	entry, err := writer.CreateRaw(&header)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := io.WriteString(entry, payload); err != nil {
		t.Fatal(err)
	}

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	return &archive
}

func archiveBodyClient(body io.Reader) *http.Client {
	return &http.Client{Transport: fixtureTransport(func(_ *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(body)}, nil
	})}
}
