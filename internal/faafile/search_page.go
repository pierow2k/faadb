package faafile

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// DefaultSearchPageSize is the number of search results per page by default.
	DefaultSearchPageSize = 100
	// MaxSearchPageSize is the largest accepted search page size.
	MaxSearchPageSize = 500
)

var (
	// ErrInvalidSearchPageSize reports a requested limit outside the allowed range.
	ErrInvalidSearchPageSize = errors.New("search limit is outside the allowed range")
	// ErrInvalidSearchCursor reports a malformed cursor or one for a different query.
	ErrInvalidSearchCursor = errors.New("invalid search cursor for this query")
	// ErrStaleSearchCursor reports a cursor issued for an earlier database snapshot.
	ErrStaleSearchCursor = errors.New("database snapshot changed, restart without a cursor")
	// ErrSearchSnapshotUnavailable reports a database without a usable snapshot revision.
	ErrSearchSnapshotUnavailable = errors.New("run faadb update with a fresh --db path to enable paginated search")
)

// SearchPage is a bounded result from one registration snapshot.
type SearchPage struct {
	// Records contains the matches in import order and is empty when none match.
	Records []Record
	// NextCursor is an opaque continuation token. It is empty on the last page.
	NextCursor string
	// UpdatedAt is the last committed refresh time. A zero value means it is unknown.
	UpdatedAt time.Time
}

// searchCursor ties a continuation to the snapshot and match criteria that produced it.
type searchCursor struct {
	// Revision identifies the snapshot that supplied the current page.
	Revision string `json:"revision"`
	// Term is the normalized N-number or fragment.
	Term string `json:"term"`
	// Exact records whether the query matched a full N-number.
	Exact bool `json:"exact"`
	// LastID is the import-order ID of the last record returned. Zero starts at the first record.
	LastID int64 `json:"lastId"`
}

const (
	// searchCursorPrefix identifies the continuation token format.
	searchCursorPrefix = "v1."
	// maxSearchCursorLength caps the encoded token size before decoding.
	maxSearchCursorLength = 512
)

// FindByNNumberPage returns up to limit matches from filename in import order.
// It uses the same N-number matching rules as [FindByNNumber]. limit must
// be between 1 and [MaxSearchPageSize], inclusive. Use an empty cursor for
// the first page or pass the previous page's cursor with the same normalized
// term and exactMatch value. A cursor from an older snapshot returns
// [ErrStaleSearchCursor].
func FindByNNumberPage(
	ctx context.Context, filename, nNumber string, exactMatch bool, limit int, cursor string,
) (SearchPage, error) {
	term, err := normalizeNNumber(nNumber)
	if err != nil {
		return SearchPage{}, err
	}

	if limit < 1 || limit > MaxSearchPageSize {
		return SearchPage{}, fmt.Errorf("%w: use a value from 1 to %d", ErrInvalidSearchPageSize, MaxSearchPageSize)
	}

	position, err := searchPosition(cursor, term, exactMatch)
	if err != nil {
		return SearchPage{}, err
	}

	database, err := openSearchDatabase(filename)
	if err != nil {
		return SearchPage{}, err
	}
	defer func() { _ = database.Close() }()

	transaction, err := database.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return SearchPage{}, fmt.Errorf("open search snapshot in %q: %w", filename, err)
	}
	defer func() { _ = transaction.Rollback() }()

	revision, err := readSearchRevision(ctx, transaction)
	if err != nil {
		return SearchPage{}, err
	}

	if cursor != "" && position.Revision != revision {
		return SearchPage{}, ErrStaleSearchCursor
	}

	position.Revision = revision

	return querySearchPage(ctx, transaction, position, limit)
}

// searchPosition starts a lookup or decodes a continuation for the same
// normalized term and match mode. It leaves revision validation to the lookup.
func searchPosition(encoded, term string, exactMatch bool) (searchCursor, error) {
	if encoded == "" {
		return searchCursor{Term: term, Exact: exactMatch}, nil
	}

	payload, versionOK := strings.CutPrefix(encoded, searchCursorPrefix)
	if !versionOK || len(encoded) > maxSearchCursorLength {
		return searchCursor{}, ErrInvalidSearchCursor
	}

	decoded, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return searchCursor{}, ErrInvalidSearchCursor
	}

	var position searchCursor

	if err := json.Unmarshal(decoded, &position); err != nil {
		return searchCursor{}, ErrInvalidSearchCursor
	}

	if position.Revision == "" || position.Term != term || position.Exact != exactMatch || position.LastID < 1 {
		return searchCursor{}, ErrInvalidSearchCursor
	}

	return position, nil
}

// readSearchRevision reads the revision from the same transaction as the
// lookup. It distinguishes older registration databases from query failures.
func readSearchRevision(ctx context.Context, transaction *sql.Tx) (string, error) {
	const query = `SELECT snapshot_revision FROM main.faadb_update_state WHERE id = 1`

	var revision string

	err := transaction.QueryRowContext(ctx, query).Scan(&revision)
	switch {
	case errors.Is(err, sql.ErrNoRows), err == nil && revision == "":
		return "", ErrSearchSnapshotUnavailable
	case err == nil:
		return revision, nil
	}

	// Databases created before pagination lack the revision column, or the
	// whole update-state table. Keep actual SQLite errors distinct from those.
	present, inspectErr := hasSnapshotRevision(ctx, transaction)
	if inspectErr != nil || present {
		return "", fmt.Errorf("read search snapshot revision: %w", err)
	}

	compatible, err := validateExistingMaster(ctx, transaction)
	if err != nil {
		return "", err
	}

	if !compatible {
		return "", errMissingMaster
	}

	return "", ErrSearchSnapshotUnavailable
}

// querySearchPage reads matches after position.LastID and creates a cursor
// only when another match exists.
func querySearchPage(ctx context.Context, transaction *sql.Tx, position searchCursor, limit int) (SearchPage, error) {
	updatedAt, err := readUpdateTimestamp(ctx, transaction)
	if err != nil {
		return SearchPage{}, err
	}

	//nolint:gosec // The predicate is chosen from two fixed SQL expressions. Search values are parameters.
	query := selectRecords + `, m."ID" FROM ` + masterTable + " AS m WHERE " + searchPredicate(position.Exact) +
		` AND m."ID" > ? ORDER BY m."ID" LIMIT ?`

	// Fetch one extra match to tell whether the last returned row needs a cursor.
	rows, err := transaction.QueryContext(ctx, query, position.Term, position.LastID, limit+1)
	if err != nil {
		return SearchPage{}, fmt.Errorf("query search page: %w", err)
	}
	defer func() { _ = rows.Close() }()

	page := SearchPage{Records: make([]Record, 0, limit), UpdatedAt: updatedAt}
	for rows.Next() {
		if len(page.Records) == limit {
			encoded, err := json.Marshal(position)
			if err != nil {
				return SearchPage{}, fmt.Errorf("encode next search cursor: %w", err)
			}

			page.NextCursor = searchCursorPrefix + base64.RawURLEncoding.EncodeToString(encoded)

			break
		}

		record, err := scanRecord(rows, &position.LastID)
		if err != nil {
			return SearchPage{}, fmt.Errorf("read search page: %w", err)
		}

		page.Records = append(page.Records, record)
	}

	if err := rows.Err(); err != nil {
		return SearchPage{}, fmt.Errorf("read search page: %w", err)
	}

	return page, nil
}
