package faafile //nolint:testpackage // Verify the actual internal diff queries.

import (
	"database/sql"
	"strings"
	"testing"
)

func TestRegistrationDiffUsesUniqueIDIndex(t *testing.T) {
	t.Parallel()

	database, _ := recoveryFixture(t)

	transaction, err := beginUpdate(t.Context(), database)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = transaction.Rollback() }()

	if _, err := transaction.ExecContext(t.Context(), "ATTACH DATABASE ':memory:' AS staging"); err != nil {
		t.Fatal(err)
	}

	if _, err := transaction.ExecContext(t.Context(), createMasterSQL(incomingTable)); err != nil {
		t.Fatal(err)
	}

	assertUsesUniqueIDIndex(t, transaction, previousRegistrations)
	assertUsesUniqueIDIndex(t, transaction, incomingRegistrations)
}

func assertUsesUniqueIDIndex(t *testing.T, transaction *sql.Tx, query string) {
	t.Helper()

	rows, err := transaction.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+query)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()

	var details []string

	for rows.Next() {
		var step, parent, unused int

		var detail string
		if err := rows.Scan(&step, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}

		details = append(details, detail)
	}

	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	plan := strings.Join(details, "\n")
	if !strings.Contains(plan, "USING INDEX sqlite_autoindex_") || strings.Contains(plan, "TEMP B-TREE") {
		t.Errorf("registration comparison should use the FAA ID index without sorting, got %q", plan)
	}
}
