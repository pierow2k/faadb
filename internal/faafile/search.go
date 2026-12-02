package faafile

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

// ErrEmptySearchTerm reports a lookup with no N-number after normalization.
var ErrEmptySearchTerm = errors.New("enter an N-number or a partial N-number after the optional N prefix")

// selectRecords is the shared SELECT prefix for registration queries using table alias m.
var selectRecords = recordProjection()

// recordProjection selects FAA fields in scanner order and maps SQL NULLs to empty strings.
func recordProjection() string {
	columns := make([]string, len(masterColumns))
	for index, name := range masterColumns {
		columns[index] = `coalesce(m."` + name + `", '')`
	}

	return "SELECT " + strings.Join(columns, ", ") + " "
}

// Record is one row from the FAA Aircraft Registration Master File. FAA
// codes and dates remain strings so leading zeros are preserved.
type Record struct {
	// NNumber is the registration number without the N prefix, such as "12345".
	NNumber string `json:"nNumber"`
	// SerialNumber is the manufacturer's assigned serial number for the aircraft.
	SerialNumber string `json:"serialNumber"`
	// MfrMdlCode identifies the aircraft manufacturer, model, and series.
	MfrMdlCode string `json:"mfrMdlCode"`
	// EngMfrMdl is the FAA code for the engine manufacturer and model.
	EngMfrMdl string `json:"engMfrMdl"`
	// YearMfr is the year of manufacture as a four-digit string.
	YearMfr string `json:"yearMfr"`
	// TypeRegistrant is the FAA code for the registrant type, such as individual or corporation.
	TypeRegistrant string `json:"typeRegistrant"`
	// Name is the first registrant name on the registration application.
	Name string `json:"name"`
	// Street is the first line of the registrant's street address.
	Street string `json:"street"`
	// Street2 is the second line of the registrant's street address, if applicable.
	Street2 string `json:"street2"`
	// City is the city in the registrant's mailing address.
	City string `json:"city"`
	// State is the registrant's two-letter state code.
	State string `json:"state"`
	// ZipCode is the registrant's postal ZIP code.
	ZipCode string `json:"zipCode"`
	// Region is the FAA code for the registrant's region.
	Region string `json:"region"`
	// County is the FAA code for the registrant's mailing county.
	County string `json:"county"`
	// Country is the two-character code for the registrant's mailing country.
	Country string `json:"country"`
	// LastActionDate is the date of the most recent action on this record (YYYYMMDD).
	LastActionDate string `json:"lastActionDate"`
	// CertIssueDate is the date the certificate was issued (YYYYMMDD).
	CertIssueDate string `json:"certIssueDate"`
	// Certification encodes the airworthiness class and approved operations.
	Certification string `json:"certification"`
	// TypeAircraft is the aircraft type classification code.
	TypeAircraft string `json:"typeAircraft"`
	// TypeEngine is the engine type classification code.
	TypeEngine string `json:"typeEngine"`
	// StatusCode indicates the current registration status.
	StatusCode string `json:"statusCode"`
	// ModeSCode is the aircraft transponder address in octal.
	ModeSCode string `json:"modeSCode"`
	// FractOwner is "Y" for fractional ownership and blank otherwise.
	FractOwner string `json:"fractOwner"`
	// AirWorthDate is the recorded airworthiness date.
	AirWorthDate string `json:"airWorthDate"`
	// OtherNames holds the five FAA co-owner or partnership name slots. Unused slots are empty.
	OtherNames [5]string `json:"otherNames"`
	// ExpirationDate is the registration expiration date (YYYYMMDD).
	ExpirationDate string `json:"expirationDate"`
	// UniqueID is the FAA identifier used to match records across snapshots.
	UniqueID string `json:"uniqueId"`
	// KitMfr is the kit manufacturer name for amateur-built aircraft.
	KitMfr string `json:"kitMfr"`
	// KitModel is the kit model designation for amateur-built aircraft.
	KitModel string `json:"kitModel"`
	// ModeSCodeHex is the Mode S transponder code in hexadecimal format.
	ModeSCodeHex string `json:"modeSCodeHex"`
}

