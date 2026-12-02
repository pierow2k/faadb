// Package updatedb implements the update sub-command for the faadb application.
package updatedb

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/pierow2k/faadb/internal/faafile"
	"github.com/spf13/cobra"
)

const dataFileURL = "https://registry.faa.gov/database/ReleasableAircraft.zip"

// New constructs the update command with its own dependencies and flags.
func New(client *http.Client, logger *slog.Logger) *cobra.Command {
	updater := faafile.NewUpdater(client, logger)

	var databasePath string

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

			logger.InfoContext(ctx, "starting database update", "path", databasePath)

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

	command.Flags().StringVar(&databasePath, "db", faafile.DefaultDatabasePath, "Path to the registration database")
	command.Flags().BoolVar(&transactionLog, "transaction-log", false, "Write changes to a timestamped JSON Lines file")

	return command
}
