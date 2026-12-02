// Package server serves paginated FAA registration lookups over HTTP.
package server

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pierow2k/faadb/internal/faafile"
	"github.com/pierow2k/faadb/internal/results"
	_ "github.com/pierow2k/faadb/internal/server/docs" // Registers the generated Swagger specification.
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

// New returns a Gin engine serving /ping, /search, and the Swagger UI.
// Each search opens dbPath for a read-only lookup. When debugMode is false,
// New sets Gin's process-wide mode to release.
//
// @title faadb API
// @version 1.0
// @description API for searching FAA aircraft registration data by N-number
//
// @host localhost:8080
// @BasePath /
//
// @license.name MIT
// @license.url https://opensource.org/licenses/MIT
func New(debugMode bool, dbPath string) *gin.Engine {
	if !debugMode {
		gin.SetMode(gin.ReleaseMode)
		slog.Info("Starting server in release mode")
	}

	engine := gin.New()
	engine.Use(gin.Logger(), gin.Recovery())

	engine.GET("/ping", pingHandler)

	engine.GET("/search", func(ctx *gin.Context) {
		searchHandler(ctx, dbPath)
	})

	engine.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	return engine
}

// pingHandler returns a health response without opening the database.
//
// @Summary Health check
// @Description Returns "pong" to indicate the server is running
// @Tags health
// @Produce plain
// @Success 200 {string} string "pong"
// @Router /ping [get].
func pingHandler(ctx *gin.Context) {
	ctx.String(http.StatusOK, "pong")
}

// searchRequest defines the query parameters accepted by the /search endpoint.
type searchRequest struct {
	// Term is a required N-number or fragment of 1 to 6 characters.
	Term string `binding:"required,min=1,max=6" example:"N12345" form:"term"`

	// Exact requires a full N-number match when true.
	Exact bool `example:"false" form:"exact"`

	// PrettyPrint requests indented JSON.
	PrettyPrint bool `example:"true" form:"prettyPrint"`

	// Limit controls the number of records per page. A nil value uses the default.
	Limit *int `example:"100" form:"limit"`

	// Cursor resumes a search from the previous page.
	Cursor string `form:"cursor"`
}

// searchResponse is the JSON body for a successful lookup.
type searchResponse struct {
	// Records contains the matches on this page in import order.
	Records []results.JSONRecord `binding:"required" json:"records"`
	// NextCursor is present when there are more matches.
	NextCursor string `json:"nextCursor,omitempty"`
	// DatabaseUpdatedDate is the UTC date of the last committed refresh, or null if unknown.
	DatabaseUpdatedDate *string `binding:"required" extensions:"x-nullable" format:"date" json:"databaseUpdatedDate"`
}

// searchHandler validates the request and writes one page of matches as JSON.
//
// @Summary Search aircraft registrations
// @Description Search for aircraft registrations in import order.
// @Description To continue, pass nextCursor as cursor with the same term and exact flag.
// @Tags search
// @Accept json
// @Produce json
// @Param term query string true "Aircraft N-number to search for (1-6 characters)" minlength(1) maxlength(6)
// @Param exact query boolean false "Perform exact match (default: false)"
// @Param prettyPrint query boolean false "Return indented JSON output"
// @Param limit query int false "Maximum records per page" default(100) minimum(1) maximum(500)
// @Param cursor query string false "Opaque cursor from the previous response"
// @Success 200 {object} searchResponse "Matching registrations and an optional next cursor"
// @Failure 400 {object} map[string]string "Invalid term, page limit, or cursor"
// @Failure 409 {object} map[string]string "Snapshot changed, restart without a cursor"
// @Failure 500 {object} map[string]string "Internal server error"
// @Failure 503 {object} map[string]string "Database requires a refresh with faadb update"
// @Router /search [get].
func searchHandler(ctx *gin.Context, dbPath string) {
	var req searchRequest
	if err := ctx.ShouldBindQuery(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

		return
	}

	limit := faafile.DefaultSearchPageSize
	if req.Limit != nil {
		limit = *req.Limit
	}

	page, err := faafile.FindByNNumberPage(ctx.Request.Context(), dbPath, req.Term, req.Exact, limit, req.Cursor)
	if err != nil {
		writeSearchError(ctx, req.Term, err)

		return
	}

	searchResult := searchResponse{Records: results.ToJSONRecords(page.Records), NextCursor: page.NextCursor}
	if !page.UpdatedAt.IsZero() {
		date := page.UpdatedAt.UTC().Format(time.DateOnly)
		searchResult.DatabaseUpdatedDate = &date
	}

	if req.PrettyPrint {
		ctx.IndentedJSON(http.StatusOK, searchResult)
	} else {
		ctx.JSON(http.StatusOK, searchResult)
	}
}

// writeSearchError maps search errors to HTTP responses. It logs backend
// failures and gives clients a generic message for those failures.
func writeSearchError(ctx *gin.Context, term string, err error) {
	status, message := http.StatusInternalServerError, "search failed"

	switch {
	case errors.Is(err, faafile.ErrEmptySearchTerm), errors.Is(err, faafile.ErrInvalidSearchPageSize),
		errors.Is(err, faafile.ErrInvalidSearchCursor):
		status, message = http.StatusBadRequest, err.Error()
	case errors.Is(err, faafile.ErrStaleSearchCursor):
		status, message = http.StatusConflict, err.Error()
	case errors.Is(err, faafile.ErrSearchSnapshotUnavailable):
		status, message = http.StatusServiceUnavailable, err.Error()
	default:
		slog.Error("database query failed", "error", err, "term", term)
	}

	ctx.JSON(status, gin.H{"error": message})
}
