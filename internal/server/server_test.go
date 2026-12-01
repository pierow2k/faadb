package server_test

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pierow2k/faadb/internal/results"
	"github.com/pierow2k/faadb/internal/server"
)

const (
	aircraftSearchPath = "/search"
	sampleNumber       = "123AB"
)

func TestSearchResponses(t *testing.T) {
	// Constructing a release router sets Gin's process-wide mode. Do that
	// before this test and its requests are allowed to run in parallel.
	router := server.New(false, registrationDatabase(t))
	t.Parallel()

	tests := []struct {
		name   string
		query  string
		want   []string
		pretty bool
	}{
		{name: "exact with lowercase prefix", query: "?term=n123ab&exact=true", want: []string{sampleNumber}},
		{name: "substring in import order", query: "?term=123", want: []string{"3123C", sampleNumber}},
		{
			name: "pretty exact result", query: "?term=123AB&exact=true&prettyPrint=true",
			want: []string{sampleNumber}, pretty: true,
		},
		{name: "empty JSON array", query: "?term=999ZZ"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			response := request(t, router, aircraftSearchPath+test.query)

			var payload []results.JSONRecord
			decodeResponse(t, response, http.StatusOK, &payload)
			checkSearchRecords(t, payload, test.want)

			if formatted := strings.HasPrefix(response.Body.String(), "[\n"); formatted != test.pretty {
				t.Errorf("pretty output = %v, want %v", formatted, test.pretty)
			}
		})
	}
}

func checkSearchRecords(t *testing.T, payload []results.JSONRecord, want []string) {
	t.Helper()

	if payload == nil {
		t.Fatal("expected a JSON array")
	}

	numbers := make([]string, 0, len(payload))
	for _, record := range payload {
		numbers = append(numbers, record.NNumber)

		if record.NNumber == sampleNumber {
			if record.ZipCode != "00123" || !slices.Equal(record.OtherNames, []string{"Alternate Owner"}) {
				t.Errorf("unexpected ZIP code or names in response: %+v", record)
			}
		}
	}

	if !slices.Equal(numbers, want) {
		t.Errorf("registration numbers = %v, want %v", numbers, want)
	}
}

func TestSearchRejectsInvalidParameters(t *testing.T) {
	t.Parallel()

	router := server.New(true, filepath.Join(t.TempDir(), "missing.sqlite"))
	for _, test := range []struct {
		name  string
		query string
	}{
		{"missing term", ""},
		{"empty term", "?term="},
		{"term too long", "?term=1234567"},
		{"invalid exact flag", "?term=123AB&exact=unknown"},
		{"invalid pretty flag", "?term=123AB&prettyPrint=unknown"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			response := request(t, router, aircraftSearchPath+test.query)

			var payload map[string]string
			decodeResponse(t, response, http.StatusBadRequest, &payload)

			if payload["error"] == "" {
				t.Error("expected a validation error in the JSON response")
			}
		})
	}
}

func TestHealthAndSearchFailure(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "missing.sqlite")
	router := server.New(true, dbPath)

	t.Run("health during database failure", func(t *testing.T) {
		t.Parallel()

		response := request(t, router, "/ping")
		if response.Code != http.StatusOK || response.Body.String() != "pong" {
			t.Errorf("GET /ping returned %d %q", response.Code, response.Body)
		}

		if mediaType, _, _ := strings.Cut(response.Header().Get("Content-Type"), ";"); mediaType != "text/plain" {
			t.Errorf("GET /ping Content-Type = %q, want text/plain", mediaType)
		}
	})
	t.Run("search with missing database", func(t *testing.T) {
		t.Parallel()

		response := request(t, router, aircraftSearchPath+"?term=N123AB")

		var payload map[string]string
		decodeResponse(t, response, http.StatusInternalServerError, &payload)

		if len(payload) != 1 || payload["error"] != "search failed" {
			t.Errorf("expected a generic search error, got %v", payload)
		}

		if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
			t.Errorf("failed lookup should leave database absent, stat error = %v", err)
		}
	})
}

func TestSwaggerRoute(t *testing.T) {
	t.Parallel()

	router := server.New(true, filepath.Join(t.TempDir(), "unused.sqlite"))
	response := request(t, router, "/swagger/doc.json")

	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	decodeResponse(t, response, http.StatusOK, &spec)

	if len(spec.Paths[aircraftSearchPath]["get"]) == 0 {
		t.Error("Swagger response is missing GET /search")
	}
}

func request(t *testing.T, router http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))

	return response
}

func decodeResponse(t *testing.T, response *httptest.ResponseRecorder, status int, target any) {
	t.Helper()

	if response.Code != status {
		t.Fatalf("response status = %d, want %d. Body: %s", response.Code, status, response.Body)
	}

	if mediaType, _, _ := strings.Cut(response.Header().Get("Content-Type"), ";"); mediaType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", mediaType)
	}

	if err := json.Unmarshal(response.Body.Bytes(), target); err != nil {
		t.Fatalf("decode response: %v", err)
	}
}

func registrationDatabase(t *testing.T) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "registrations.sqlite")

	database, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := database.Close(); err != nil {
			t.Error(err)
		}
	})

	const schema = `
CREATE TABLE MASTER (
	ID INTEGER PRIMARY KEY, "N-NUMBER" TEXT, "SERIAL NUMBER" TEXT, "MFR MDL CODE" TEXT,
	"ENG MFR MDL" TEXT, "YEAR MFR" TEXT, "TYPE REGISTRANT" TEXT, "NAME" TEXT, "STREET" TEXT, "STREET2" TEXT,
	"CITY" TEXT, "STATE" TEXT, "ZIP CODE" TEXT, "REGION" TEXT, "COUNTY" TEXT, "COUNTRY" TEXT,
	"LAST ACTION DATE" TEXT, "CERT ISSUE DATE" TEXT, "CERTIFICATION" TEXT, "TYPE AIRCRAFT" TEXT, "TYPE ENGINE" TEXT,
	"STATUS CODE" TEXT, "MODE S CODE" TEXT, "FRACT OWNER" TEXT, "AIR WORTH DATE" TEXT, "OTHER NAMES(1)" TEXT,
	"OTHER NAMES(2)" TEXT, "OTHER NAMES(3)" TEXT, "OTHER NAMES(4)" TEXT, "OTHER NAMES(5)" TEXT,
	"EXPIRATION DATE" TEXT, "UNIQUE ID" TEXT, "KIT MFR" TEXT, "KIT MODEL" TEXT, "MODE S CODE HEX" TEXT
)`
	if _, err := database.ExecContext(t.Context(), schema); err != nil {
		t.Fatal(err)
	}

	const insert = `INSERT INTO MASTER ("N-NUMBER", "ZIP CODE", "OTHER NAMES(5)") VALUES (?, ?, ?), (?, ?, ?)`

	_, err = database.ExecContext(t.Context(), insert, "3123C", "", "", sampleNumber, "00123", "Alternate Owner")
	if err != nil {
		t.Fatal(err)
	}

	return path
}
