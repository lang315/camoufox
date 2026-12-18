package browser

import (
	"os"
	"path/filepath"
)

// explicitChoice is browser_pin.is_explicit_choice: the user chose a channel or
// a build themselves.
func explicitChoice(cfg Config) bool { return cfg.Str("channel") != "" || cfg.Str("pinned") != "" }

// effectivePin is browser_pin.effective_pin: the library's pin, unless the user
// chose otherwise.
func effectivePin(cfg Config, pin *Pin) *Pin {
	if explicitChoice(cfg) {
		return nil
	}
	return pin
}

// ActivePath is multiversion.get_active_path: the install a launch runs, or ""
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
func ActivePath(cache string, pin *Pin) (string, error) {
	cfg := LoadConfig(cache)
	if p := effectivePin(cfg, pin); p != nil {
		for _, inst := range ListInstalled(cache, cfg) {
			if p.matches(inst.RepoName, inst.Version, inst.Build) {
				return inst.Dir, record(cache, cfg, inst)
			}
		}
		return "", nil
	}
	if active := cfg.Str("active_version"); active != "" {
		dir := filepath.Join(cache, filepath.FromSlash(active))
		if _, err := os.Stat(filepath.Join(dir, "version.json")); err == nil {
			return dir, nil
		}
	}
	if explicitChoice(cfg) {
		return "", nil
	}
	if installed := ListInstalled(cache, cfg); len(installed) > 0 {
		return installed[0].Dir, record(cache, cfg, installed[0])
	}
	return "", nil
}

// record makes inst the active_version of cfg, when it is not already.
func record(cache string, cfg Config, inst Installed) error {
	if cfg.Str("active_version") == inst.RelativePath() {
		return nil
	}
	cfg["active_version"] = inst.RelativePath()
	return SaveConfig(cache, cfg)
}
