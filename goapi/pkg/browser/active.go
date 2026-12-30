package browser

import (
	"context"
	"io"
	"os"
	"path/filepath"
)

// explicitChoice is browser_pin.is_explicit_choice: the user chose a channel or
// a build themselves.
func explicitChoice(cfg userConfig) bool { return cfg.str("channel") != "" || cfg.str("pinned") != "" }

// effectivePin is browser_pin.effective_pin: the library's pin, unless the user
// chose otherwise.
func effectivePin(cfg userConfig, pin *Pin) *Pin {
	if explicitChoice(cfg) {
		return nil
	}
	return pin
}

// activePath is multiversion.get_active_path: the install a launch runs, or ""
// when there is none to run.
//
//   - A library released with a browser (pin) runs that build, whatever is
//     marked active, unless config.json holds a channel or a pin of the user's.
//     The build is found by name and nothing is recorded: upstream's package
//     shares the folder and launches whatever active_version names.
//   - Otherwise the install active_version names.
//   - Otherwise, when the user chose nothing, the newest install, recorded as
//     active_version.
//
// Python writes config.json on the recorded case, and so does this. The
// record is decided again under the lock, on the config it changes: the user may
// have chosen another build since the first look. No record, no write, so a
// cache the user cannot write still launches the install it names.
func activePath(ctx context.Context, cache string, pin *Pin, out io.Writer) (string, error) {
	cfg, err := loadConfig(ctx, cache)
	if err != nil {
		return "", err
	}
	dir, record := chooseActive(cache, cfg, pin)
	if !record {
		return dir, nil
	}
	err = updateConfig(ctx, cache, out, func(cfg userConfig) bool {
		dir, record = chooseActive(cache, cfg, pin)
		return record
	})
	return dir, err
}

// chooseActive is activePath's choice. record is whether it set cfg's
// active_version.
func chooseActive(cache string, cfg userConfig, pin *Pin) (dir string, record bool) {
	if effectivePin(cfg, pin) != nil {
		inst, _ := activeInstall(listInstalled(cache, cfg, pin))
		return inst.Dir, false
	}
	if active := cfg.str("active_version"); active != "" {
		dir := filepath.Join(cache, filepath.FromSlash(active))
		if _, err := os.Stat(filepath.Join(dir, "version.json")); err == nil {
			return dir, false
		}
	}
	if explicitChoice(cfg) {
		return "", false
	}
	if installed := listInstalled(cache, cfg, pin); len(installed) > 0 {
		cfg["active_version"] = installed[0].relativePath()
		return installed[0].Dir, true
	}
	return "", false
}
