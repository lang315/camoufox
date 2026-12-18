package browser

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/lang315/camoufox/goapi/pkg/geoip"
)

// installedLabel is multiversion.installed_label: what tells coexisting installs
// apart, the date of the release or the start of its sha.
func (e *Env) installedLabel(i Installed) string {
	if date := formatAssetDate(i.CreatedAt, e.Now); date != "" {
		return date
	}
	return i.SHA256[:min(8, len(i.SHA256))]
}

func buildType(prerelease bool) string {
	if prerelease {
		return "prerelease"
	}
	return "stable"
}

// List is `camoufox list [installed|all]`: the builds in the cache, or all the
// builds the last sync found, as a tree.
func (e *Env) List(mode string, showPaths bool) error {
	if mode == "all" {
		e.listAll(showPaths)
		return nil
	}
	e.listInstalled(showPaths)
	return nil
}

func (e *Env) listInstalled(showPaths bool) {
	installed := ListInstalled(e.Cache, LoadConfig(e.Cache))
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
			e.say("    %sv%s (%s)", branch(last), v.FullString(), buildType(v.Prerelease))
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
	_, err := os.Stat(dir)
	if err != nil {
		e.say("\n    └── Not configured\n")
		return
	}
	if showPaths {
		e.say(" -> %s", dir)
	}
	e.say("\n")
	name, mmdb, err := geoip.ActiveDatabase(e.Cache)
	if err != nil {
		e.say("    └── %v\n", err) // the saved source is gone from repos.yml
		return
	}
	if _, err := os.Stat(mmdb); err != nil {
		e.say("    └── Not downloaded\n")
		return
	}
	e.say("    └── %s (%s)\n", filepath.Base(mmdb), name)
}

func branch(last bool) string {
	if last {
		return "└── "
	}
	return "├── "
}

func (e *Env) listAll(showPaths bool) {
	if !repoCacheExists(e.Cache) {
		e.say("No repo cache found. Run 'camoufox sync' first.\n")
		return
	}
	// Python keys the installs by build alone, the last of a build winning.
	byBuild := map[string]Installed{}
	for _, v := range ListInstalled(e.Cache, LoadConfig(e.Cache)) {
		byBuild[v.Build] = v
	}
	e.say("Available versions:\n\n")
	for _, repo := range LoadRepoCache(e.Cache).Repos {
		e.say("%s/\n", repo.Name)
		versions := latestPerBuild(repo.Versions)
		for i, v := range versions {
			e.say("    %sv%s (%s)", branch(i == len(versions)-1), v.vb(), buildType(v.IsPrerelease))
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
}

// findInstalledSpec is __main__._find_installed: the install a channel path,
// relative path, build or full version names, or the latest of a
// <repo>/<stable|prerelease> channel.
func findInstalledSpec(installed []Installed, specifier string) (Installed, bool) {
	spec := strings.ToLower(specifier)
	parts := strings.Split(spec, "/")
	for _, v := range installed {
		if strings.ToLower(v.ChannelPath()) == spec || strings.ToLower(v.RelativePath()) == spec ||
			strings.ToLower(v.Build) == spec || strings.ToLower(v.FullString()) == spec {
			return v, true
		}
		if len(parts) == 2 && v.RepoName == parts[0] && strings.ToLower(v.FullString()) == parts[1] {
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
	return Installed{}, false
}

func label(v Installed) string {
	if v.SHA256 == "" {
		return v.ChannelPath()
	}
	return v.ChannelPath() + " (" + v.SHA256[:min(8, len(v.SHA256))] + ")"
}

// Active is `camoufox active`: the build in use, or the one that is chosen and
// not fetched.
func (e *Env) Active() error {
	cfg := LoadConfig(e.Cache)
	pinned := cfg.Str("pinned")
	channel := cfg.Str("channel")
	if channel == "" {
		var err error
		if channel, err = defaultChannel(); err != nil {
			return err
		}
	}
	installed := ListInstalled(e.Cache, cfg)

	if pin := effectivePin(cfg, e.Pin); pin != nil {
		if v, ok := findInstalledSpec(installed, pin.RepoName+"/"+pin.Spec()); ok {
			e.say("%s (paired with this release)\n", label(v))
		} else {
			e.say("%s/%s (paired with this release) (not fetched)\n", pin.RepoName, pin.Spec())
		}
		return nil
	}
	if pinned != "" {
		var target Installed
		var ok bool
		if sha := cfg.Str("pinned_sha"); sha != "" {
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
	for _, v := range installed {
		if v.Active {
			e.say("%s\n", label(v))
			return nil
		}
	}
	e.say("%s (not fetched)\n", strings.ToLower(channel))
	return nil
}
