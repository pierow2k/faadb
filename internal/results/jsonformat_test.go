package results_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pierow2k/faadb/internal/faafile"
	"github.com/pierow2k/faadb/internal/results"
)

func TestJSONFormats(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		indent bool
	}{
		{"compact", false},
		{"indented", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			source := []faafile.Record{sampleRegistration(), {NNumber: "888X"}}

			data, err := results.ToJSON(source, test.indent)
			if err != nil {
				t.Fatal(err)
			}

			if indented := strings.Contains(data, "\n  {"); indented != test.indent {
				t.Errorf("indented output = %v, want %v", indented, test.indent)
			}

			assertJSONRegistrations(t, data)
		})
	}
}

func assertJSONRegistrations(t *testing.T, data string) {
	t.Helper()

	var records []results.JSONRecord

	if err := json.Unmarshal([]byte(data), &records); err != nil {
		t.Fatalf("decode registration JSON: %v", err)
	}

	want := []results.JSONRecord{
		{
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
			OtherNames:     []string{"First Owner", sampleFifthName},
		},
		{NNumber: "888X", OtherNames: []string{}},
	}
	if !reflect.DeepEqual(records, want) {
		t.Errorf("JSON records = %+v, want %+v", records, want)
	}

	for _, key := range []string{`"nNumber":`, `"zipCode":`, `"otherNames":`} {
		if !strings.Contains(data, key) {
			t.Errorf("JSON output is missing field %s", key)
		}
	}
}

func TestWriteJSONProducesCompactArrays(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name    string
		records []faafile.Record
		want    []string
	}{
		{"empty", nil, []string{}},
		{"populated", []faafile.Record{sampleRegistration()}, []string{sampleTailNumber}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var output bytes.Buffer

			if err := results.WriteJSON(&output, test.records); err != nil {
				t.Fatal(err)
			}

			var records []results.JSONRecord

			if err := json.Unmarshal(output.Bytes(), &records); err != nil {
				t.Fatal(err)
			}

			numbers := make([]string, 0, len(records))
			for _, record := range records {
				numbers = append(numbers, record.NNumber)
			}

			if records == nil || !slices.Equal(numbers, test.want) || strings.Contains(output.String(), "\n") {
				t.Errorf("expected a compact JSON array containing %q, got %s", test.want, &output)
			}
		})
	}
}
