package camoufox

import (
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
)

// DefaultAddon names an addon the browser bundles. A launch WithUBlock loads it.
type DefaultAddon string

// UBO is uBlock Origin.
const UBO DefaultAddon = "UBO"

// allDefaultAddons is addons.py DefaultAddons.
var allDefaultAddons = []DefaultAddon{UBO}

// defaultAddons is addons.py add_default_addons: the extracted addons
// the build at exe bundles under addons/, minus exclude. A build that bundles
// none still launches, with a warning, as it does in Python.
func defaultAddons(exe string, exclude []DefaultAddon, warn io.Writer) []string {
	var paths []string
	for _, a := range allDefaultAddons {
		if slices.Contains(exclude, a) {
			continue
		}
		path := buildFile(exe, filepath.Join("addons", string(a)))
		if !fileExists(filepath.Join(path, "manifest.json")) {
			text := strings.NewReplacer("{addon}", string(a), "{path}", path).Replace(warningTexts["addon_not_bundled"])
			fmt.Fprint(warn, "camoufox: RuntimeWarning: ", goapiNames.Replace(text), "\n")
			continue
		}
		paths = append(paths, path)
	}
	return paths
}
