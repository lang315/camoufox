package camoufox

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// buildFirefoxVersion is the major Firefox version of the build at exe, from its
// own application.ini, as python/src/camoufox/utils.py resolve_verstr reads it:
// beside the executable, or in Contents/Resources for a macOS app bundle's
// Contents/MacOS. A build that names none fails, since claiming another build's
// version would leak in the user agent (#574).
func buildFirefoxVersion(exe string) (string, error) {
	dir := filepath.Dir(exe)
	if filepath.Base(dir) == "MacOS" {
		dir = filepath.Join(filepath.Dir(dir), "Resources")
	}
	ini := filepath.Join(dir, "application.ini")
	data, err := os.ReadFile(ini)
	if err != nil {
		return "", fmt.Errorf("camoufox: read the browser's version: %w", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if v, ok := strings.CutPrefix(line, "Version="); ok {
			if major, _, _ := strings.Cut(strings.TrimSpace(v), "."); major != "" {
				return major, nil
			}
		}
	}
	return "", fmt.Errorf("camoufox: %s names no Version", ini)
}
