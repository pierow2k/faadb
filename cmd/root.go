// Package cmd implements the command-line interface for the nlookup application.
package cmd

import (
	"context"
	"errors"
	"fmt"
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

func printBriefRecord(records []faadb.Record) {
	for i, record := range records {
		fmt.Printf("\n--- Record %d ---\n", i+1)
		fmt.Printf("N-Number:    N%s\n", record.NNumber)
		fmt.Printf("Name:        %s\n", record.Name)
		fmt.Printf("Location:    %s, %s %s\n", record.City, record.State, record.ZipCode)
		fmt.Printf("Aircraft:    %s (%s)\n", record.MfrMdlCode, record.YearMfr)
	}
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
		printBriefRecord(records)
	} else {
		// Print all fields from result as an ASCII table.
		printDetailRecord(cmd, records)
	}

	return nil
}
