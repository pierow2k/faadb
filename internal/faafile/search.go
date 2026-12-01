// Package faafile provides utilities for working with FAA aircraft database
// files. It supports downloading, extracting, and normalizing CSV data
// from FAA ZIP archives, with a focus on the Aircraft Registration Master
// File.
package faafile

import (
	"encoding/csv"
	"fmt"
	"os"
	"strings"
)

// Record represents a single aircraft registration from the FAA Aircraft
// Registration Master File. Each field corresponds to a column in the
// FAA's published CSV format.
type Record struct {
	// NNumber is the aircraft registration number (tail number), e.g., "N12345".
	NNumber string
	// SerialNumber is the manufacturer's assigned serial number for the aircraft.
	SerialNumber string
	// MfrMdlCode is the FAA-assigned manufacturer model code.
	MfrMdlCode string
	// EngMfrMdl is the engine manufacturer and model designation.
	EngMfrMdl string
	// YearMfr is the year of manufacture as a four-digit string.
	YearMfr string
	// TypeRegistrant classifies the registrant type (e.g., Individual, Corporation).
	TypeRegistrant string
	// Name is the primary registrant's legal name.
	Name string
	// Street is the first line of the registrant's street address.
	Street string
	// Street2 is the second line of the registrant's street address, if applicable.
	Street2 string
	// City is the registrant's city of residence or business.
	City string
	// State is the registrant's two-letter state code.
	State string
	// ZipCode is the registrant's postal ZIP code.
	ZipCode string
	// Region is the FAA region code where the aircraft is registered.
	Region string
	// County is the registrant's county name.
	County string
	// Country is the registrant's three-letter country code.
	Country string
	// LastActionDate is the date of the most recent action on this record (YYYYMMDD).
	LastActionDate string
	// CertIssueDate is the date the certificate was issued (YYYYMMDD).
	CertIssueDate string
	// Certification is the type of airworthiness certification held.
	Certification string
	// TypeAircraft is the aircraft type classification code.
	TypeAircraft string
	// TypeEngine is the engine type classification code.
	TypeEngine string
	// StatusCode indicates the current registration status.
	StatusCode string
	// ModeSCode is the Mode S transponder decimal code.
	ModeSCode string
	// FractOwner indicates whether the aircraft has fractional ownership.
	FractOwner string
	// AirWorthDate is the date the airworthiness certificate was issued.
	AirWorthDate string
	// OtherNames contains up to four additional registrant names from the FAA record.
	// Only indices 0-3 are populated from the source file.
	OtherNames [5]string
	// ExpirationDate is the registration expiration date (YYYYMMDD).
	ExpirationDate string
	// UniqueID is the FAA-assigned unique identifier for this record.
	UniqueID string
	// KitMfr is the kit manufacturer name for amateur-built aircraft.
	KitMfr string
	// KitModel is the kit model designation for amateur-built aircraft.
	KitModel string
	// ModeSCodeHex is the Mode S transponder code in hexadecimal format.
	ModeSCodeHex string
}

// normalizeNNumber removes the leading 'N' or 'n' prefix from an aircraft
// N-Number. This standardizes N-Numbers for consistent comparison, as the
// FAA database stores numbers without the 'N' prefix in the first column.
//
// Example: "N12345" becomes "12345", "n12345" becomes "12345".
func normalizeNNumber(nNumber string) string {
	if len(nNumber) > 0 && (nNumber[0] == 'N' || nNumber[0] == 'n') {
		return nNumber[1:]
	}

	return nNumber
}

// isMatch reports whether the first column of a CSV row matches the given
// N-Number. When exactMatch is true, comparison is exact but case-insensitive.
// When exactMatch is false, the function performs a case-insensitive partial
// match, checking if the row's N-Number contains the search string.
func isMatch(row []string, nNumber string, exactMatch bool) bool {
	if len(row) == 0 {
		return false
	}

	if exactMatch {
		return strings.EqualFold(row[0], nNumber)
	}

	// Case-insensitive partial match: check if row contains the search string
	return strings.Contains(
		strings.ToLower(row[0]),
		strings.ToLower(nNumber),
	)
}

