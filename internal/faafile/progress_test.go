package faafile_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pierow2k/faadb/cmd"
)

const (
	progressDBPath = "progress.sqlite"
	databaseFlag   = "--db"
	searchCommand  = "search"
	updateStarted  = "starting database update"
	downloading    = "downloading FAA registration archive"
)

type progressMessage struct {
	Message string `json:"msg"`
	Level   string `json:"level"`
	Path    string `json:"path"`
	Records int64  `json:"aircraft records"` //nolint:tagliatelle // Matches the existing log field name.
}

func TestCommandTreesKeepSearchFlagsAndOutputSeparate(t *testing.T) {
	t.Parallel()

	const (
		firstNumber  = "100AA"
		secondNumber = "200AA"
	)

	dir := t.TempDir()
	firstDB := filepath.Join(dir, "first.sqlite")
	secondDB := filepath.Join(dir, "second.sqlite")

	updateFixture(t, firstDB, false, fixtureRow("00000001", firstNumber))
	updateFixture(t, secondDB, false, fixtureRow("00000002", secondNumber))

	logger := slog.New(slog.DiscardHandler)
	first := cmd.New(http.DefaultClient, logger)
	second := cmd.New(http.DefaultClient, logger)

	var jsonOutput, textOutput bytes.Buffer

	first.SetOut(&jsonOutput)
	first.SetArgs([]string{searchCommand, databaseFlag, firstDB, "--json", "--exact", firstNumber})
	second.SetOut(&textOutput)
	second.SetArgs([]string{searchCommand, databaseFlag, secondDB, "--text", "200"})

	if err := first.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}

	if err := second.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}

	if !json.Valid(jsonOutput.Bytes()) || !strings.Contains(jsonOutput.String(), firstNumber) {
		t.Errorf("first search should return %s as JSON, got %q", firstNumber, &jsonOutput)
	}

	if json.Valid(textOutput.Bytes()) || !strings.Contains(textOutput.String(), secondNumber) {
		t.Errorf("second search should return %s as text, got %q", secondNumber, &textOutput)
	}
}

//nolint:paralleltest // Transaction logs use the process working directory.
func TestUpdateProgressMessages(t *testing.T) {
	initial := []string{updateStarted, downloading}
	loaded := append(slices.Clone(initial),
		"extracting and normalizing FAA registrations", "loading registrations into SQLite")

	tests := []struct {
		name     string
		withLog  bool
		fail     bool
		messages []string
	}{
		{
			name:     "without transaction log",
			messages: append(slices.Clone(loaded), "installing SQLite snapshot", "database updated"),
		},
		{
			name: "with transaction log", withLog: true,
			messages: append(slices.Clone(loaded), "preparing transaction log", "installing SQLite snapshot",
				"publishing transaction log", "database updated", "transaction log written"),
		},
		{name: "failed download", withLog: true, fail: true, messages: initial},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Chdir(t.TempDir())

			wantPath, err := filepath.Abs(progressDBPath)
			if err != nil {
				t.Fatal(err)
			}

			duringDownload, finished, err := captureCLIUpdate(t, test.withLog, test.fail)
			if (err != nil) != test.fail {
				t.Fatalf("unexpected command error: %v", err)
			}

			early := assertProgress(t, duringDownload, initial)
			if early[0].Path != wantPath {
				t.Errorf("start message path = %q, want %q", early[0].Path, wantPath)
			}

			all := assertProgress(t, finished, test.messages)
			if !test.fail && all[3].Records != 1 {
				t.Errorf("load message records = %d, want 1", all[3].Records)
			}

			for _, entry := range all {
				if entry.Message == "database updated" && entry.Path != wantPath {
					t.Errorf("success message path = %q, want %q", entry.Path, wantPath)
				}
			}
		})
	}
}

func captureCLIUpdate(t *testing.T, withLog, fail bool) (string, string, error) {
	t.Helper()

	var output bytes.Buffer

	logger := slog.New(slog.NewJSONHandler(&output, nil))

	reachedDownload := make(chan struct{})
	finishDownload := make(chan struct{})
	fixture := archiveClient(t, fixtureHeader, fixtureRow("00000001", "100AA"))
	client := &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		close(reachedDownload)

		select {
		case <-req.Context().Done():
			return nil, req.Context().Err()
		case <-finishDownload:
		}

		if fail {
			return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: http.NoBody}, nil
		}

		return fixture.Transport.RoundTrip(req)
	})}

	command := cmd.New(client, logger)
	command.SetArgs([]string{"update", databaseFlag, progressDBPath, "--transaction-log=" + strconv.FormatBool(withLog)})
	command.SetOut(io.Discard)
	command.SetErr(io.Discard)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- command.ExecuteContext(ctx) }()

	select {
	case <-reachedDownload:
	case err := <-done:
		t.Fatalf("update finished before reaching the download: %v", err)
	case <-ctx.Done():
		t.Fatalf("update did not reach the download: %v", <-done)
	}

	// The HTTP transport stays blocked while we capture the messages emitted so far.
	duringDownload := output.String()

	close(finishDownload)

	err := <-done

	return duringDownload, output.String(), err
}

func assertProgress(t *testing.T, output string, want []string) []progressMessage {
	t.Helper()

	entries := make([]progressMessage, 0, len(want))
	names := make([]string, 0, len(want))
	decoder := json.NewDecoder(strings.NewReader(output))

	for {
		var entry progressMessage

		err := decoder.Decode(&entry)
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			t.Fatal(err)
		}

		if entry.Level != "INFO" {
			t.Errorf("unexpected log level %q for %q", entry.Level, entry.Message)
		}

		entries = append(entries, entry)
		names = append(names, entry.Message)
	}

	if !slices.Equal(names, want) {
		t.Fatalf("progress messages = %q, want %q", names, want)
	}

	return entries
}