// normalizeNNumber removes an optional leading N or n to match FAA storage.
// It returns [ErrEmptySearchTerm] if the remaining term is empty.
func normalizeNNumber(nNumber string) (string, error) {
	if len(nNumber) > 0 && (nNumber[0] == 'N' || nNumber[0] == 'n') {
		nNumber = nNumber[1:]
	}

	if nNumber == "" {
		return "", ErrEmptySearchTerm
	}

	return nNumber, nil
}

// FindByNNumber opens filename read-only and returns matches in import order.
// It ignores an optional leading N or n and folds ASCII case. If exactMatch
// is false, the term is a literal substring. It returns a nil slice when
// there are no matches and [ErrEmptySearchTerm] for an empty normalized term.
func FindByNNumber(ctx context.Context, filename, nNumber string, exactMatch bool) ([]Record, error) {
	result, err := FindByNNumberWithMetadata(ctx, filename, nNumber, exactMatch)

	return result.Records, err
}

// SearchResult contains the matches and refresh time from one database snapshot.
type SearchResult struct {
	// Records contains the matches in import order.
	Records []Record
	// UpdatedAt is the last committed refresh time. A zero value means it is unknown.
	UpdatedAt time.Time
}

// FindByNNumberWithMetadata reads matches and update metadata in one read-only transaction.
func FindByNNumberWithMetadata(ctx context.Context, filename, nNumber string, exactMatch bool) (SearchResult, error) {
	term, err := normalizeNNumber(nNumber)
	if err != nil {
		return SearchResult{}, err
	}

	database, err := openSearchDatabase(filename)
	if err != nil {
		return SearchResult{}, err
	}
	defer func() { _ = database.Close() }()

	transaction, err := database.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return SearchResult{}, fmt.Errorf("open search snapshot in %q: %w", filename, err)
	}
	defer func() { _ = transaction.Rollback() }()

	updatedAt, err := readUpdateTimestamp(ctx, transaction)
	if err != nil {
		return SearchResult{}, fmt.Errorf("read search snapshot in %q: %w", filename, err)
	}

	//nolint:gosec // The predicate is chosen from two fixed SQL expressions. The search term is a parameter.
	query := selectRecords + "FROM " + masterTable + " AS m WHERE " + searchPredicate(exactMatch) + ` ORDER BY m."ID"`

	rows, err := transaction.QueryContext(ctx, query, term)
	if err != nil {
		return SearchResult{}, fmt.Errorf("querying SQLite database %q: %w", filename, err)
	}

	defer func() { _ = rows.Close() }()

	var matches []Record

	for rows.Next() {
		record, err := scanRecord(rows, nil)
		if err != nil {
			return SearchResult{}, fmt.Errorf("reading registrations from SQLite database %q: %w", filename, err)
		}

		matches = append(matches, record)
	}

	if err := rows.Err(); err != nil {
		return SearchResult{}, fmt.Errorf("reading registrations from SQLite database %q: %w", filename, err)
	}

	return SearchResult{Records: matches, UpdatedAt: updatedAt}, nil
}

// openSearchDatabase returns a read-only SQLite handle for filename. The
// caller closes it. SQLite checks the file when the handle first queries it.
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

// searchPredicate selects the indexed case-insensitive equality check or a
// literal substring check. Both predicates use one bound term.
func searchPredicate(exactMatch bool) string {
	if exactMatch {
		return `m."N-NUMBER" COLLATE NOCASE = ?`
	}

	return `instr(lower(m."N-NUMBER"), lower(?)) > 0`
}

// sqliteDSN encodes an absolute filesystem path as a SQLite URI, preserving
// literal path characters. A non-empty txLock selects the transaction lock mode.
func sqliteDSN(path, mode, txLock string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		// File URIs put a slash before a Windows drive letter.
		path = "/" + path
	}

	// Allow SQLite to wait up to five seconds for a lock during one operation.
	query := url.Values{"mode": {mode}, "_busy_timeout": {"5000"}}
	if txLock != "" {
		query.Set("_txlock", txLock)
	}

	dsn := url.URL{Scheme: "file", Path: path, RawQuery: query.Encode()}

	return dsn.String()
}

// scanRecord reads the current row from the shared projection. If rowID is
// non-nil, the row must end with the generated import-order ID, which is stored in rowID.
func scanRecord(rows *sql.Rows, rowID *int64) (Record, error) {
	var record Record

	// Keep the destinations in masterColumns order, followed by the optional row ID.
	destinations := [len(masterColumns) + 1]any{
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
