package faafile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// DatabaseFilename is the filename used in the faadb user configuration directory.
const DatabaseFilename = "faa_reg.sqlite"

// errEmptyDatabasePath reports an explicit --db flag with an empty value.
var errEmptyDatabasePath = errors.New("--db requires a non-empty database path")

// ResolveDatabasePath returns an absolute path to the selected database. If
// explicit is true, it requires a non-empty override. Otherwise it uses
// [DatabaseFilename] in the faadb subdirectory of [os.UserConfigDir].
func ResolveDatabasePath(override string, explicit bool) (string, error) {
	path := override
	if explicit {
		if path == "" {
			return "", errEmptyDatabasePath
		}
	} else {
		configDir, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("resolve default SQLite database directory (use --db PATH to specify a database): %w", err)
		}

		path = filepath.Join(configDir, "faadb", DatabaseFilename)
	}

	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve SQLite database %q: %w", path, err)
	}

	return absolute, nil
}
