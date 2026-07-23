// Package server provides the HTTP server implementation for the nlookup API.
// It handles routing, request validation, and database queries for aircraft
// registration lookups.
package server

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"

	"github.com/gin-gonic/gin"
	"github.com/pierow2k/nlookup/internal/faadb"
	"github.com/pierow2k/nlookup/internal/results"
)

// registrationDataFile is the filename of the FAA aircraft registration database.
const registrationDataFile = "MASTER.txt"

// getDatabasePath returns the absolute path to the FAA registration database file.
// The database is stored in the user's configuration directory under the nlookup
// application folder.
//
// Returns:
//   - string: The absolute path to the database file
//   - error: An error if the user configuration directory cannot be determined
func getDatabasePath() (string, error) {
	dbPath, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("unable to determine os.UserConfigDir: %w", err)
	}

	return filepath.Join(dbPath, "nlookup", registrationDataFile), nil
}

// queryDatabase searches the FAA database for aircraft records matching the given
// N-number identifier.
//
// Parameters:
//   - nNumber: The aircraft registration number to search for (e.g., "N12345")
//   - exactSearch: If true, performs an exact match; if false, performs a partial match
//
// Returns:
//   - []results.JSONRecord: A slice of matching records formatted for JSON export
//   - error: An error if the database cannot be queried or no records are found
func queryDatabase(nNumber string, exactSearch bool) ([]results.JSONRecord, error) {
	dbPath, err := getDatabasePath()
	if err != nil {
		return nil, err
	}

	records, err := faadb.FindByNNumber(dbPath, nNumber, exactSearch)
	if err != nil {
		slog.Error("database search failed", "error", err)

		return nil, fmt.Errorf("search failed: %w", err)
	}

	// Convert internal database records to JSON-serializable DTOs
	return results.ToJSONRecords(records), nil
}

// New initializes and returns a new Gin HTTP engine with configured routes and
// middleware for the nlookup API server.
//
// The server includes:
//   - GET /ping: Health check endpoint returning "pong"
//   - GET /search: Aircraft registration search endpoint
//
// Returns:
//   - *gin.Engine: A configured Gin engine ready to be run
func New(debugMode bool) *gin.Engine {
	if !debugMode {
		gin.SetMode(gin.ReleaseMode)
		slog.Info("Starting server in release mode")
	}

	engine := gin.New()
	engine.Use(gin.Logger(), gin.Recovery())

	engine.GET("/ping", func(ctx *gin.Context) {
		ctx.String(http.StatusOK, "pong")
	})

	engine.GET("/search", searchHandler)

	return engine
}

// searchRequest defines the query parameters accepted by the /search endpoint.
type searchRequest struct {
	// Term is the aircraft N-number to search for (required, 1-6 characters)
	Term string `binding:"required,min=1,max=6" form:"term"`

	// Exact determines whether to perform an exact match (true) or partial match (false)
	Exact bool `form:"exact"`

	// PrettyPrint controls whether the JSON output is indented for readability
	PrettyPrint bool `form:"prettyPrint"`
}

// searchHandler processes search requests for aircraft registration data.
// It validates the query parameters, queries the database, and returns the
// results as JSON.
func searchHandler(ctx *gin.Context) {
	var req searchRequest
	if err := ctx.ShouldBindQuery(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

		return
	}

	searchResult, err := queryDatabase(req.Term, req.Exact)
	if err != nil {
		slog.Error("database query failed", "error", err, "term", req.Term)
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	// Use indented JSON output if requested for better readability
	// Empty results are returned as an empty JSON array "[]"
	if req.PrettyPrint {
		ctx.IndentedJSON(http.StatusOK, searchResult)
	} else {
		ctx.JSON(http.StatusOK, searchResult)
	}
}
