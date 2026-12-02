package faafile

import (
	"context"
	"database/sql"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	masterTable   = "main.MASTER"
	incomingTable = "staging.MASTER"
	uniqueID      = "UNIQUE ID"
)

// masterColumns defines the FAA fields in import and scan order.
// The generated import-order ID is separate from these fields.
var masterColumns = [...]string{
	"N-NUMBER", "SERIAL NUMBER", "MFR MDL CODE", "ENG MFR MDL", "YEAR MFR",
	"TYPE REGISTRANT", "NAME", "STREET", "STREET2", "CITY",
	"STATE", "ZIP CODE", "REGION", "COUNTY", "COUNTRY",
	"LAST ACTION DATE", "CERT ISSUE DATE", "CERTIFICATION", "TYPE AIRCRAFT", "TYPE ENGINE",
	"STATUS CODE", "MODE S CODE", "FRACT OWNER", "AIR WORTH DATE",
	"OTHER NAMES(1)", "OTHER NAMES(2)", "OTHER NAMES(3)", "OTHER NAMES(4)", "OTHER NAMES(5)",
	"EXPIRATION DATE", uniqueID, "KIT MFR", "KIT MODEL", "MODE S CODE HEX",
}

var quotedMasterColumns = `"` + strings.Join(masterColumns[:], `", "`) + `"`

// errInvalidCSV reports invalid headers or column values in the FAA CSV.
var errInvalidCSV = errors.New("invalid FAA CSV")

// createMasterSQL defines a registration table with an import-order ID and
// text fields that preserve leading zeros. The FAA unique ID must be nonblank and unique.
func createMasterSQL(table string) string {
	definitions := make([]string, 0, len(masterColumns)+1)
	definitions = append(definitions, `"ID" INTEGER PRIMARY KEY AUTOINCREMENT`)

	for _, name := range masterColumns {
		definition := `"` + name + `" TEXT`
		if name == uniqueID {
			definition += ` NOT NULL UNIQUE CHECK (trim("UNIQUE ID") <> '')`
		}

		definitions = append(definitions, definition)
	}

	return "CREATE TABLE " + table + " (" + strings.Join(definitions, ", ") + ")"
}

// csvColumnOrder maps masterColumns to CSV positions after removing BOM and
// surrounding whitespace. It returns the index of the optional unnamed final
// column, or -1 if absent. It rejects duplicate or missing required headers.
func csvColumnOrder(header []string) ([]int, int, error) {
	positions := make(map[string]int, len(header))
	trailing := -1

	for index, field := range header {
		name := strings.TrimSpace(strings.TrimPrefix(field, "\ufeff"))
		if name == "" && index == len(header)-1 {
			trailing = index

			continue
		}

		if _, exists := positions[name]; exists || name == "" {
			return nil, -1, fmt.Errorf("%w: invalid or repeated CSV header %q", errInvalidCSV, name)
		}

		positions[name] = index
	}

	order := make([]int, 0, len(masterColumns))
	for _, name := range masterColumns {
		position, exists := positions[name]
		if !exists {
			return nil, -1, fmt.Errorf("%w: missing CSV column %q", errInvalidCSV, name)
		}

		order = append(order, position)
	}

	return order, trailing, nil
}

// importCSV validates the source header and inserts the rows into MASTER
// using transaction. The caller owns the transaction.
func importCSV(ctx context.Context, transaction *sql.Tx, source io.Reader) error {
	reader := csv.NewReader(source)

	header, err := reader.Read()
	if err != nil {
		return fmt.Errorf("read CSV header: %w", err)
	}

	order, trailing, err := csvColumnOrder(header)
	if err != nil {
		return err
	}

	placeholders := strings.Repeat("?, ", len(order)-1) + "?"
	//nolint:gosec // Table and column names are fixed above, and records are bound as parameters.
	query := "INSERT INTO " + masterTable + " (" + quotedMasterColumns + ") VALUES (" + placeholders + ")"

	statement, err := transaction.PrepareContext(ctx, query)
	if err != nil {
		return fmt.Errorf("prepare registration insert: %w", err)
	}
	defer func() { _ = statement.Close() }()

	return insertCSVRows(ctx, statement, reader, order, trailing)
}

// insertCSVRows binds rows from reader in schema order. If trailing is
// nonnegative, that column must be empty on every row.
func insertCSVRows(ctx context.Context, statement *sql.Stmt, reader *csv.Reader, order []int, trailing int) error {
	values := make([]any, len(order))

	for line := 2; ; line++ {
		row, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}

		if err != nil {
			return fmt.Errorf("read registration at CSV row %d: %w", line, err)
		}

		if trailing >= 0 && row[trailing] != "" {
			return fmt.Errorf("%w: unexpected value in unnamed column at CSV row %d", errInvalidCSV, line)
		}

		for dest, source := range order {
			if masterColumns[dest] == uniqueID && strings.TrimSpace(row[source]) == "" {
				return fmt.Errorf("%w: blank FAA unique ID at CSV row %d", errInvalidCSV, line)
			}

			values[dest] = row[source]
		}

		if _, err := statement.ExecContext(ctx, values...); err != nil {
			return fmt.Errorf("insert registration at CSV row %d: %w", line, err)
		}
	}
}
