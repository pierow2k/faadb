package results_test

import (
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/pierow2k/faadb/internal/faafile"
	"github.com/pierow2k/faadb/internal/results"
)

const (
	sampleTailNumber = "733TB"
	sampleZIPCode    = "00123"
	sampleFifthName  = "Fifth Owner"
	sampleOwner      = "<Owner & Co>"
	sampleCity       = "Boston"
	sampleModeSHex   = "001ABC"
	secondTailNumber = "N888X"
)

func sampleRegistration() faafile.Record {
	return faafile.Record{
		NNumber:        sampleTailNumber,
		Name:           sampleOwner,
		City:           sampleCity,
		State:          "MA",
		ZipCode:        sampleZIPCode,
		County:         "025",
		Country:        "US",
		ModeSCode:      "00001234",
		ModeSCodeHex:   sampleModeSHex,
		TypeRegistrant: "1",
		YearMfr:        "2001",
		MfrMdlCode:     "0012345",
		TypeAircraft:   "4",
		ExpirationDate: "20300101",
		UniqueID:       "00000234",
		OtherNames:     [5]string{"First Owner", "", "", "", sampleFifthName},
	}
}

type resultWriter func(io.Writer, []faafile.Record) error

func TestTableFormats(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		write  resultWriter
		marker string
	}{
		{"color", results.WriteColorTable, "Record 1"},
		{"text", results.WriteTextTable, "Record 1"},
		{"CSV", results.WriteCSV, "Field,Value"},
		{"TSV", results.WriteTSV, "Field\tValue"},
		{"Markdown", results.WriteMarkdown, "| Field"},
		{"HTML", results.WriteHTML, `<table class="faafile-table">`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var output bytes.Buffer

			records := []faafile.Record{sampleRegistration(), {NNumber: secondTailNumber}}
			if err := test.write(&output, records); err != nil {
				t.Fatal(err)
			}

			rendered := output.String()

			markers := []string{test.marker, "N733TB", secondTailNumber, "Other Name 5", sampleFifthName, sampleZIPCode}
			for _, marker := range markers {
				if !strings.Contains(rendered, marker) {
					t.Errorf("rendered %s is missing %q", test.name, marker)
				}
			}
		})
	}
}

func TestHTMLFormatEscapesValues(t *testing.T) {
	t.Parallel()

	var output bytes.Buffer

	if err := results.WriteHTML(&output, []faafile.Record{sampleRegistration()}); err != nil {
		t.Fatal(err)
	}

	rendered := output.String()
	if !strings.Contains(rendered, "&lt;Owner &amp; Co&gt;") || strings.Contains(rendered, sampleOwner) {
		t.Error("HTML output must escape registration values")
	}
}

func TestBriefResults(t *testing.T) {
	t.Parallel()

	var output bytes.Buffer

	const owner = "Aviation, \"Inc.\"\nFlight Operations"

	records := []faafile.Record{sampleRegistration(), {NNumber: "n888x", Name: owner}, {}}
	if err := results.WriteBriefResults(&output, records); err != nil {
		t.Fatal(err)
	}

	got, err := csv.NewReader(&output).ReadAll()
	if err != nil {
		t.Fatal(err)
	}

	header := []string{
		"N-Number", "ModeSCode", "ModeSCodeHex", "TypeRegistrant", "Name",
		"City", "State", "Zip", "County", "Country", "YearMfr", "MfrMdlCode", "Type",
	}

	want := [][]string{
		header,
		{
			"N733TB", "00001234", sampleModeSHex, "1", sampleOwner, sampleCity, "MA", sampleZIPCode,
			"025", "US", "2001", "0012345", "4",
		},
		{"n888x", "", "", "", owner, "", "", "", "", "", "", "", ""},
		make([]string, len(header)),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("brief records = %q, want %q", got, want)
	}
}

var errWriteFixture = errors.New("test output unavailable")

type failingWriter struct {
	calls int
}

func (writer *failingWriter) Write(_ []byte) (int, error) {
	writer.calls++

	return 0, errWriteFixture
}

func TestResultWritersPropagateErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		write resultWriter
	}{
		{"color", results.WriteColorTable},
		{"text", results.WriteTextTable},
		{"CSV", results.WriteCSV},
		{"TSV", results.WriteTSV},
		{"Markdown", results.WriteMarkdown},
		{"HTML", results.WriteHTML},
		{"brief", results.WriteBriefResults},
		{"JSON", results.WriteJSON},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var output failingWriter

			records := []faafile.Record{sampleRegistration(), {NNumber: secondTailNumber}}
			if err := test.write(&output, records); !errors.Is(err, errWriteFixture) {
				t.Errorf("write error = %v, want %v", err, errWriteFixture)
			}

			if output.calls != 1 {
				t.Errorf("writes attempted after failure: got %d total writes, want 1", output.calls)
			}
		})
	}
}
