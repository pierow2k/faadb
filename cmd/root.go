// Package cmd implements the command-line interface for the nlookup application.
package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/pierow2k/nlookup/internal/faadb"
	"github.com/spf13/cobra"
)

// Set temporary values for versioning. These are overwritten by linker flags
// in the Makefile at compile time.
var (
	BuildDate     = "YYYY-MM-DDTHH:MM:SS-0000"
	CopyrightDate = "2026"
	Version       = "v0.0.0-dev"
	License       = "Licensed under the MIT License <https://opensource.org/licenses/MIT>"
)

// rootCmd is the main command for the nlookup application.
// It represents the base command when called without any subcommands.
var rootCmd = &cobra.Command{
	Use:   "nlookup",
	Short: "Lookup aircraft registration by N-Number",
	Long: `A longer description for nlookup that spans multiple
lines and likely contains examples and usage of using your application.`,
	Example: `  # Include usage examples here
  nlookup --help`,
	Version: fmt.Sprintf(
		"%s - built %s\nCopyright © %s Pierow2k\n%s",
		Version, BuildDate, CopyrightDate, License,
	),
	// Args: cobra.ExactArgs(1), // Ensure exactly one argument is provided
	RunE: runFunction,
}

// Execute executes the root command and will exit with a non-zero status
// code if an error occurs. Execute adds any child commands to the root
// command automatically.
func Execute() {
	err := rootCmd.Execute()
	if err != nil {
		os.Exit(1)
	}
}

// init registers command-line flags for the command.
func init() {
	rootCmd.Flags().BoolP("brief", "b", false, "Only print summary data")
	rootCmd.Flags().BoolP("exact", "e", false, "Match search string exactly")
	rootCmd.Flags().BoolP("update", "u", false, "Update registration database and exit")
}

func getDatabasePath() (string, error) {
	dbPath, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("unable to determine os.UserConfigDir: %w", err)
	}

	return filepath.Join(dbPath, "nlookup", "MASTER.txt"), nil
}

func updateDatabase(dbPath string) error {
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	slog.Info("settings", "dbPath", dbPath)

	aircraftRecords, err := faadb.DownloadMaster(
		ctx,
		"https://registry.faa.gov/database/ReleasableAircraft.zip",
		dbPath,
	)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			slog.Warn("download canceled")

			return fmt.Errorf("download canceled: %w", err)
		}

		slog.Warn("download failed")

		return fmt.Errorf("download failed: %w", err)
	}

	slog.Info("database updated successfully", "aircraft records", aircraftRecords)

	return nil
}

func WriteBriefResults(writer io.Writer, records []faadb.Record) {
	totalRecords := len(records)
	for i, record := range records {
		if totalRecords > 1 {
			fmt.Printf("--- Record %d of %d ---\n", i+1, totalRecords)
		}

		fmt.Fprintf(writer, "N-Number: %s\n", formatNNumber(record.NNumber))
		fmt.Fprintf(writer, "Name:     %s\n", record.Name)
		fmt.Fprintf(writer, "Location: %s, %s %s\n", record.City, record.State, record.ZipCode)
		fmt.Fprintf(writer, "Aircraft: %s (%s)\n", record.MfrMdlCode, record.YearMfr)
	}
}

// WriteJSON prints the results as JSON.
// func WriteColorTable(writer io.Writer, records []faadb.Record) error
// func WriteJSON(records []faadb.Record) error {
func WriteJSON(writer io.Writer, records []faadb.Record) error {
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling JSON: %w", err)
	}

	fmt.Fprintln(writer, string(data))

	return nil
}

// runFunction is the function that is executed when the root command is called.
func runFunction(cmd *cobra.Command, arg []string) error {
	briefOutput, _ := cmd.Flags().GetBool("brief")
	exactMatch, _ := cmd.Flags().GetBool("exact")
	updateFlag, _ := cmd.Flags().GetBool("update")

	dbPath, err := getDatabasePath()
	if err != nil {
		return err
	}

	slog.Debug("set path to database", "dbPath", dbPath)

	if updateFlag {
		err := updateDatabase(dbPath)
		if err != nil {
			return err
		}

		return nil
	}

	nNumber := arg[0]

	records, err := faadb.FindByNNumber(dbPath, nNumber, exactMatch)
	if err != nil {
		slog.Error("database search failed", "error", err)

		return fmt.Errorf("search failed: %w", err)
	}

	if len(records) == 0 {
		slog.Info("No matching records found", "N-Number", nNumber)

		return nil
	}

	slog.Info("found " + strconv.Itoa(len(records)) + " matching record(s)")

	if briefOutput {
		WriteBriefResults(cmd.OutOrStdout(), records)
	} else {
		// Print all fields from result as a color table.
		// WriteColorTable(cmd.OutOrStdout(), records)

		// Print all fields from result as a text table.
		// WriteTextTable(cmd.OutOrStdout(), records)

		// Print all fields from result as TSV (Tab-Separated Values).
		// WriteTSV(cmd.OutOrStdout(), records)

		// Print all fields from result as HTML table.
		// WriteHTML(cmd.OutOrStdout(), records)

		// Print all fields from result as Markdown table.
		// WriteMarkdown(cmd.OutOrStdout(), records)

		// Print results as JSON
		WriteJSON(cmd.OutOrStdout(), records)
	}

	return nil
}
