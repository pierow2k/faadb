// Package cmd implements the command-line interface for the faadb application.
package cmd

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"

	"github.com/pierow2k/faadb/cmd/search"
	"github.com/pierow2k/faadb/cmd/servercmd"
	"github.com/pierow2k/faadb/cmd/updatedb"
	"github.com/spf13/cobra"
)

var (
	// BuildDate is the build timestamp shown by --version. The linker sets it for release builds.
	BuildDate = "YYYY-MM-DDTHH:MM:SS-0000"
	// CopyrightDate is the copyright year shown by --version. The linker sets it for release builds.
	CopyrightDate = "2026"
	// Version is the release identifier shown by --version. The linker sets it for release builds.
	Version = "v0.0.0-dev"
	// License is the license notice shown by --version.
	License = "Licensed under the MIT License <https://opensource.org/licenses/MIT>"
)

// New returns a fresh faadb command tree. It uses client for FAA downloads
// and logger for command diagnostics. Both dependencies must be non-nil.
func New(client *http.Client, logger *slog.Logger) *cobra.Command {
	root := &cobra.Command{
		Use:   "faadb",
		Short: "Lookup aircraft registration by N-Number",
		Long: `faadb retrieves aircraft registration information for a given N-Number.
It uses a local copy of the registration data for offline use and has the
ability to retrieve updated data from the FAA on demand. It can output the
registration information in a number of different output formats.`,
		Example: `  faadb search N1776X  # Search by N-Number
  faadb update  # Update the local database`,
		Version: fmt.Sprintf(
			"%s - built %s\nCopyright © %s Pierow2k\n%s",
			Version, BuildDate, CopyrightDate, License,
		),
	}

	root.CompletionOptions.HiddenDefaultCmd = true
	root.AddCommand(search.New(logger), updatedb.New(client, logger), servercmd.New(logger))

	return root
}

// Execute runs the CLI with the default HTTP client and logger. It exits
// with status 1 if the command fails.
func Execute() {
	if err := New(http.DefaultClient, slog.Default()).Execute(); err != nil {
		os.Exit(1)
	}
}
