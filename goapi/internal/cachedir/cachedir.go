// Package cachedir locates the directory the Python, TypeScript and Go
// launchers share for downloaded data.
package cachedir

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var goos = runtime.GOOS

// User is platformdirs.user_cache_dir("camoufox"), as the TypeScript
// launcher's paths.ts computes it.
func User() (string, error) {
	switch goos {
	case "windows":
		// platformdirs asks the shell for Local AppData, which LOCALAPPDATA names;
		// paths.ts reads the variable and falls back to the home's AppData\Local.
		base := os.Getenv("LOCALAPPDATA")
		if !filepath.IsAbs(base) {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", fmt.Errorf("locate cache dir: %w", err)
			}
			base = filepath.Join(home, "AppData", "Local")
		}
		// The app author (which defaults to the app name), the app name, then Cache.
		return filepath.Join(base, "camoufox", "camoufox", "Cache"), nil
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
