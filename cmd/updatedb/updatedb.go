// Package updatedb implements the faadb update command for refreshing the local registration database.
package updatedb

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/pierow2k/faadb/internal/faafile"
	"github.com/spf13/cobra"
)

const (
	dataFileURL = "https://registry.faa.gov/database/ReleasableAircraft.zip"
	// defaultDirectoryMode restricts access to new database directories to their owner on Unix.
	defaultDirectoryMode = 0o700
)

// New returns an update command with independent flag values. It uses
// client for downloads and logger for progress. Both dependencies must be non-nil.
// Running the command creates the default database directory when needed.
func New(client *http.Client, logger *slog.Logger) *cobra.Command {
	updater := faafile.NewUpdater(client, logger)

	var overridePath string

	var transactionLog bool

	command := &cobra.Command{
		Use:   "update",
		Short: "Download FAA registrations and refresh the SQLite database",
		Example: `  faadb update
  faadb update --db ./registrations.sqlite --transaction-log`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()

			explicit := cmd.Flags().Changed("db")

			databasePath, err := faafile.ResolveDatabasePath(overridePath, explicit)
			if err != nil {
				return fmt.Errorf("select update database: %w", err)
			}

			logger.InfoContext(ctx, "starting database update", "path", databasePath)

			if !explicit {
				dir := filepath.Dir(databasePath)
				if err := os.MkdirAll(dir, defaultDirectoryMode); err != nil {
					return fmt.Errorf("create default SQLite database directory %q: %w", dir, err)
				}
			}

			result, err := updater.Update(ctx, dataFileURL, databasePath, transactionLog)
			if err != nil {
				return fmt.Errorf("update FAA registrations: %w", err)
			}

			logger.InfoContext(ctx, "database updated", "path", databasePath, "aircraft records", result.Records)

			if result.LogPath != "" {
				logger.InfoContext(ctx, "transaction log written", "path", result.LogPath)
			}

			return nil
		},
	}

	command.Flags().StringVar(&overridePath, "db", "",
		"SQLite database path (default: faadb/faa_reg.sqlite under your user configuration directory)")
	command.Flags().BoolVar(&transactionLog, "transaction-log", false, "Write changes to a timestamped JSON Lines file")

	return command
}
