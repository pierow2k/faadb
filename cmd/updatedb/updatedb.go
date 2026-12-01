// Package updatedb implements the update sub-command for the faadb application.
package updatedb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/pierow2k/faadb/internal/faafile"
	"github.com/spf13/cobra"
)

const (
	dataFileURL = "https://registry.faa.gov/database/ReleasableAircraft.zip"
	// registrationDataFile is the file name of the local database file.
	registrationDataFile = "MASTER.txt"
)

// UpdateCmd is the update sub-command for the faadb application.
var UpdateCmd = &cobra.Command{
	Use:   "update",
	Short: "Update the local FAA registration database",
	Long: `The update command retrieves the most recent copy of the FAA
registration database and installs it for use by the faadb application.`,
	Example: `  faadb update`,
	RunE:    runFunction,
}

// init registers command-line flags for the command.
func init() {
}

func getDatabasePath() (string, error) {
	dbPath, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("unable to determine os.UserConfigDir: %w", err)
	}

	return filepath.Join(dbPath, "faadb", registrationDataFile), nil
}

// updateDatabase calls DownloadMaster to download and updated the local
// aircraft registration database.
func updateDatabase(dbPath string) error {
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	slog.Info("settings", "dbPath", dbPath)

	aircraftRecords, err := faafile.Update(
		ctx,
		dataFileURL,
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

	slog.Info("database updated", "aircraft records", aircraftRecords)

	return nil
}

// runFunction is the function that is executed when the update command is called.
func runFunction(_ *cobra.Command, _ []string) error {
	dbPath, err := getDatabasePath()
	if err != nil {
		return err
	}

	err = updateDatabase(dbPath)
	if err != nil {
		return err
	}

	slog.Info("database updated successfully")

	return nil
}
