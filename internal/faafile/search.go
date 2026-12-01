package faafile

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
)

// DefaultDatabasePath is the registration database in the working directory.
const DefaultDatabasePath = "faa_reg.sqlite"

// ErrEmptySearchTerm reports a lookup with no N-number after normalization.
var ErrEmptySearchTerm = errors.New("enter an N-number or a partial N-number after the optional N prefix")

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
`

// Record represents a single aircraft registration from the FAA Aircraft
// Registration Master File.
type Record struct {
	// NNumber is the aircraft registration number (tail number), e.g., "N12345".
	NNumber string `json:"nNumber"`
	// SerialNumber is the manufacturer's assigned serial number for the aircraft.
	SerialNumber string `json:"serialNumber"`
	// MfrMdlCode is the FAA-assigned manufacturer model code.
	MfrMdlCode string `json:"mfrMdlCode"`
	// EngMfrMdl is the engine manufacturer and model designation.
	EngMfrMdl string `json:"engMfrMdl"`
	// YearMfr is the year of manufacture as a four-digit string.
	YearMfr string `json:"yearMfr"`
	// TypeRegistrant classifies the registrant type (e.g., Individual, Corporation).
	TypeRegistrant string `json:"typeRegistrant"`
	// Name is the primary registrant's legal name.
	Name string `json:"name"`
	// Street is the first line of the registrant's street address.
	Street string `json:"street"`
	// Street2 is the second line of the registrant's street address, if applicable.
	Street2 string `json:"street2"`
	// City is the registrant's city of residence or business.
	City string `json:"city"`
	// State is the registrant's two-letter state code.
	State string `json:"state"`
	// ZipCode is the registrant's postal ZIP code.
	ZipCode string `json:"zipCode"`
	// Region is the FAA region code where the aircraft is registered.
	Region string `json:"region"`
	// County is the registrant's county name.
	County string `json:"county"`
	// Country is the registrant's three-letter country code.
	Country string `json:"country"`
	// LastActionDate is the date of the most recent action on this record (YYYYMMDD).
	LastActionDate string `json:"lastActionDate"`
	// CertIssueDate is the date the certificate was issued (YYYYMMDD).
	CertIssueDate string `json:"certIssueDate"`
	// Certification is the type of airworthiness certification held.
	Certification string `json:"certification"`
	// TypeAircraft is the aircraft type classification code.
	TypeAircraft string `json:"typeAircraft"`
	// TypeEngine is the engine type classification code.
	TypeEngine string `json:"typeEngine"`
	// StatusCode indicates the current registration status.
	StatusCode string `json:"statusCode"`
	// ModeSCode is the Mode S transponder decimal code.
	ModeSCode string `json:"modeSCode"`
	// FractOwner indicates whether the aircraft has fractional ownership.
	FractOwner string `json:"fractOwner"`
	// AirWorthDate is the date the airworthiness certificate was issued.
	AirWorthDate string `json:"airWorthDate"`
	// OtherNames contains up to five additional registrant names from the FAA record.
	OtherNames [5]string `json:"otherNames"`
	// ExpirationDate is the registration expiration date (YYYYMMDD).
	ExpirationDate string `json:"expirationDate"`
	// UniqueID is the FAA-assigned unique identifier for this record.
	UniqueID string `json:"uniqueId"`
	// KitMfr is the kit manufacturer name for amateur-built aircraft.
	KitMfr string `json:"kitMfr"`
	// KitModel is the kit model designation for amateur-built aircraft.
	KitModel string `json:"kitModel"`
	// ModeSCodeHex is the Mode S transponder code in hexadecimal format.
	ModeSCodeHex string `json:"modeSCodeHex"`
}

// normalizeNNumber removes the leading 'N' or 'n' prefix from an aircraft
// N-Number. This standardizes N-Numbers for consistent comparison, as the
// FAA database stores numbers without the 'N' prefix in the first column.
//
// Example: "N12345" becomes "12345", "n12345" becomes "12345".
func normalizeNNumber(nNumber string) (string, error) {
	if len(nNumber) > 0 && (nNumber[0] == 'N' || nNumber[0] == 'n') {
		nNumber = nNumber[1:]
	}

	if nNumber == "" {
		return "", ErrEmptySearchTerm
	}

	return nNumber, nil
}

// FindByNNumber reads matching registrations from a SQLite file in import order.
// Matching is case-insensitive, ignores a leading N in the term, and uses
// literal substring matching when exactMatch is false.
func FindByNNumber(ctx context.Context, filename, nNumber string, exactMatch bool) ([]Record, error) {
	term, err := normalizeNNumber(nNumber)
	if err != nil {
		return nil, err
	}

	database, err := openSearchDatabase(filename)
	if err != nil {
		return nil, err
	}
	defer func() { _ = database.Close() }()

	//nolint:gosec // The predicate is chosen from two fixed SQL expressions. The search term is a parameter.
	query := selectRecords + "FROM " + masterTable + " AS m WHERE " + searchPredicate(exactMatch) + ` ORDER BY m."ID"`

	rows, err := database.QueryContext(ctx, query, term)
	if err != nil {
		return nil, fmt.Errorf("querying SQLite database %q: %w", filename, err)
	}

	defer func() { _ = rows.Close() }()

	var matches []Record

	for rows.Next() {
		record, err := scanRecord(rows, nil)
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

func openSearchDatabase(filename string) (*sql.DB, error) {
	path, err := filepath.Abs(filename)
	if err != nil {
		return nil, fmt.Errorf("resolving SQLite database %q: %w", filename, err)
	}

	database, err := sql.Open("sqlite", sqliteDSN(path, "ro", ""))
	if err != nil {
		return nil, fmt.Errorf("opening SQLite database %q: %w", filename, err)
	}

	return database, nil
}

func searchPredicate(exactMatch bool) string {
	if exactMatch {
		return `m."N-NUMBER" COLLATE NOCASE = ?`
	}

	return `instr(lower(m."N-NUMBER"), lower(?)) > 0`
}

func sqliteDSN(path, mode, txLock string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		// File URIs put a slash before a Windows drive letter.
		path = "/" + path
	}

	query := url.Values{"mode": {mode}, "_busy_timeout": {"5000"}}
	if txLock != "" {
		query.Set("_txlock", txLock)
	}

	dsn := url.URL{Scheme: "file", Path: path, RawQuery: query.Encode()}

	return dsn.String()
}

func scanRecord(rows *sql.Rows, rowID *int64) (Record, error) {
	var record Record

	destinations := [...]any{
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
		rowID,
	}

	fields := destinations[:]
	if rowID == nil {
		fields = fields[:len(fields)-1]
	}

	if err := rows.Scan(fields...); err != nil {
		return Record{}, fmt.Errorf("scanning row: %w", err)
	}

	return record, nil
}
