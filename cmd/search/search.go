// Package search implements the search sub-command for the faadb application.
package search

import (
	"fmt"
	"io"
	"log/slog"
	"strconv"

	"github.com/pierow2k/faadb/internal/faafile"
	"github.com/pierow2k/faadb/internal/results"
	"github.com/spf13/cobra"
)

// config holds the application configuration populated from command-line flags.
type config struct {
	DBPath           string // Path to the registration SQLite database.
	ExactSearch      bool   // Search for exact match.
	OutputBrief      bool   // Output brief summary results.
	OutputColorTable bool   // Output as color table.
	OutputHTML       bool   // Output as HTML.
	OutputJSON       bool   // Output results as JSON.
	OutputMarkdown   bool   // Output as Markdown table.
	OutputTextTable  bool   // Output as ASCII table.
}

// New constructs the search command with its own flags.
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

// writeFormattedResults writes results in the selected output format.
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

// run searches and writes the results in the selected format.
func (cfg config) run(cmd *cobra.Command, arg []string, logger *slog.Logger) error {
	ctx := cmd.Context()

	databasePath, err := faafile.ResolveDatabasePath(cfg.DBPath, cmd.Flags().Changed("db"))
	if err != nil {
		return fmt.Errorf("select search database: %w", err)
	}

	logger.DebugContext(ctx, "set path to database", "dbPath", databasePath)

	nNumber := arg[0]

	records, err := faafile.FindByNNumber(ctx, databasePath, nNumber, cfg.ExactSearch)
	if err != nil {
		logger.ErrorContext(ctx, "database search failed", "error", err)

		return fmt.Errorf("search failed: %w", err)
	}

	if len(records) == 0 {
		logger.InfoContext(ctx, "No matching records found", "N-Number", nNumber)

		return nil
	}

	logger.InfoContext(ctx, "found "+strconv.Itoa(len(records))+" matching record(s)")

	return cfg.writeFormattedResults(cmd.OutOrStdout(), records)
}
