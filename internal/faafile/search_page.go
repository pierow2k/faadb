package faafile

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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
	// ErrSearchSnapshotUnavailable reports a database created before snapshot tracking.
	ErrSearchSnapshotUnavailable = errors.New("run faadb update with a fresh --db path to enable paginated search")
)

// SearchPage contains the records returned in import order and a cursor when more match.
type SearchPage struct {
	Records    []Record
	NextCursor string
}

type searchCursor struct {
	Revision string `json:"revision"`
	Term     string `json:"term"`
	Exact    bool   `json:"exact"`
	LastID   int64  `json:"lastId"`
}

const (
	searchCursorPrefix    = "v1."
	maxSearchCursorLength = 512
)

// FindByNNumberPage returns a bounded page of matches from one SQLite snapshot.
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

func querySearchPage(ctx context.Context, transaction *sql.Tx, position searchCursor, limit int) (SearchPage, error) {
	//nolint:gosec // The predicate is chosen from two fixed SQL expressions. Search values are parameters.
	query := selectRecords + `, m."ID" FROM ` + masterTable + " AS m WHERE " + searchPredicate(position.Exact) +
		` AND m."ID" > ? ORDER BY m."ID" LIMIT ?`

	rows, err := transaction.QueryContext(ctx, query, position.Term, position.LastID, limit+1)
	if err != nil {
		return SearchPage{}, fmt.Errorf("query search page: %w", err)
	}
	defer func() { _ = rows.Close() }()

	page := SearchPage{Records: make([]Record, 0, limit)}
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
