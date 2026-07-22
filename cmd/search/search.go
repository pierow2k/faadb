// Package search implements the search sub-command for the nlookup application.
package search

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"

	"github.com/pierow2k/nlookup/internal/faadb"
	"github.com/pierow2k/nlookup/internal/results"
	"github.com/spf13/cobra"
)

// registrationDataFile is the file name of the local database file.
const registrationDataFile = "MASTER.txt"

// Config holds the application configuration populated from command-line flags.
type Config struct {
	ExactSearch      bool // Search for exact match.
	OutputBrief      bool // Output brief summary results.
	OutputColorTable bool // Output as color table.
	OutputHTML       bool // Output as HTML.
	OutputJSON       bool // Output results as JSON.
	OutputMarkdown   bool // Output as Markdown table.
	OutputTextTable  bool // Output as ASCII table.
}

// cfg is the global configuration instance for the application.
var cfg Config

// SearchCmd is the search sub-command for the nlookup application.
var SearchCmd = &cobra.Command{
	Use:   "search",
	Short: "Lookup aircraft registration by N-Number",
	Long: `The search sub-command retrieves aircraft registration information for a
given N-Number.`,
	Example: `  nlookup search 733T  # All records containing 733T
  nlookup search --exact N1776X # Exact match`,
	RunE: runFunction,
}

// init registers command-line flags for the command.
func init() {
	SearchCmd.Flags().BoolVarP(&cfg.ExactSearch, "exact", "e", false, "Search term must match exactly.")
	SearchCmd.Flags().BoolVarP(&cfg.OutputBrief, "brief", "b", false, "Output brief summary results")
	SearchCmd.Flags().BoolVarP(&cfg.OutputColorTable, "color", "c", false, "Output as color table")
	SearchCmd.Flags().BoolVarP(&cfg.OutputHTML, "html", "x", false, "Output as HTML")
	SearchCmd.Flags().BoolVarP(&cfg.OutputJSON, "json", "j", false, "Output as JSON")
	SearchCmd.Flags().BoolVarP(&cfg.OutputMarkdown, "markdown", "m", false, "Output as Markdown table.")
	SearchCmd.Flags().BoolVarP(&cfg.OutputTextTable, "text", "t", false, "Output as ASCII text table.")
	SearchCmd.MarkFlagsMutuallyExclusive(
		"brief", "color", "html", "json", "markdown", "text",
	)
}

// getDatabasePath returns the full path to the internal database file.
func getDatabasePath() (string, error) {
	dbPath, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("unable to determine os.UserConfigDir: %w", err)
	}

	return filepath.Join(dbPath, "nlookup", registrationDataFile), nil
}

// writeFormattedResults writes results in the selected output format.
func writeFormattedResults(writer io.Writer, records []faadb.Record) error {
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

// runFunction is the function that is executed when the root command is called.
func runFunction(cmd *cobra.Command, arg []string) error {
	dbPath, err := getDatabasePath()
	if err != nil {
		return err
	}

	slog.Debug("set path to database", "dbPath", dbPath)

	nNumber := arg[0]

	records, err := faadb.FindByNNumber(dbPath, nNumber, cfg.ExactSearch)
	if err != nil {
		slog.Error("database search failed", "error", err)

		return fmt.Errorf("search failed: %w", err)
	}

	if len(records) == 0 {
		slog.Info("No matching records found", "N-Number", nNumber)

		return nil
	}

	slog.Info("found " + strconv.Itoa(len(records)) + " matching record(s)")

	return writeFormattedResults(cmd.OutOrStdout(), records)
}
