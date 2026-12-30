package browser

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Remove is `camoufox remove <specifier>`: delete one install, asking first
// unless yes. A specifier names an install as `camoufox list` shows it:
// <repo>/<channel>/<version>-<build>, browsers/<repo>/<folder>, a build, a
// <version>-<build>, or <repo>/<stable|prerelease> for the latest of a channel.
func (e *Env) Remove(specifier string, yes bool) error {
	cfg, err := loadConfig(context.Background(), e.Cache)
	if err != nil {
		return err
	}
	target, ok := findInstalledSpec(listInstalled(e.Cache, cfg, e.Pin), specifier)
	if !ok {
		e.say("Version '%s' not found.\n", specifier)
		return nil
	}
	if !yes {
		if ok, err := e.confirm(fmt.Sprintf("Remove %s?", target.channelPath())); err != nil || !ok {
			return err
		}
	}
	if err := e.removeVersion(target); err != nil {
		return err
	}
	e.say("Removed %s\n", target.channelPath())
	return nil
}

// RemoveData is `camoufox remove` without a build: delete the whole cache
// directory, builds, config and GeoIP database, asking first unless yes.
func (e *Env) RemoveData(yes bool) error {
	entries, err := os.ReadDir(e.Cache)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && len(entries) == 0) {
		e.say("Nothing to remove.\n")
		return nil
	}
	if err != nil {
		return fmt.Errorf("browser: %w", err)
	}
	if !yes {
		if ok, err := e.confirm(fmt.Sprintf("Remove the camoufox data directory (%s)?", e.Cache)); err != nil || !ok {
			return err
		}
	}
	if err := os.RemoveAll(e.Cache); err != nil {
		return fmt.Errorf("browser: %w", err)
	}
	e.say("Removed camoufox data directory.\n")
	return nil
}

// removeVersion is multiversion.remove_version: the install's directory, the
// directories it leaves empty, and, when it was the active one, active_version
// moves to the newest of those left.
func (e *Env) removeVersion(v installedVersion) error {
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
	// A build that is not in use changes no config.json, and needs no lock.
	cfg, err := loadConfig(context.Background(), e.Cache)
	if err != nil || cfg.str("active_version") != v.relativePath() {
		return err
	}
	return updateConfig(context.Background(), e.Cache, e.Out, func(cfg userConfig) bool {
		if cfg.str("active_version") != v.relativePath() {
			return false
		}
		var next any
		if remaining := listInstalled(e.Cache, cfg, e.Pin); len(remaining) > 0 {
			next = remaining[0].relativePath()
		}
		cfg["active_version"] = next
		return true
	})
}
