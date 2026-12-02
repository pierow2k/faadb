package faafile_test

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pierow2k/faadb/internal/faafile"
	"github.com/pierow2k/faadb/internal/server"
)

const (
	fixtureURL            = "https://example.invalid/registrations.zip"
	fixtureRegistrantName = "Registrant"
	fifthName             = "Fifth"
)

var fixtureHeader = []string{
	"\ufeffN-NUMBER", "SERIAL NUMBER", "MFR MDL CODE", "ENG MFR MDL", "YEAR MFR", "TYPE REGISTRANT",
	"NAME", "STREET", "STREET2", "CITY", "STATE", "ZIP CODE", "REGION", "COUNTY", "COUNTRY",
	"LAST ACTION DATE", "CERT ISSUE DATE", "CERTIFICATION", "TYPE AIRCRAFT", "TYPE ENGINE",
	"STATUS CODE", "MODE S CODE", "FRACT OWNER", "AIR WORTH DATE", "OTHER NAMES(1)", "OTHER NAMES(2)",
	"OTHER NAMES(3)", "OTHER NAMES(4)", "OTHER NAMES(5)", "EXPIRATION DATE", "UNIQUE ID",
	"KIT MFR", " KIT MODEL ", "MODE S CODE HEX", "",
}

func fixtureRow(id, number string) []string {
	row := make([]string, len(fixtureHeader)-1)
	row[0], row[6], row[30] = number, fixtureRegistrantName, id
	row[11], row[28] = "00123", fifthName

	return row
}

type fixtureTransport func(*http.Request) (*http.Response, error)

func (transport fixtureTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func archiveClient(t *testing.T, header []string, rows ...[]string) *http.Client {
	t.Helper()

	var archive bytes.Buffer

	writer := zip.NewWriter(&archive)

	entry, err := writer.Create("MASTER.txt")
	if err != nil {
		t.Fatal(err)
	}

	records := make([][]string, 1, 1+len(rows))

	records[0] = header
	for _, row := range rows {
		// Model the FAA export's blank trailing column.
		if len(row) == len(header)-1 && header[len(header)-1] == "" {
			row = append(slices.Clone(row), "")
		}

		records = append(records, row)
	}

	if err := csv.NewWriter(entry).WriteAll(records); err != nil {
		t.Fatal(err)
	}

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	return &http.Client{Transport: fixtureTransport(func(_ *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(bytes.NewReader(archive.Bytes())),
		}, nil
	})}
}

func newTestUpdater(client *http.Client) *faafile.Updater {
	return faafile.NewUpdater(client, slog.New(slog.DiscardHandler))
}

func updateFixture(t *testing.T, dbPath string, logging bool, rows ...[]string) faafile.UpdateResult {
	t.Helper()

	updater := newTestUpdater(archiveClient(t, fixtureHeader, rows...))

	result, err := updater.Update(t.Context(), fixtureURL, dbPath, logging)
	if err != nil {
		t.Fatal(err)
	}

	if result.Records != int64(len(rows)) {
		t.Fatalf("imported %d records, want %d", result.Records, len(rows))
	}

	return result
}

type loggedChange struct {
	Operation string          `json:"operation"`
	UniqueID  string          `json:"uniqueId"`
	Before    *faafile.Record `json:"before"`
	After     *faafile.Record `json:"after"`
}

func readFixtureLog(t *testing.T, path string) []loggedChange {
	t.Helper()

	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()

	var changes []loggedChange

	decoder := json.NewDecoder(file)

	for {
		var change loggedChange

		err := decoder.Decode(&change)
		if errors.Is(err, io.EOF) {
			return changes
		}

		if err != nil {
			t.Fatal(err)
		}

		changes = append(changes, change)
	}
}

