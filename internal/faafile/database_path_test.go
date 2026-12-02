package faafile_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/pierow2k/faadb/cmd"
	"github.com/pierow2k/faadb/internal/faafile"
)

//nolint:paralleltest // The config directory environment and working directory are process-wide.
func TestDefaultDatabaseCLI(t *testing.T) {
	t.Chdir(t.TempDir())

	configDir := setTestConfigHome(t, filepath.Join(t.TempDir(), "config with spaces"))
	path := filepath.Join(configDir, "faadb", faafile.DatabaseFilename)

	const number = "100AA"

	if _, err := runDatabaseCLI(t, http.DefaultClient, searchCommand, number); err == nil ||
		!strings.Contains(err.Error(), strconv.Quote(path)) {
		t.Fatalf("search error = %v, want missing database at %q", err, path)
	}

	assertPathAbsent(t, filepath.Dir(path))

	client := archiveClient(t, fixtureHeader, fixtureRow("00000001", number))
	if _, err := runDatabaseCLI(t, client, "update"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("default database at %q: %v", path, err)
	}

	assertPathAbsent(t, faafile.DatabaseFilename)
	assertCLISearch(t, nil, number)
}

//nolint:paralleltest // The config directory environment and working directory are process-wide.
func TestDatabaseOverridesWithoutConfigDirectory(t *testing.T) {
	t.Chdir(t.TempDir())
	setTestConfigHome(t, "")

	const number = "100AA"

	if _, err := runDatabaseCLI(t, http.DefaultClient, searchCommand, number); err == nil ||
		!strings.Contains(err.Error(), "--db PATH") {
		t.Fatalf("search error = %v, want guidance to supply an explicit path", err)
	}

	for _, flag := range []string{"--help", "--version"} {
		if _, err := runDatabaseCLI(t, http.DefaultClient, flag); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := runDatabaseCLI(t, http.DefaultClient, searchCommand, databaseFlag, "", number); err == nil ||
		!strings.Contains(err.Error(), "non-empty database path") {
		t.Fatalf("search with empty override = %v, want an invalid path error", err)
	}

	client := archiveClient(t, fixtureHeader, fixtureRow("00000001", number))
	for _, path := range []string{"relative path.sqlite", filepath.Join(t.TempDir(), "absolute path.sqlite")} {
		if _, err := runDatabaseCLI(t, client, "update", databaseFlag, path); err != nil {
			t.Fatal(err)
		}

		assertCLISearch(t, []string{databaseFlag, path}, number)
	}
}

func TestDatabaseOverrideRequiresExistingParent(t *testing.T) {
	t.Parallel()

	parent := filepath.Join(t.TempDir(), "missing")
	path := filepath.Join(parent, faafile.DatabaseFilename)
	client := archiveClient(t, fixtureHeader, fixtureRow("00000001", "100AA"))

	if _, err := runDatabaseCLI(t, client, "update", databaseFlag, path); err == nil {
		t.Fatal("update succeeded with a missing parent for an explicit path")
	}

	assertPathAbsent(t, parent)
}

func TestLinuxConfigDirectoryOverride(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("XDG_CONFIG_HOME applies on Linux")
	}

	setTestConfigHome(t, t.TempDir())

	configDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configDir)

	want := filepath.Join(configDir, "faadb", faafile.DatabaseFilename)
	if got, err := faafile.ResolveDatabasePath("", false); err != nil || got != want {
		t.Fatalf("default database = (%q, %v), want %q", got, err, want)
	}

	t.Setenv("XDG_CONFIG_HOME", "relative-config")

	if _, err := faafile.ResolveDatabasePath("", false); err == nil || !strings.Contains(err.Error(), "--db PATH") {
		t.Fatalf("relative config directory error = %v, want guidance to supply an explicit path", err)
	}
}

func setTestConfigHome(t *testing.T, directory string) string {
	t.Helper()

	switch runtime.GOOS {
	case "windows":
		t.Setenv("AppData", directory)

		return directory
	case "darwin", "ios":
		t.Setenv("HOME", directory)

		return filepath.Join(directory, "Library", "Application Support")
	case "plan9":
		t.Setenv("home", directory)

		return filepath.Join(directory, "lib")
	default:
		t.Setenv("XDG_CONFIG_HOME", "")
		t.Setenv("HOME", directory)

		return filepath.Join(directory, ".config")
	}
}

func assertPathAbsent(t *testing.T, path string) {
	t.Helper()

	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected %q to be absent, stat error = %v", path, err)
	}
}

func assertCLISearch(t *testing.T, flags []string, number string) {
	t.Helper()

	args := append([]string{searchCommand, "--exact", "--json", number}, flags...)

	output, err := runDatabaseCLI(t, http.DefaultClient, args...)
	if err != nil || !strings.Contains(output, number) {
		t.Fatalf("search = (%q, %v), want a record for %q", output, err, number)
	}
}

func runDatabaseCLI(t *testing.T, client *http.Client, args ...string) (string, error) {
	t.Helper()

	var output bytes.Buffer

	command := cmd.New(client, slog.New(slog.DiscardHandler))
	command.SetArgs(args)
	command.SetOut(&output)
	command.SetErr(io.Discard)

	if err := command.ExecuteContext(t.Context()); err != nil {
		return output.String(), fmt.Errorf("run fixture command: %w", err)
	}

	return output.String(), nil
}
