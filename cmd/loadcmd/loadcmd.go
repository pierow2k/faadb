// Package loadcmd loads an FAA registration CSV file into a local SQLite database.
package loadcmd

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	_ "modernc.org/sqlite" // SQLite driver
)

const defaultCSVFilename = "MASTER.txt"
const (
	checkFile pathCheck = iota
	checkDir
)

type pathCheck int

// Config holds the application configuration populated from command-line flags.
type Config struct {
	CSVPath string // Alternate path for CSV source data.
	DBPath  string // Alternate path for database file.
}

// cfg is the global configuration instance for the application.
var cfg Config

var (
	errPathDoesNotExist = errors.New("path does not exist")
	errUnExpectedDir    = errors.New("expected file but found directory")
)

// init registers command-line flags for the command.
func init() {
	LoadCMD.Flags().StringVarP(&cfg.CSVPath, "csv", "c", "", "Alternate path to CSV file")
	LoadCMD.Flags().StringVarP(&cfg.DBPath, "db", "d", "faa_reg.sqlite", "Database file name")
}

// LoadCMD is the load sub-command for the faadb application.
var LoadCMD = &cobra.Command{
	Use:     "load",
	Short:   "Loads the FAA registration file from CSV to a SQLite database",
	Example: `  faadb load`,
	RunE:    runFunction,
}

// getCSVPath returns the full path to the user config directory using the default CSV filename.
func getCSVPath() (string, error) {
	if cfg.CSVPath != "" {
		return cfg.CSVPath, nil
	}

	csvPath, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("unable to determine os.UserConfigDir: %w", err)
	}

	return filepath.Join(csvPath, "faadb", defaultCSVFilename), nil
}

// pathExists verifies that a path is reachable on the filesystem.
//
// For checkFile, the path itself must exist (e.g. a file that will be read).
// For checkDir, only the path's parent directory must exist (e.g. a file
// that may be created).
func pathExists(path string, check pathCheck) error {
	target := path
	if check == checkDir {
		target = filepath.Dir(path)
	}

	info, err := os.Stat(target)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%w: %s: %w", errPathDoesNotExist, target, err)
		}

		return fmt.Errorf("unable to stat path %s: %w", target, err)
	}

	if check == checkFile && info.IsDir() {
		return fmt.Errorf("%w: %s", errUnExpectedDir, target)
	}

	return nil
}

// runFunction is the function that is executed when the root command is called.
func runFunction(cmd *cobra.Command, _ []string) error {
	csvPath, err := getCSVPath()
	if err != nil {
		return err
	}

	// The CSV file must already exist (we read from it).
	if err := pathExists(csvPath, checkFile); err != nil {
		return err
	}

	// The database file may not exist yet (it will be created), but its
	// parent directory must exist.
	if err := pathExists(cfg.DBPath, checkDir); err != nil {
		return err
	}

	slog.Info("Initializing database", "Database Path", cfg.DBPath)

	ctx := cmd.Context()

	database, err := newDatabase(ctx, cfg.DBPath)
	if err != nil {
		return fmt.Errorf("failed to initialize database: %w", err)
	}
	defer database.Close() //nolint:errcheck

	slog.Info("Database initialized. Starting CSV import...", "CSV Path", csvPath)

	return loadCSV(ctx, database, csvPath)
}