//nolint:paralleltest // The working directory is process-wide.
func TestUpdateTransactionLog(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	unchanged := fixtureRow("00000001", "100AA")
	before := fixtureRow("00000002", "200AA")
	deleted, removed := fullRegistrationFixture("00000003", "300AA")
	started := time.Now()
	first := updateFixture(t, faafile.DefaultDatabasePath, true, deleted, before, unchanged)
	finished := time.Now()

	checkInitialLog(t, first.LogPath, unchanged[30], started, finished)

	router := server.New(false, faafile.DefaultDatabasePath)
	checkSearch(t, router, "200AA", true)

	after := fixtureRow("00000002", "201AA")
	added := fixtureRow("00000004", "400AA")
	next := updateFixture(t, faafile.DefaultDatabasePath, true, unchanged, after, added)
	changes := readFixtureLog(t, next.LogPath)
	checkRefreshLog(t, changes)

	if changes[1].Before == nil || *changes[1].Before != removed {
		t.Errorf("deleted registration = %+v, want %+v", changes[1].Before, removed)
	}

	checkSearch(t, router, "200AA", false)
	checkSearch(t, router, "201AA", true)

	repeat := updateFixture(t, faafile.DefaultDatabasePath, true, added, unchanged, after)
	if changes := readFixtureLog(t, repeat.LogPath); len(changes) != 0 {
		t.Fatalf("identical snapshot logged %d changes", len(changes))
	}

	quiet := updateFixture(t, faafile.DefaultDatabasePath, false, unchanged, after, added)
	if quiet.LogPath != "" {
		t.Fatalf("logging disabled but found path %q", quiet.LogPath)
	}

	if _, err := os.Stat("MASTER.txt"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary CSV persisted: %v", err)
	}
}

//nolint:paralleltest // Transaction logs use the process working directory.
func TestIdenticalUpdateKeepsSnapshotAndWritesEmptyLog(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	path := filepath.Join(dir, faafile.DefaultDatabasePath)
	first := fixtureRow("00000001", "733TA")
	second := fixtureRow("00000002", "733TB")
	updateFixture(t, path, false, first, second)

	page := lookupPage(t, path, "733T", false, 1, "")
	if page.NextCursor == "" {
		t.Fatal("expected a second page")
	}

	// An installed snapshot recreates MASTER and would drop this index.
	fixtureExec(t, path, `CREATE INDEX keep_on_unchanged ON MASTER (NAME)`)

	result := updateFixture(t, path, true, first, second)
	if result.LogPath == "" {
		t.Fatal("identical update did not produce the requested log")
	}

	if changes := readFixtureLog(t, result.LogPath); len(changes) != 0 {
		t.Fatalf("identical update logged %d changes", len(changes))
	}

	next := lookupPage(t, path, "733T", false, 1, page.NextCursor)
	if len(next.Records) != 1 || next.Records[0].UniqueID != second[30] {
		t.Errorf("previous cursor returned %+v, want the second registration", next)
	}

	fixtureExec(t, path, `DROP INDEX keep_on_unchanged`)
}

func checkInitialLog(t *testing.T, path, firstID string, started, finished time.Time) {
	t.Helper()

	workingDirectory, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	if filepath.Dir(path) != workingDirectory {
		t.Fatalf("log path %q is outside the working directory", path)
	}

	stamp, err := time.Parse("2006-01-02_15-04-05.000000000-0700",
		strings.TrimSuffix(filepath.Base(path), ".jsonl"))
	if err != nil || stamp.Before(started) || stamp.After(finished) {
		t.Fatalf("unexpected log timestamp %v, error %v", stamp, err)
	}

	initial := readFixtureLog(t, path)

	want := loggedChange{
		Operation: "added", UniqueID: firstID,
		After: &faafile.Record{
			NNumber: "100AA", Name: fixtureRegistrantName, ZipCode: "00123", UniqueID: firstID,
			OtherNames: [5]string{"", "", "", "", fifthName},
		},
	}
	if len(initial) != 3 || !reflect.DeepEqual(initial[0], want) {
		t.Fatalf("unexpected initial additions: %+v", initial)
	}
}

func checkRefreshLog(t *testing.T, changes []loggedChange) {
	t.Helper()

	type changeSummary struct {
		operation, uniqueID, oldNumber, newNumber string
	}

	expected := []changeSummary{
		{"modified", "00000002", "200AA", "201AA"},
		{"deleted", "00000003", "300AA", ""},
		{"added", "00000004", "", "400AA"},
	}

	actual := make([]changeSummary, 0, len(changes))
	for _, change := range changes {
		actual = append(actual, changeSummary{
			change.Operation, change.UniqueID, registrationNumber(change.Before), registrationNumber(change.After),
		})
	}

	if !slices.Equal(actual, expected) {
		t.Fatalf("got %+v, want %+v", actual, expected)
	}

	if names := changes[0].After.OtherNames; names != [5]string{"", "", "", "", fifthName} {
		t.Errorf("unexpected alternate names: %v", names)
	}
}

