package browser

import (
	"context"
	"fmt"
	"strings"
)

// SetRelease is `camoufox set --release`: forget any explicit choice and use the
// browser this library pairs with.
func (e *Env) SetRelease() error {
	if e.Pin == nil {
		e.say("This camoufox is a development copy; it pairs with no particular browser.\n")
		return nil
	}
	if err := e.updateConfig(func(cfg userConfig) {
		for _, key := range []string{"channel", "pinned", "pinned_sha", "active_version"} {
			delete(cfg, key)
		}
	}); err != nil {
		return err
	}
	e.say("Using the paired browser: %s %s (%s)\n", e.Pin.RepoName, e.Pin.Spec(), e.Pin.Tag)
	e.say("Run 'camoufox fetch' if it is not installed.\n")
	return nil
}

func (e *Env) updateConfig(edit func(userConfig)) error {
	return updateConfig(context.Background(), e.Cache, e.Out, func(cfg userConfig) bool {
		edit(cfg)
		return true
	})
}

// Set is `camoufox set <specifier>`: <repo>/<channel> follows a channel,
// <version>-<build> pins a build of the default repository, and
// <repo>/<channel>/<version>-<build> pins one of any. A <version>-<build>-<sha8>
// pins one dated release of a build. A specifier that names nothing is reported
// and changes nothing.
func (e *Env) Set(specifier string) error {
	defaultName, _, err := loadRepos()
	if err != nil {
		return err
	}
	parts := strings.Split(strings.ToLower(specifier), "/")
	var repoName, spec string
	switch len(parts) {
	case 1:
		repoName, spec = defaultName, parts[0]
	case 2, 3:
		if !validChannelType(parts[1]) {
			e.say("Unknown channel type '%s'. Use 'stable' or 'prerelease'.\n", parts[1])
			return nil
		}
		if len(parts) == 2 {
			return e.setChannel(parts[0], parts[1])
		}
		repoName, spec = parts[0], parts[2]
	default:
		e.say("Invalid specifier '%s'.\n", specifier)
		e.say("Use: version-build, repo/channel, or repo/channel/version-build\n")
		return nil
	}
	if !repoCacheExists(e.Cache) {
		e.say("No repo cache found. Run 'camoufox sync' first.\n")
		return nil
	}
	repoData, ok := loadRepoCache(e.Cache).repo(repoName)
	if !ok {
		e.say("Repo '%s' not in cache. Run 'camoufox sync'.\n", strings.ToLower(repoName))
		return nil
	}
	picked, sha, ok := resolveSpec(repoData.Versions, strings.TrimLeft(spec, "v"))
	if !ok {
		e.say("Version '%s' not found in %s.\n", spec, strings.ToLower(repoName))
		return nil
	}
	count := 0
	for _, v := range repoData.Versions {
		if v.vb() == picked.vb() {
			count++
		}
	}
	cfg, err := loadConfig(context.Background(), e.Cache)
	if err != nil {
		return err
	}
	inst, installed := findInstall(picked.vb(), picked.sha(), listInstalled(e.Cache, cfg, e.Pin), count)
	return e.setPinned(repoData.Name, channelType(picked.IsPrerelease), picked, inst, installed, sha)
}

func validChannelType(s string) bool { return s == "stable" || s == "prerelease" }

// setChannel is __main__._set_channel: follow a channel, and use its latest
// build at once when that is installed.
func (e *Env) setChannel(repoName, channelType string) error {
	latest, installed := e.latestInstalled(repoName, channelType)
	if err := e.updateConfig(func(cfg userConfig) {
		cfg["channel"] = repoName + "/" + channelType
		delete(cfg, "pinned")
		delete(cfg, "pinned_sha")
		if installed {
			cfg["active_version"] = latest.relativePath()
		} else {
			delete(cfg, "active_version")
		}
	}); err != nil {
		return err
	}
	e.say("Channel: %s/%s\n", repoName, channelType)
	if installed {
		e.say("Using latest: %s (installed)\n", latest.channelPath())
	} else {
		e.say("Run 'camoufox fetch' to install latest.\n")
	}
	return nil
}

// latestInstalled is the install of the channel's latest build in the last sync.
func (e *Env) latestInstalled(repoName, channelType string) (installedVersion, bool) {
	repoData, _ := loadRepoCache(e.Cache).repo(repoName)
	for _, v := range repoData.Versions {
		if v.IsPrerelease != (channelType == "prerelease") {
			continue
		}
		for _, inst := range listInstalled(e.Cache, nil, nil) {
			if inst.Build == v.Build && inst.RepoName == repoName {
				return inst, true
			}
		}
		break // only the first of the channel is the latest
	}
	return installedVersion{}, false
}

// setPinned is __main__._set_pinned: pin a build, to one dated asset when sha
// is given.
func (e *Env) setPinned(repoName, channelType string, v cachedVersion, inst installedVersion, installed bool, sha string) error {
	tag := ""
	if sha != "" {
		tag = fmt.Sprintf(" (%s)", shaPrefix(sha, 8))
	}
	display := strings.ToLower(repoName) + "/" + channelType + "/" + v.vb() + tag
	if err := e.updateConfig(func(cfg userConfig) {
		cfg["channel"] = strings.ToLower(repoName) + "/" + channelType
		cfg["pinned"] = v.vb()
		if sha != "" {
			cfg["pinned_sha"] = sha
		} else {
			delete(cfg, "pinned_sha")
		}
		if installed {
			cfg["active_version"] = inst.relativePath()
		} else {
			delete(cfg, "active_version")
		}
	}); err != nil {
		return err
	}
	if installed {
		e.say("Pinned: %s (installed)\n", display)
	} else {
		e.say("Pinned: %s\n", display)
		e.say("Run 'camoufox fetch' to install.\n")
	}
	return nil
}