// parseRecord converts a CSV row from the Aircraft Registration Master File into a Record struct.
// It returns nil if the row contains fewer than 33 columns, which is the
// minimum required to populate all Record fields.
//
// The FAA Aircraft Registration Master File column layout (0-indexed):
//
//	Columns 0-23:  Core registration fields (NNumber through AirWorthDate)
//	Columns 24-27: Additional registrant names (OtherNames[0] through OtherNames[3])
//	Column 28:     ExpirationDate
//	Columns 29-32: Additional fields (UniqueID, KitMfr, KitModel, ModeSCodeHex)
func parseRecord(row []string) *Record {
	const minColumns = 33 // Minimum columns required for complete Record population
	if len(row) < minColumns {
		return nil
	}

	record := &Record{
		NNumber:        row[0],  // N-NUMBER
		SerialNumber:   row[1],  // SERIAL NUMBER
		MfrMdlCode:     row[2],  // MFR MDL CODE
		EngMfrMdl:      row[3],  // ENG MFR MDL
		YearMfr:        row[4],  // YEAR MFR
		TypeRegistrant: row[5],  // TYPE REGISTRANT
		Name:           row[6],  // NAME
		Street:         row[7],  // STREET
		Street2:        row[8],  // STREET2
		City:           row[9],  // CITY
		State:          row[10], // STATE
		ZipCode:        row[11], // ZIP CODE
		Region:         row[12], // REGION
		County:         row[13], // COUNTY
		Country:        row[14], // COUNTRY
		LastActionDate: row[15], // LAST ACTION DATE
		CertIssueDate:  row[16], // CERT ISSUE DATE
		Certification:  row[17], // CERTIFICATION
		TypeAircraft:   row[18], // TYPE AIRCRAFT
		TypeEngine:     row[19], // TYPE ENGINE
		StatusCode:     row[20], // STATUS CODE
		ModeSCode:      row[21], // MODE S CODE
		FractOwner:     row[22], // FRACT OWNER
		AirWorthDate:   row[23], // AIR WORTH DATE
		ExpirationDate: row[28], // EXPIRATION DATE (columns 24-27 are OtherNames)
		UniqueID:       row[29], // UNIQUE ID
		KitMfr:         row[30], // KIT MFR
		KitModel:       row[31], // KIT MODEL
		ModeSCodeHex:   row[32], // MODE S CODE HEX
	}

	// Populate OtherNames from columns 24-27.
	// The FAA database provides four additional registrant name fields.
	const otherNamesStart = 24
	for i := range 4 {
		idx := otherNamesStart + i
		if idx < len(row) {
			record.OtherNames[i] = row[idx]
		}
	}

	return record
}

// FindByNNumber searches an Aircraft Registration Master File file for
// aircraft registrations matching the specified N-Number. When exactMatch
// is true, the search performs an exact case-insensitive match. When
// false, it returns records where the N-Number contains the search string
// as a substring.
//
// Parameters:
//   - filename: Path to the Aircraft Registration Master File CSV file
//   - nNumber: Aircraft registration number to search for (with or without 'N' prefix)
//   - exactMatch: If true, requires exact N-Number match; if false, allows partial matches
//
// Returns a slice of matching Record values. If no matches are found, returns
// an empty slice with no error. Returns an error if the file cannot be opened
// or read.
func FindByNNumber(filename, nNumber string, exactMatch bool) ([]Record, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, fmt.Errorf("opening file: %w", err)
	}
	defer func() { _ = file.Close() }()

	// Normalize N-Number by removing 'N' prefix for database comparison
	nNumber = normalizeNNumber(nNumber)

	reader := csv.NewReader(file)
	reader.LazyQuotes = true
	reader.FieldsPerRecord = -1 // Accept variable field counts per record

	// Skip the header row containing column names
	if _, err := reader.Read(); err != nil {
		return nil, fmt.Errorf("reading header: %w", err)
	}

	var matches []Record

	for {
		row, err := reader.Read()
		if err != nil {
			break // EOF or unrecoverable error: stop iteration
		}

		if !isMatch(row, nNumber, exactMatch) {
			continue // Skip rows that don't match the target N-Number
		}

		if record := parseRecord(row); record != nil {
			matches = append(matches, *record)
		}
	}

	return matches, nil
}