func registrationNumber(registration *faafile.Record) string {
	if registration == nil {
		return ""
	}

	return registration.NNumber
}

func checkSearch(t *testing.T, router http.Handler, number string, found bool) {
	t.Helper()

	response := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/search?exact=true&term="+number, nil)
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), number) != found {
		t.Errorf("lookup for %q returned status %d and %q, want found=%v", number, response.Code, response.Body, found)
	}
}

func TestUpdateRejectsInvalidSnapshot(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "custom #% database.sqlite")
	row := fixtureRow("00000001", "100AA")
	other := fixtureRow("00000002", "200AA")
	updateFixture(t, path, false, row, other)

	offline := &http.Client{Transport: fixtureTransport(func(_ *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: http.NoBody}, nil
	})}

	trailingValue := append(slices.Clone(other), "unexpected")
	blankID := fixtureRow("        ", "300AA")
	duplicateID := fixtureRow(row[30], "300AA")
	oversized := &http.Client{Transport: fixtureTransport(func(_ *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode:    http.StatusOK,
			ContentLength: 257 << 20,
			Body:          http.NoBody,
		}, nil
	})}

	badHeaders := slices.Clone(fixtureHeader)
	badHeaders[32] = "UNKNOWN MODEL"

	tests := []struct {
		name   string
		client *http.Client
		want   string
	}{
		{"download failure", offline, "unexpected HTTP status"},
		{"oversized download", oversized, "downloaded archive exceeds size limit"},
		{"missing column", archiveClient(t, badHeaders, row, other), "missing CSV column"},
		{"malformed row", archiveClient(t, fixtureHeader, row, other[:2]), "wrong number of fields"},
		{"nonempty trailing field", archiveClient(t, fixtureHeader, row, trailingValue), "unnamed column"},
		{"blank ID", archiveClient(t, fixtureHeader, row, blankID), "blank FAA unique ID"},
		{"duplicate ID", archiveClient(t, fixtureHeader, row, duplicateID), "UNIQUE constraint"},
		{"empty CSV", archiveClient(t, fixtureHeader), "no registration records"},
		{"large size change", archiveClient(t, fixtureHeader, row, other, row, other, row, other), "file size difference"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := newTestUpdater(test.client).Update(t.Context(), fixtureURL, path, false)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want an error containing %q", err, test.want)
			}

			matches, err := faafile.FindByNNumber(t.Context(), path, "100AA", true)
			if err != nil || len(matches) != 1 {
				t.Errorf("previous registration unavailable after failure: %v, %v", matches, err)
			}
		})
	}
}

//nolint:paralleltest // The working directory is process-wide.
func TestConcurrentLoggedUpdates(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	const (
		recordID = "00000006"
		original = "600AA"
	)

	path := filepath.Join(dir, faafile.DefaultDatabasePath)
	updateFixture(t, path, false, fixtureRow(recordID, original))

	type completedUpdate struct {
		result faafile.UpdateResult
		err    error
	}

	numbers := []string{"601AA", "602AA"}
	completed := make(chan completedUpdate, len(numbers))
	start := make(chan struct{})

	for _, number := range numbers {
		client := archiveClient(t, fixtureHeader, fixtureRow(recordID, number))

		go func() {
			<-start

			result, err := newTestUpdater(client).Update(t.Context(), fixtureURL, path, true)
			completed <- completedUpdate{result, err}
		}()
	}

	close(start)

	transitions := make(map[string]string, len(numbers))
	for range numbers {
		outcome := <-completed
		if outcome.err != nil {
			t.Error(outcome.err)

			continue
		}

		changes := readFixtureLog(t, outcome.result.LogPath)
		if len(changes) != 1 || changes[0].Operation != "modified" {
			t.Fatalf("unexpected concurrent changes: %+v", changes)
		}

		change := changes[0]
		transitions[registrationNumber(change.Before)] = registrationNumber(change.After)
	}

	first := transitions[original]

	last := transitions[first]
	if first == "" || last == "" || first == last {
		t.Fatalf("updates did not form a chain from the original data: %v", transitions)
	}

	checkSearch(t, server.New(false, path), last, true)
}
