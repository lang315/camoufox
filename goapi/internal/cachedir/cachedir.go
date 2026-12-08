// Package cachedir locates the directory the Python, TypeScript and Go
// launchers share for downloaded data.
package cachedir

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var goos = runtime.GOOS

// User is platformdirs.user_cache_dir("camoufox").
func User() (string, error) {
	switch goos {
	case "windows":
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			return "", errors.New("LOCALAPPDATA is not set")
		}
		return filepath.Join(base, "camoufox", "Cache"), nil
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("locate cache dir: %w", err)
		}
		return filepath.Join(home, "Library", "Caches", "camoufox"), nil
	}
	base := os.Getenv("XDG_CACHE_HOME")
	if strings.TrimSpace(base) == "" { // platformdirs: blank means unset, anything else is taken as-is
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("locate cache dir: %w", err)
		}
		base = filepath.Join(home, ".cache")
	}
	return filepath.Join(base, "camoufox"), nil
}
