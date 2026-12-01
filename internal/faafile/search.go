package faafile

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite" // SQLite driver
)

// DefaultDatabasePath is the registration database in the working directory.
const DefaultDatabasePath = "faa_reg.sqlite"

const selectRecords = `
SELECT
    coalesce(m."N-NUMBER", ''),
    coalesce(m."SERIAL NUMBER", ''),
    coalesce(m."MFR MDL CODE", ''),
    coalesce(m."ENG MFR MDL", ''),
    coalesce(m."YEAR MFR", ''),
    coalesce(m."TYPE REGISTRANT", ''),
    coalesce(m."NAME", ''),
    coalesce(m."STREET", ''),
    coalesce(m."STREET2", ''),
    coalesce(m."CITY", ''),
    coalesce(m."STATE", ''),
    coalesce(m."ZIP CODE", ''),
    coalesce(m."REGION", ''),
    coalesce(m."COUNTY", ''),
    coalesce(m."COUNTRY", ''),
    coalesce(m."LAST ACTION DATE", ''),
    coalesce(m."CERT ISSUE DATE", ''),
    coalesce(m."CERTIFICATION", ''),
    coalesce(m."TYPE AIRCRAFT", ''),
    coalesce(m."TYPE ENGINE", ''),
    coalesce(m."STATUS CODE", ''),
    coalesce(m."MODE S CODE", ''),
    coalesce(m."FRACT OWNER", ''),
    coalesce(m."AIR WORTH DATE", ''),
    coalesce(m."OTHER NAMES(1)", ''),
    coalesce(m."OTHER NAMES(2)", ''),
    coalesce(m."OTHER NAMES(3)", ''),
    coalesce(m."OTHER NAMES(4)", ''),
    coalesce(m."OTHER NAMES(5)", ''),
    coalesce(m."EXPIRATION DATE", ''),
    coalesce(m."UNIQUE ID", ''),
    coalesce(m."KIT MFR", ''),
    coalesce(m."KIT MODEL", ''),
    coalesce(m."MODE S CODE HEX", '')
FROM MASTER AS m
`

// Record represents a single aircraft registration from the FAA Aircraft
// Registration Master File.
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
	// OtherNames contains up to five additional registrant names from the FAA record.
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

// FindByNNumber reads matching registrations from a SQLite file in import order.
// Matching is case-insensitive, ignores a leading N in the term, and uses
// literal substring matching when exactMatch is false.
func FindByNNumber(ctx context.Context, filename, nNumber string, exactMatch bool) ([]Record, error) {
	path, err := filepath.Abs(filename)
	if err != nil {
		return nil, fmt.Errorf("resolving SQLite database %q: %w", filename, err)
	}

	database, err := sql.Open("sqlite", readOnlyDSN(path))
	if err != nil {
		return nil, fmt.Errorf("opening SQLite database %q: %w", filename, err)
	}
	defer func() { _ = database.Close() }()

	where := `WHERE instr(lower(m."N-NUMBER"), lower(?)) > 0`
	if exactMatch {
		where = `WHERE m."N-NUMBER" COLLATE NOCASE = ?`
	}

	rows, err := database.QueryContext(ctx, selectRecords+where+` ORDER BY m."ID"`, normalizeNNumber(nNumber))
	if err != nil {
		return nil, fmt.Errorf("querying SQLite database %q: %w", filename, err)
	}
	defer func() { _ = rows.Close() }()

	var matches []Record

	for rows.Next() {
		record, err := scanRecord(rows)
		if err != nil {
			return nil, fmt.Errorf("reading registrations from SQLite database %q: %w", filename, err)
		}

		matches = append(matches, record)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading registrations from SQLite database %q: %w", filename, err)
	}

	return matches, nil
}

func readOnlyDSN(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		// File URIs put a slash before a Windows drive letter.
		path = "/" + path
	}

	dsn := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}

	return dsn.String()
}

func scanRecord(rows *sql.Rows) (Record, error) {
	var record Record

	if err := rows.Scan(
		&record.NNumber,
		&record.SerialNumber,
		&record.MfrMdlCode,
		&record.EngMfrMdl,
		&record.YearMfr,
		&record.TypeRegistrant,
		&record.Name,
		&record.Street,
		&record.Street2,
		&record.City,
		&record.State,
		&record.ZipCode,
		&record.Region,
		&record.County,
		&record.Country,
		&record.LastActionDate,
		&record.CertIssueDate,
		&record.Certification,
		&record.TypeAircraft,
		&record.TypeEngine,
		&record.StatusCode,
		&record.ModeSCode,
		&record.FractOwner,
		&record.AirWorthDate,
		&record.OtherNames[0],
		&record.OtherNames[1],
		&record.OtherNames[2],
		&record.OtherNames[3],
		&record.OtherNames[4],
		&record.ExpirationDate,
		&record.UniqueID,
		&record.KitMfr,
		&record.KitModel,
		&record.ModeSCodeHex,
	); err != nil {
		return Record{}, fmt.Errorf("scanning row: %w", err)
	}

	return record, nil
}
