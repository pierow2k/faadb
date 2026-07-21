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
	rootCmd.Flags().BoolP("update", "u", false, "Update registration database")
}

func updateDatabase() error {
	dbPath, err := os.UserConfigDir()
	if err != nil {
		return fmt.Errorf("unable to determine os.UserConfigDir: %w", err)
	}

	dbPath = filepath.Join(dbPath, "nlookup", "MASTER.txt")

	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	slog.Info("settings", "dbPath", dbPath)

	err = faadb.DownloadMaster(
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

	return nil
}

// runFunction is the function that is executed when the root command is called.
func runFunction(cmd *cobra.Command, _ []string) error {
	// Parse command-line flags.
	updateFlag, _ := cmd.Flags().GetBool("update")

	if updateFlag {
		err := updateDatabase()
		if err != nil {
			return err
		}
	}

	return nil
}
