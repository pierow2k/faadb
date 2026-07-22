// Package search implements the search sub-command for the nlookup application.
package search

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"

	"github.com/pierow2k/nlookup/cmd/updatedb"
	"github.com/pierow2k/nlookup/internal/faadb"
	"github.com/pierow2k/nlookup/internal/results"
	"github.com/spf13/cobra"
)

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

// Set temporary values for versioning. These are overwritten by linker flags
// in the Makefile at compile time.
var (
	BuildDate     = "YYYY-MM-DDTHH:MM:SS-0000"
	CopyrightDate = "2026"
	Version       = "v0.0.0-dev"
	License       = "Licensed under the MIT License <https://opensource.org/licenses/MIT>"
)

// SearchCmd is the search sub-command for the nlookup application.
var SearchCmd = &cobra.Command{
	Use:   "search",
	Short: "Lookup aircraft registration by N-Number",
	Long: `The search sub-command retrieves aircraft registration information for a
given N-Number.`,
	Example: `  nlookup search 733T  # All records containing 733T
  nlookup search --exact N1776X # Exact match`,
	Version: fmt.Sprintf(
		"%s - built %s\nCopyright © %s Pierow2k\n%s",
		Version, BuildDate, CopyrightDate, License,
	),
	RunE: runFunction,
}

// init registers command-line flags for the command.
func init() {
	SearchCmd.Flags().BoolVarP(&cfg.OutputBrief, "brief", "b", false,
		"Output brief summary results")
	SearchCmd.Flags().BoolVarP(&cfg.OutputColorTable, "color", "c", false,
		"Output as color table")
	SearchCmd.Flags().BoolVarP(&cfg.OutputHTML, "html", "x", false,
		"Output as HTML")
	SearchCmd.Flags().BoolVarP(&cfg.OutputJSON, "json", "j", false,
		"Output as JSON")
	SearchCmd.Flags().BoolVarP(&cfg.OutputMarkdown, "markdown", "m", false,
		"Output as Markdown table.")
	SearchCmd.Flags().BoolVarP(&cfg.OutputTextTable, "text", "t", false,
		"Output as ASCII text table.")
	SearchCmd.Flags().BoolVarP(&cfg.ExactSearch, "exact", "e", false,
		"Search term must match exactly.")

	SearchCmd.AddCommand(updatedb.UpdateCmd) // Register subcommand.
}

func getDatabasePath() (string, error) {
	dbPath, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("unable to determine os.UserConfigDir: %w", err)
	}

	return filepath.Join(dbPath, "nlookup", "MASTER.txt"), nil
}

// outputType writes results in the selected output format.
func outputType(writer io.Writer, records []faadb.Record) error {
	if cfg.OutputBrief {
		results.WriteBriefResults(writer, records)
	} else if cfg.OutputTextTable {
		// Print all fields from result as a text table.
		err := results.WriteTextTable(writer, records)
		if err != nil {
			return fmt.Errorf("text table write failed: %w", err)
		}
	} else if cfg.OutputHTML {
		// Print all fields from result as HTML table.
		err := results.WriteHTML(writer, records)
		if err != nil {
			return fmt.Errorf("HTML write failed: %w", err)
		}
	} else if cfg.OutputJSON {
		// Print results as JSON
		err := results.WriteJSON(writer, records)
		if err != nil {
			return fmt.Errorf("JSON write failed: %w", err)
		}
	} else if cfg.OutputMarkdown {
		// Print all fields from result as Markdown table.
		err := results.WriteMarkdown(writer, records)
		if err != nil {
			return fmt.Errorf("markdown write failed: %w", err)
		}
	} else {
		// Print all fields from result as a color table.
		err := results.WriteColorTable(writer, records)
		if err != nil {
			return fmt.Errorf("color table write failed: %w", err)
		}
	}

	return nil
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

	outputType(cmd.OutOrStdout(), records)

	return nil
}
