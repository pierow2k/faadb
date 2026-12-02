package faafile_test

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pierow2k/faadb/internal/faafile"
)

func TestRefreshIndexesExactSearch(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), faafile.DatabaseFilename)
	first := fixtureRow("00000001", "733TB")
	second := fixtureRow("00000002", "733Tb")
	updateFixture(t, path, false, first, second)
	assertExactSearchIndex(t, path)

	matches, err := faafile.FindByNNumber(t.Context(), path, "n733tB", true)
	if err != nil {
		t.Fatal(err)
	}

	if len(matches) != 2 || matches[0].UniqueID != first[30] || matches[1].UniqueID != second[30] {
		t.Errorf("mixed-case exact search returned %+v, want both records in import order", matches)
	}
}

func TestUpdateTimestampOnExistingDatabase(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), faafile.DatabaseFilename)
	first := fixtureRow("00000001", "733TA")
	second := fixtureRow("00000002", "733TB")

	started := time.Now()

	updateFixture(t, path, false, first, second)
	firstPage := lookupPage(t, path, "733T", false, 1, "")

	if firstPage.UpdatedAt.Before(started) || firstPage.UpdatedAt.After(time.Now()) {
		t.Fatalf("first import update timestamp = %v, want a time during the update", firstPage.UpdatedAt)
	}

	fixtureExec(t, path, `ALTER TABLE faadb_update_state DROP COLUMN last_updated_at`)

	legacyPage := lookupPage(t, path, "733T", false, 1, "")
	if !legacyPage.UpdatedAt.IsZero() || legacyPage.NextCursor != firstPage.NextCursor {
		t.Fatalf("legacy page = %+v, want an unknown update timestamp and the original cursor", legacyPage)
	}

	started = time.Now()

	updateFixture(t, path, false, first, second)
	last := lookupPage(t, path, "733T", false, 1, legacyPage.NextCursor)

	if last.UpdatedAt.Before(started) || last.UpdatedAt.After(time.Now()) {
		t.Errorf("identical refresh update timestamp = %v, want a time during the update", last.UpdatedAt)
	}

	if !slices.Equal(pageNumbers(last), []string{second[0]}) || last.NextCursor != "" {
		t.Errorf("cursor from before the migration returned %+v, want the second registration", last)
	}
}

func assertExactSearchIndex(t *testing.T, path string) {
	t.Helper()

	database, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()

	rows, err := database.QueryContext(t.Context(), `EXPLAIN QUERY PLAN
		SELECT m.* FROM MASTER AS m WHERE m."N-NUMBER" COLLATE NOCASE = ?
		AND m."ID" > ? ORDER BY m."ID" LIMIT ?`, "733tb", 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()

	var details []string

	for rows.Next() {
		var (
			stepID, parent, unused int
			detail                 string
		)

		if err := rows.Scan(&stepID, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}

		details = append(details, detail)
	}

	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	plan := strings.Join(details, "\n")
	if !strings.Contains(plan, "master_n_number_nocase") || strings.Contains(plan, "TEMP B-TREE") {
		t.Errorf("query should use the N-number index in import order, got %q", plan)
	}
}

func TestSearchPageSnapshotBoundary(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), faafile.DatabaseFilename)
	first := fixtureRow("00000001", "733TA")
	second := fixtureRow("00000002", "733TB")
	updateFixture(t, path, false, first, second)

	page := lookupPage(t, path, "733t", false, 1, "")
	if page.NextCursor == "" {
		t.Fatal("expected a cursor for the second registration")
	}

	duplicate := fixtureRow(first[30], second[0])
	client := archiveClient(t, fixtureHeader, first, duplicate)

	_, err := newTestUpdater(client).Update(t.Context(), fixtureURL, path, false)
	if err == nil || !strings.Contains(err.Error(), "UNIQUE constraint") {
		t.Fatalf("expected the refresh to roll back, got %v", err)
	}

	last := lookupPage(t, path, "733t", false, 1, page.NextCursor)
	if !slices.Equal(pageNumbers(last), []string{second[0]}) || last.NextCursor != "" {
		t.Errorf("rolled-back update invalidated continuation: %+v", last)
	}

	updateFixture(t, path, false, second, first)

	_, err = faafile.FindByNNumberPage(t.Context(), path, "733t", false, 1, page.NextCursor)
	if !errors.Is(err, faafile.ErrStaleSearchCursor) {
		t.Fatalf("continuation after successful refresh: got %v, want stale cursor", err)
	}

	restarted := lookupPage(t, path, "733t", false, 1, "")
	if !slices.Equal(pageNumbers(restarted), []string{second[0]}) || restarted.NextCursor == page.NextCursor {
		t.Errorf("restart did not use the new snapshot: %+v", restarted)
	}
}

