package faafile_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pierow2k/faadb/cmd/loadcmd"
	"github.com/pierow2k/faadb/internal/faafile"
)

func TestFindByNNumber(t *testing.T) {
	t.Parallel()

	const tailNumber = "733Tb"

	filename := loadSearchFixture(t, tailNumber)
	fixtureExec(t, filename, `UPDATE MASTER SET STREET2 = NULL WHERE ID = 1`)

	t.Run("exact record", func(t *testing.T) {
		t.Parallel()

		matches, err := faafile.FindByNNumber(t.Context(), filename, "n733tB", true)
		if err != nil {
			t.Fatal(err)
		}

		want := faafile.Record{
			NNumber: tailNumber, SerialNumber: "SERIAL", MfrMdlCode: "0012345", EngMfrMdl: "00004",
			YearMfr: "2001", TypeRegistrant: "1", Name: "Registrant", Street: "Main Street",
			City: "City", State: "NY", ZipCode: "00123", Region: "E", County: "007", Country: "US",
			LastActionDate: "20200101", CertIssueDate: "20200102", Certification: "CERT",
			TypeAircraft: "4", TypeEngine: "5", StatusCode: "V", ModeSCode: "00000001",
			FractOwner: "N", AirWorthDate: "20200103", OtherNames: [5]string{"First", "Second", "Third", "Fourth", "Fifth"},
			ExpirationDate: "20300101", UniqueID: "00001234", KitMfr: "Maker", KitModel: "Model", ModeSCodeHex: "000ABC",
		}
		if !slices.Equal(matches, []faafile.Record{want}) {
			t.Errorf("got %+v, want %+v", matches, want)
		}
	})

	tests := []struct {
		name  string
		term  string
		exact bool
		want  []string
	}{
		{name: "substring in import order", term: "733t", want: []string{tailNumber, "0733TA"}},
		{name: "exact without prefix", term: "733tb", exact: true, want: []string{tailNumber}},
		{name: "exact rejects substrings", term: "N733T", exact: true},
		{name: "literal percent", term: "%"},
		{name: "literal underscore", term: "_"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			matches, err := faafile.FindByNNumber(t.Context(), filename, test.term, test.exact)
			if err != nil {
				t.Fatal(err)
			}

			numbers := make([]string, 0, len(matches))
			for _, match := range matches {
				numbers = append(numbers, match.NNumber)
			}

			if !slices.Equal(numbers, test.want) {
				t.Errorf("got %v, want %v", numbers, test.want)
			}
		})
	}
}

func TestFindByNNumberDatabaseErrors(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.sqlite")
	incompatible := filepath.Join(dir, "incompatible.sqlite")
	fixtureExec(t, incompatible, `CREATE TABLE MASTER (ID INTEGER PRIMARY KEY, "N-NUMBER" TEXT)`)

	for _, filename := range []string{missing, incompatible} {
		_, err := faafile.FindByNNumber(t.Context(), filename, "12345", true)
		if err == nil || !strings.Contains(err.Error(), strconv.Quote(filename)) {
			t.Errorf("got error %v, want an error containing %q", err, filename)
		}
	}

	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stat after failed lookup: got %v, want file to be absent", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := faafile.FindByNNumber(ctx, incompatible, "12345", true); !errors.Is(err, context.Canceled) {
		t.Errorf("got error %v, want context.Canceled", err)
	}
}

func loadSearchFixture(t *testing.T, tailNumber string) string {
	t.Helper()

	dir := t.TempDir()
	csvPath := filepath.Join(dir, "MASTER.txt")
	dbPath := filepath.Join(dir, "registrations #% .sqlite")
	fullRow := []string{
		tailNumber, "SERIAL", "0012345", "00004", "2001", "1",
		"Registrant", "Main Street", "Suite", "City", "NY", "00123", "E", "007", "US",
		"20200101", "20200102", "CERT", "4", "5", "V", "00000001", "N", "20200103",
		"First", "Second", "Third", "Fourth", "Fifth", "20300101", "00001234", "Maker", "Model", "000ABC",
	}
	secondRow := make([]string, len(fullRow))
	secondRow[0] = "0733TA"
	header := make([]string, len(fullRow))
	header[0] = "N-NUMBER"

	var data bytes.Buffer

	writer := csv.NewWriter(&data)
	if err := writer.WriteAll([][]string{header, fullRow, secondRow}); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(csvPath, data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	loadcmd.LoadCMD.SetArgs([]string{"--csv", csvPath, "--db", dbPath})
	t.Cleanup(func() { loadcmd.LoadCMD.SetArgs(nil) })

	if err := loadcmd.LoadCMD.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}

	return dbPath
}

func fixtureExec(t *testing.T, filename, query string) {
	t.Helper()

	database, err := sql.Open("sqlite", filename)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()

	if _, err := database.ExecContext(t.Context(), query); err != nil {
		t.Fatal(err)
	}
}
