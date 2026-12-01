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

var (
	databasePath   string
	transactionLog bool
)

// UpdateCmd downloads the FAA registration data and refreshes the SQLite database.
var UpdateCmd = &cobra.Command{
	Use:   "update",
	Short: "Download FAA registrations and refresh the SQLite database",
	Example: `  faadb update
  faadb update --db ./registrations.sqlite --transaction-log`,
	Args: cobra.NoArgs,
	RunE: runFunction,
}

func init() {
	UpdateCmd.Flags().StringVar(&databasePath, "db", faafile.DefaultDatabasePath, "Path to the registration database")
	UpdateCmd.Flags().BoolVar(&transactionLog, "transaction-log", false, "Write changes to a timestamped JSON Lines file")
}

func runFunction(cmd *cobra.Command, _ []string) error {
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	slog.InfoContext(ctx, "starting database update", "path", databasePath)

	result, err := faafile.Update(ctx, http.DefaultClient, dataFileURL, databasePath, transactionLog)
	if err != nil {
		return fmt.Errorf("update FAA registrations: %w", err)
	}

	slog.Info("database updated", "path", databasePath, "aircraft records", result.Records)

	if result.LogPath != "" {
		slog.Info("transaction log written", "path", result.LogPath)
	}

	return nil
}