func TestSearchPageLimits(t *testing.T) {
	t.Parallel()

	const number = "55555"

	path := filepath.Join(t.TempDir(), faafile.DatabaseFilename)
	count := faafile.MaxSearchPageSize + 1

	registrations := make([][]string, count)
	for index := range registrations {
		registrations[index] = fixtureRow(fmt.Sprintf("%08d", index+1), number)
	}

	updateFixture(t, path, false, registrations...)

	for _, size := range []int{faafile.DefaultSearchPageSize, faafile.MaxSearchPageSize} {
		t.Run(fmt.Sprintf("limit_%d", size), func(t *testing.T) {
			t.Parallel()

			page := lookupPage(t, path, number, true, size, "")
			if len(page.Records) != size || page.NextCursor == "" {
				t.Fatalf("first page returned %d results and cursor %q, want %d results and a cursor",
					len(page.Records), page.NextCursor, size)
			}

			assertPagesInImportOrder(t, path, number, size, count, page)
		})
	}
}

func assertPagesInImportOrder(t *testing.T, path, number string, size, count int, page faafile.SearchPage) {
	t.Helper()

	position := 0

	for {
		for _, match := range page.Records {
			position++

			if want := fmt.Sprintf("%08d", position); match.UniqueID != want {
				t.Fatalf("record %d has ID %q, want %q", position, match.UniqueID, want)
			}
		}

		if page.NextCursor == "" {
			break
		}

		if len(page.Records) == 0 || position >= count {
			t.Fatal("unexpected cursor without a following page")
		}

		page = lookupPage(t, path, number, true, size, page.NextCursor)
	}

	if position != count {
		t.Errorf("pagination returned %d records, want %d", position, count)
	}
}

func TestSearchPageMatchesPercentAndUnderscoreLiterally(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), faafile.DatabaseFilename)
	updateFixture(t, path, false,
		fixtureRow("00000001", "1%2"),
		fixtureRow("00000002", "1_2"),
		fixtureRow("00000003", "123"),
	)

	for _, term := range []string{"%", "_"} {
		t.Run(term, func(t *testing.T) {
			t.Parallel()

			page := lookupPage(t, path, term, false, 1, "")
			if !slices.Equal(pageNumbers(page), []string{"1" + term + "2"}) || page.NextCursor != "" {
				t.Errorf("literal search for %q returned %+v", term, page)
			}
		})
	}
}

func TestEmptySearchTermRejectedBeforeOpeningDatabase(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "missing.sqlite")
	for _, term := range []string{"", "N", "n"} {
		t.Run(fmt.Sprintf("%q", term), func(t *testing.T) {
			t.Parallel()

			if _, err := faafile.FindByNNumber(t.Context(), path, term, false); !errors.Is(err, faafile.ErrEmptySearchTerm) {
				t.Errorf("find records: got %v, want empty term", err)
			}

			_, err := faafile.FindByNNumberPage(t.Context(), path, term, false, 1, "")
			if !errors.Is(err, faafile.ErrEmptySearchTerm) {
				t.Errorf("find page: got %v, want empty term", err)
			}
		})
	}
}

func lookupPage(t *testing.T, path, term string, exact bool, limit int, cursor string) faafile.SearchPage {
	t.Helper()

	page, err := faafile.FindByNNumberPage(t.Context(), path, term, exact, limit, cursor)
	if err != nil {
		t.Fatal(err)
	}

	return page
}

func pageNumbers(page faafile.SearchPage) []string {
	numbers := make([]string, 0, len(page.Records))
	for _, record := range page.Records {
		numbers = append(numbers, record.NNumber)
	}

	return numbers
}
