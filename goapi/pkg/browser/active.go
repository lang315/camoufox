package browser

import (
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
//     The build is found by name and recorded as active_version.
//   - Otherwise the install active_version names.
//   - Otherwise, when the user chose nothing, the newest install, recorded as
//     active_version.
//
// Python writes config.json on the two recorded cases, and so does this.
func activePath(cache string, pin *Pin) (string, error) {
	cfg := loadConfig(cache)
	if p := effectivePin(cfg, pin); p != nil {
		for _, inst := range listInstalled(cache, cfg) {
			if p.matches(inst.RepoName, inst.Version, inst.Build) {
				return inst.Dir, record(cache, cfg, inst)
			}
		}
		return "", nil
	}
	if active := cfg.str("active_version"); active != "" {
		dir := filepath.Join(cache, filepath.FromSlash(active))
		if _, err := os.Stat(filepath.Join(dir, "version.json")); err == nil {
			return dir, nil
		}
	}
	if explicitChoice(cfg) {
		return "", nil
	}
	if installed := listInstalled(cache, cfg); len(installed) > 0 {
		return installed[0].Dir, record(cache, cfg, installed[0])
	}
	return "", nil
}

// record makes inst the active_version of cfg, when it is not already.
func record(cache string, cfg userConfig, inst installedVersion) error {
	if cfg.str("active_version") == inst.relativePath() {
		return nil
	}
	cfg["active_version"] = inst.relativePath()
	return saveConfig(cache, cfg)
}
