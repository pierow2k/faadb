// Package search implements the search sub-command for the faadb application.
package search

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"time"

	"github.com/pierow2k/faadb/internal/faafile"
	"github.com/pierow2k/faadb/internal/results"
	"github.com/spf13/cobra"
)

// staleDataAge is the elapsed time after which a refresh is recommended.
const staleDataAge = 90 * 24 * time.Hour

// config stores the database selection, match mode, and output flags for one search command.
type config struct {
	DBPath           string // DBPath is the path supplied with --db.
	ExactSearch      bool   // ExactSearch requires a full N-number match.
	OutputBrief      bool   // OutputBrief selects a CSV summary.
	OutputColorTable bool   // OutputColorTable records an explicit choice of the default color format.
	OutputHTML       bool   // OutputHTML selects HTML tables.
	OutputJSON       bool   // OutputJSON selects a JSON array.
	OutputMarkdown   bool   // OutputMarkdown selects Markdown tables.
	OutputTextTable  bool   // OutputTextTable selects plain-text tables.
}

// New returns a search command with independent flag values. The command
// writes results to its output stream and sends diagnostics to logger,
// which must be non-nil.
func New(logger *slog.Logger) *cobra.Command {
	var cfg config

	command := &cobra.Command{
		Use:   "search <N-number>",
		Short: "Lookup aircraft registration by N-Number",
		Long: `The search command retrieves aircraft registration information for a
given N-Number.`,
		Example: `  faadb search 733T  # All records containing 733T
  faadb search --exact N1776X # Exact match`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return cfg.run(cmd, args, logger)
		},
	}

	command.Flags().StringVar(&cfg.DBPath, "db", "",
		"SQLite database path (default: faadb/faa_reg.sqlite under your user configuration directory)")
	command.Flags().BoolVarP(&cfg.ExactSearch, "exact", "e", false, "Search term must match exactly.")
	command.Flags().BoolVarP(&cfg.OutputBrief, "brief", "b", false, "Output brief summary results")
	command.Flags().BoolVarP(&cfg.OutputColorTable, "color", "c", false, "Output as color table")
	command.Flags().BoolVarP(&cfg.OutputHTML, "html", "x", false, "Output as HTML")
	command.Flags().BoolVarP(&cfg.OutputJSON, "json", "j", false, "Output as JSON")
	command.Flags().BoolVarP(&cfg.OutputMarkdown, "markdown", "m", false, "Output as Markdown table.")
	command.Flags().BoolVarP(&cfg.OutputTextTable, "text", "t", false, "Output as ASCII text table.")
	command.MarkFlagsMutuallyExclusive(
		"brief", "color", "html", "json", "markdown", "text",
	)

	return command
}

// writeFormattedResults writes records in the selected format, defaulting
// to a color table.
func (cfg config) writeFormattedResults(writer io.Writer, records []faafile.Record) error {
	write := func(err error, format string) error {
		if err != nil {
			return fmt.Errorf("%s write failed: %w", format, err)
		}

		return nil
	}

	switch {
	case cfg.OutputBrief:
		return write(results.WriteBriefResults(writer, records), "brief results")
	case cfg.OutputTextTable:
		return write(results.WriteTextTable(writer, records), "text table")
	case cfg.OutputHTML:
		return write(results.WriteHTML(writer, records), "HTML")
	case cfg.OutputJSON:
		return write(results.WriteJSON(writer, records), "JSON")
	case cfg.OutputMarkdown:
		return write(results.WriteMarkdown(writer, records), "markdown")
	default:
		return write(results.WriteColorTable(writer, records), "color table")
	}
}

// run looks up the validated N-number argument in the selected database.
// A search with no matches succeeds and reports the outcome through logger.
func (cfg config) run(cmd *cobra.Command, arg []string, logger *slog.Logger) error {
	ctx := cmd.Context()

	explicit := cmd.Flags().Changed("db")

	databasePath, err := faafile.ResolveDatabasePath(cfg.DBPath, explicit)
	if err != nil {
		return fmt.Errorf("select search database: %w", err)
	}

	logger.DebugContext(ctx, "set path to database", "dbPath", databasePath)

	nNumber := arg[0]

	result, err := faafile.FindByNNumberWithMetadata(ctx, databasePath, nNumber, cfg.ExactSearch)
	if err != nil {
		logger.ErrorContext(ctx, "database search failed", "error", err)

		return fmt.Errorf("search failed: %w", err)
	}

	var override string
	if explicit {
		override = databasePath
	}

	logDataFreshness(ctx, logger, result.UpdatedAt, time.Now(), override)

	records := result.Records
	if len(records) == 0 {
		logger.InfoContext(ctx, "No matching records found", "N-Number", nNumber)

		return nil
	}

	logger.InfoContext(ctx, "found "+strconv.Itoa(len(records))+" matching record(s)")

	return cfg.writeFormattedResults(cmd.OutOrStdout(), records)
}

// logDataFreshness reports the snapshot date and recommends an update when needed.
func logDataFreshness(ctx context.Context, logger *slog.Logger, updatedAt, now time.Time, override string) {
	hint := "Run faadb update to refresh it."
	if override != "" {
		hint = "Run faadb update with the same --db path."
		logger = logger.With("path", override)
	}

	if updatedAt.IsZero() {
		logger.InfoContext(ctx, "FAA data update date is unknown. "+hint)

		return
	}

	logger.InfoContext(ctx, "using FAA data from "+updatedAt.UTC().Format(time.DateOnly))

	if now.After(updatedAt.Add(staleDataAge)) {
		logger.WarnContext(ctx, "FAA data is more than 90 days old. "+hint)
	}
}
