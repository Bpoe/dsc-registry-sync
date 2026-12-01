package config

import (
	"errors"
	"os"
	"path/filepath"
)

const ManagedDirectory = "fleetsync"

// CheckLegacyLayout blocks publication while an old input or results subtree
// remains. The operator moves the entire tree with both daemons stopped.
func CheckLegacyLayout(configDir, resultsDir string) error {
	for _, dir := range []string{configDir, resultsDir} {
		_, err := os.Lstat(filepath.Join(dir, "dscregsync"))
		if err == nil {
			return errors.New("legacy dscregsync directory exists; migrate the managed inputs and results before starting fleetsyncd")
		}
		if !errors.Is(err, os.ErrNotExist) {
			return errors.New("cannot check for legacy managed directories")
		}
	}
	return nil
}
