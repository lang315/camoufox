package browser

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/lang315/camoufox/goapi/pkg/geoip"
)

// installedLabel is multiversion.installed_label: what tells coexisting installs
// apart, the date of the release or the start of its sha.
func (e *Env) installedLabel(i installedVersion) string {
	if date := formatAssetDate(i.CreatedAt, e.Now); date != "" {
		return date
	}
	return shaPrefix(i.SHA256, 8)
}

// List is `camoufox list [installed|all]`: the builds in the cache, or all the
// builds the last sync found, as a tree.
func (e *Env) List(mode string, showPaths bool) error {
	if mode == "all" {
		return e.listAll(showPaths)
	}
	return e.listInstalled(showPaths)
}

func (e *Env) listInstalled(showPaths bool) error {
	cfg, err := loadConfig(context.Background(), e.Cache)
	if err != nil {
		return err
	}
	installed := listInstalled(e.Cache, cfg, e.Pin)
	if len(installed) == 0 {
		e.say("No versions installed.\n")
		e.say("Run `camoufox fetch` to install.\n")
	} else {
		e.say("Installed versions:\n\n")
		for i, v := range installed {
			last := i == len(installed)-1 || installed[i+1].RepoName != v.RepoName
			if i == 0 || installed[i-1].RepoName != v.RepoName {
				e.say("%s/", v.RepoName)
				if showPaths {
					e.say(" -> %s", filepath.Join(e.Cache, "browsers", v.RepoName))
				}
				e.say("\n")
			}
			e.say("    %sv%s (%s)", branch(last), v.fullString(), channelType(v.Prerelease))
			if tag := e.installedLabel(v); tag != "" {
				e.say(" (%s)", tag)
			}
			if v.Active {
				e.say(" (active)")
			}
			e.say("\n")
		}
	}

	e.say("\ngeoip/")
	dir := filepath.Join(e.Cache, "geoip")
	_, err = os.Stat(dir)
	if err != nil {
		e.say("\n    └── Not configured\n")
		return nil
	}
	if showPaths {
		e.say(" -> %s", dir)
	}
	e.say("\n")
	name, mmdb, err := geoip.ActiveDatabase(e.Cache)
	if err != nil {
		e.say("    └── %v\n", err) // the saved source is gone from repos.yml
		return nil
	}
	if _, err := os.Stat(mmdb); err != nil {
		e.say("    └── Not downloaded\n")
		return nil
	}
	e.say("    └── %s (%s)\n", filepath.Base(mmdb), name)
	return nil
}

func branch(last bool) string {
	if last {
		return "└── "
	}
	return "├── "
}

func (e *Env) listAll(showPaths bool) error {
	if !repoCacheExists(e.Cache) {
		e.say("No repo cache found. Run 'camoufox sync' first.\n")
		return nil
	}
	cfg, err := loadConfig(context.Background(), e.Cache)
	if err != nil {
		return err
	}
	// Python keys the installs by build alone, the last of a build winning.
	byBuild := map[string]installedVersion{}
	for _, v := range listInstalled(e.Cache, cfg, e.Pin) {
		byBuild[v.Build] = v
	}
	e.say("Available versions:\n\n")
	for _, repo := range loadRepoCache(e.Cache).Repos {
		e.say("%s/\n", repo.Name)
		versions := latestPerBuild(repo.Versions)
		for i, v := range versions {
			e.say("    %sv%s (%s)", branch(i == len(versions)-1), v.vb(), channelType(v.IsPrerelease))
			if inst, ok := byBuild[v.Build]; ok {
				if inst.Active {
					e.say(" (installed, active)")
				} else {
					e.say(" (installed)")
				}
				if showPaths {
					e.say(" -> %s", inst.Dir)
				}
			}
			e.say("\n")
		}
		e.say("\n")
	}
	return nil
}

// findInstalledSpec is __main__._find_installed: the install a channel path,
// relative path, build or full version names, or the latest of a
// <repo>/<stable|prerelease> channel.
func findInstalledSpec(installed []installedVersion, specifier string) (installedVersion, bool) {
	spec := strings.ToLower(specifier)
	parts := strings.Split(spec, "/")
	for _, v := range installed {
		if strings.ToLower(v.channelPath()) == spec || strings.ToLower(v.relativePath()) == spec ||
			strings.ToLower(v.Build) == spec || strings.ToLower(v.fullString()) == spec {
			return v, true
		}
		if len(parts) == 2 && v.RepoName == parts[0] && strings.ToLower(v.fullString()) == parts[1] {
			return v, true
		}
	}
	if len(parts) == 2 && (parts[1] == "stable" || parts[1] == "prerelease") {
		for _, v := range installed {
			if v.RepoName == parts[0] && v.Prerelease == (parts[1] == "prerelease") {
				return v, true
			}
		}
	}
	return installedVersion{}, false
}

func label(v installedVersion) string {
	if v.SHA256 == "" {
		return v.channelPath()
	}
	return v.channelPath() + " (" + shaPrefix(v.SHA256, 8) + ")"
}

// Active is `camoufox active`: the build in use, or the one that is chosen and
// not fetched.
func (e *Env) Active() error {
	cfg, err := loadConfig(context.Background(), e.Cache)
	if err != nil {
		return err
	}
	pinned := cfg.str("pinned")
	channel, err := cfg.channel()
	if err != nil {
		return err
	}
	installed := listInstalled(e.Cache, cfg, e.Pin)

	if pin := effectivePin(cfg, e.Pin); pin != nil {
		if v, ok := findInstalledSpec(installed, pin.RepoName+"/"+pin.Spec()); ok {
			e.say("%s (paired with this release)\n", label(v))
		} else {
			e.say("%s/%s (paired with this release) (not fetched)\n", pin.RepoName, pin.Spec())
		}
		return nil
	}
	if pinned != "" {
		var target installedVersion
		var ok bool
		if sha := cfg.str("pinned_sha"); sha != "" {
			for _, v := range installed {
				if v.SHA256 == sha {
					target, ok = v, true
					break
				}
			}
		} else {
			target, ok = findInstalledSpec(installed, strings.ToLower(channel)+"/"+pinned)
		}
		if ok {
			e.say("%s\n", label(target))
		} else {
			e.say("%s/%s (not fetched)\n", strings.ToLower(channel), pinned)
		}
		return nil
	}
	if v, ok := activeInstall(installed); ok {
		e.say("%s\n", label(v))
		return nil
	}
	e.say("%s (not fetched)\n", strings.ToLower(channel))
	return nil
}
