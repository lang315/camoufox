package browser

import (
	"fmt"
	"os"
	"path/filepath"
)

// Remove is `camoufox remove <specifier>`: delete one install, asking first
// unless yes. A specifier names an install as `camoufox list` shows it:
// <repo>/<channel>/<version>-<build>, browsers/<repo>/<folder>, a build, a
// <version>-<build>, or <repo>/<stable|prerelease> for the latest of a channel.
func (e *Env) Remove(specifier string, yes bool) error {
	cfg := LoadConfig(e.Cache)
	target, ok := findInstalledSpec(ListInstalled(e.Cache, cfg), specifier)
	if !ok {
		e.say("Version '%s' not found.\n", specifier)
		return nil
	}
	if !yes && !e.confirm(fmt.Sprintf("Remove %s?", target.ChannelPath())) {
		return nil
	}
	if err := e.removeVersion(target); err != nil {
		return err
	}
	e.say("Removed %s\n", target.ChannelPath())
	return nil
}

// removeVersion is multiversion.remove_version: the install's directory, the
// directories it leaves empty, and, when it was the active one, active_version
// moves to the newest of those left.
func (e *Env) removeVersion(v Installed) error {
	e.say("Removing: %s\n", v.Dir)
	if err := os.RemoveAll(v.Dir); err != nil {
		return fmt.Errorf("browser: %w", err)
	}
	browsers := filepath.Join(e.Cache, "browsers")
	for _, dir := range []string{filepath.Dir(v.Dir), browsers} {
		if entries, err := os.ReadDir(dir); err == nil && len(entries) == 0 {
			if err := os.Remove(dir); err != nil {
				return fmt.Errorf("browser: %w", err)
			}
		}
	}
	cfg := LoadConfig(e.Cache)
	if cfg.Str("active_version") == v.RelativePath() {
		var next any
		if remaining := ListInstalled(e.Cache, cfg); len(remaining) > 0 {
			next = remaining[0].RelativePath()
		}
		cfg["active_version"] = next
		return SaveConfig(e.Cache, cfg)
	}
	return nil
}
