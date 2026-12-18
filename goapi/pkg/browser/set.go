package browser

import (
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
	cfg := LoadConfig(e.Cache)
	for _, key := range []string{"channel", "pinned", "pinned_sha", "active_version"} {
		delete(cfg, key)
	}
	if err := SaveConfig(e.Cache, cfg); err != nil {
		return err
	}
	e.say("Using the paired browser: %s %s (%s)\n", e.Pin.RepoName, e.Pin.Spec(), e.Pin.Tag)
	e.say("Run 'camoufox fetch' if it is not installed.\n")
	return nil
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
	case 2:
		if !validChannelType(parts[1]) {
			e.say("Unknown channel type '%s'. Use 'stable' or 'prerelease'.\n", parts[1])
			return nil
		}
		return e.setChannel(parts[0], parts[1])
	case 1:
		repoName, spec = defaultName, parts[0]
	case 3:
		if !validChannelType(parts[1]) {
			e.say("Unknown channel type '%s'. Use 'stable' or 'prerelease'.\n", parts[1])
			return nil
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
	repoData, ok := LoadRepoCache(e.Cache).repo(repoName)
	if !ok {
		e.say("Repo '%s' not in cache. Run 'camoufox sync'.\n", strings.ToLower(repoName))
		return nil
	}
	picked, sha, ok := resolveSpec(repoData.Versions, strings.TrimLeft(spec, "v"))
	if !ok {
		e.say("Version '%s' not found in %s.\n", spec, strings.ToLower(repoName))
		return nil
	}
	ctype := "stable"
	if picked.IsPrerelease {
		ctype = "prerelease"
	}
	count := 0
	for _, v := range repoData.Versions {
		if v.vb() == picked.vb() {
			count++
		}
	}
	inst, installed := findInstall(picked.vb(), picked.sha(), ListInstalled(e.Cache, LoadConfig(e.Cache)), count)
	return e.setPinned(repoData.Name, ctype, picked, inst, installed, sha)
}

func validChannelType(s string) bool { return s == "stable" || s == "prerelease" }

// setChannel is __main__._set_channel: follow a channel, and use its latest
// build at once when that is installed.
func (e *Env) setChannel(repoName, channelType string) error {
	cfg := LoadConfig(e.Cache)
	cfg["channel"] = repoName + "/" + channelType
	delete(cfg, "pinned")
	delete(cfg, "pinned_sha")

	if repoData, ok := LoadRepoCache(e.Cache).repo(repoName); ok {
		for _, v := range repoData.Versions {
			if v.IsPrerelease != (channelType == "prerelease") {
				continue
			}
			for _, inst := range ListInstalled(e.Cache, cfg) {
				if inst.Build == v.Build && inst.RepoName == repoName {
					cfg["active_version"] = inst.RelativePath()
					if err := SaveConfig(e.Cache, cfg); err != nil {
						return err
					}
					e.say("Channel: %s/%s\n", repoName, channelType)
					e.say("Using latest: %s (installed)\n", inst.ChannelPath())
					return nil
				}
			}
			break // only the first of the channel is the latest
		}
	}
	delete(cfg, "active_version")
	if err := SaveConfig(e.Cache, cfg); err != nil {
		return err
	}
	e.say("Channel: %s/%s\n", repoName, channelType)
	e.say("Run 'camoufox fetch' to install latest.\n")
	return nil
}

// setPinned is __main__._set_pinned: pin a build, to one dated asset when sha
// is given.
func (e *Env) setPinned(repoName, channelType string, v CachedVersion, inst Installed, installed bool, sha string) error {
	cfg := LoadConfig(e.Cache)
	cfg["channel"] = strings.ToLower(repoName) + "/" + channelType
	cfg["pinned"] = v.vb()
	tag := ""
	if sha != "" {
		cfg["pinned_sha"] = sha
		tag = fmt.Sprintf(" (%s)", sha[:min(8, len(sha))])
	} else {
		delete(cfg, "pinned_sha")
	}
	display := strings.ToLower(repoName) + "/" + channelType + "/" + v.vb() + tag
	if installed {
		cfg["active_version"] = inst.RelativePath()
	} else {
		delete(cfg, "active_version")
	}
	if err := SaveConfig(e.Cache, cfg); err != nil {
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
