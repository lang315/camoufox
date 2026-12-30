package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Fetch is `camoufox fetch [version]`: install the build the library pairs
// with, the one config.json chooses or the newest of its channel, or the build
// version names (<version>-<build>, <repo>/<version>-<build> or
// <repo>/<channel>/<version>-<build>).
func (e *Env) Fetch(ctx context.Context, version string) error {
	_, b, paired, err := e.ResolveFetch(ctx, version)
	if err != nil {
		return err
	}
	return e.update(ctx, b, paired)
}

// ResolveFetch is the choice __main__.fetch makes: the entry and the build to
// install, and whether it is the paired one, which asks no confirmation.
func (e *Env) ResolveFetch(ctx context.Context, version string) (Repo, Build, bool, error) {
	defaultName, repos, err := loadRepos()
	if err != nil {
		return Repo{}, Build{}, false, err
	}
	cfg, err := loadConfig(ctx, e.Cache)
	if err != nil {
		return Repo{}, Build{}, false, err
	}
	var pin *Pin
	if version == "" {
		pin = effectivePin(cfg, e.Pin)
	}
	var repoName, spec, tag string
	switch {
	case version != "":
		parts := strings.Split(strings.ToLower(version), "/")
		switch len(parts) {
		case 1:
			repoName, spec = defaultName, parts[0]
		case 2, 3:
			repoName, spec = parts[0], parts[len(parts)-1]
		default:
			return Repo{}, Build{}, false, failf("Format: version-build, repo/version-build, or repo/channel/version-build")
		}
		spec = strings.TrimLeft(spec, "v")
		tag = "v" + spec
	case pin != nil:
		repoName, spec, tag = pin.RepoName, pin.Spec(), pin.Tag
	}
	if tag != "" {
		r, b, ok, err := e.taggedBuild(ctx, repos, repoName, tag, spec)
		if err != nil || ok {
			return r, b, pin != nil, err
		}
	}
	r, b, err := e.syncedBuild(ctx, repos, cfg, repoName, spec, pin)
	return r, b, pin != nil, err
}

// taggedBuild is __main__._tagged_build: the build spec names, read from its
// own release with one API call. Not found when the source has no such tag:
// early builds were published under others.
func (e *Env) taggedBuild(ctx context.Context, repos []Repo, repoName, tag, spec string) (Repo, Build, bool, error) {
	r, ok := findRepo(repos, repoName)
	if !ok {
		return Repo{}, Build{}, false, nil
	}
	rel, err := e.releaseByTag(ctx, r, tag)
	if err != nil {
		return Repo{}, Build{}, false, failf("Error: %v", err)
	}
	if rel == nil {
		return Repo{}, Build{}, false, nil
	}
	builds, err := e.releaseBuilds(r, e.Platform, *rel, e.interfaceOf(ctx), false)
	if err != nil {
		return Repo{}, Build{}, false, failf("Error: %v", err)
	}
	for _, b := range builds {
		if b.Version+"-"+b.Build == spec {
			b.Repo, b.RepoName = r.Repos[0], strings.ToLower(r.Name)
			return r, b, true, nil
		}
	}
	return Repo{}, Build{}, false, nil
}

// releaseByTag is pkgman.tagged_versions' lookup: the release tagged tag in the
// first of the entry's repositories that has it, nil when none does.
func (e *Env) releaseByTag(ctx context.Context, r Repo, tag string) (*githubRelease, error) {
	for _, repo := range r.Repos {
		rel, err := getRelease(ctx, repo, tag)
		if isNotFound(err) {
			continue
		}
		return rel, err
	}
	return nil, nil
}

func getRelease(ctx context.Context, repo, tag string) (*githubRelease, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	url := "https://api.github.com/repos/" + repo + "/releases/tags/" + tag
	resp, err := get(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("get release %s of %s: %w", tag, repo, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, newStatusError(resp.StatusCode, "get release %s of %s: %s: status %d", tag, repo, url, resp.StatusCode)
	}
	var rel githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return nil, fmt.Errorf("get release %s of %s: %w", tag, repo, err)
	}
	return &rel, nil
}

// syncedBuild is __main__._synced_build: sync every source, then resolve against
// the cache the fetch was asked for: spec, the release's pin, or the user's pin
// or channel.
func (e *Env) syncedBuild(ctx context.Context, repos []Repo, cfg userConfig, repoName, spec string, pin *Pin) (Repo, Build, error) {
	if err := e.Sync(ctx, "", ""); err != nil {
		return Repo{}, Build{}, err
	}
	cache := loadRepoCache(e.Cache)
	var repoData cachedRepo
	var found bool
	var picked cachedVersion
	switch {
	case pin != nil:
		if repoData, found = cache.repo(repoName); found {
			picked, found = pinTarget(repoData.Versions, spec, "")
		}
		if !found {
			return Repo{}, Build{}, failf("%s, the browser this camoufox release pairs with, is not in %s's releases. Run 'camoufox sync' and try again.", pin.Tag, repoName)
		}
	case spec != "":
		if data, ok := cache.repo(repoName); ok {
			repoData = data
			picked, _, found = resolveSpec(repoData.Versions, spec)
		}
	case cfg.str("pinned") != "":
		channel := cfg.str("channel")
		repoName, _, _ = strings.Cut(channel, "/")
		if data, ok := cache.repo(repoName); ok {
			repoData = data
			picked, found = pinTarget(repoData.Versions, cfg.str("pinned"), cfg.str("pinned_sha"))
		}
	default:
		channel, err := cfg.channel()
		if err != nil {
			return Repo{}, Build{}, err
		}
		repoName, ctype, _ := strings.Cut(channel, "/")
		if ctype == "" {
			ctype = "stable"
		}
		if data, ok := cache.repo(repoName); ok {
			repoData = data
			for _, v := range latestPerBuild(repoData.Versions) {
				if v.IsPrerelease == (ctype == "prerelease") {
					picked, found = v, true
					break
				}
			}
		}
	}
	if !found {
		if spec != "" {
			for _, v := range cache.Incompatible {
				if strings.EqualFold(v.Repo, repoName) && v.Version+"-"+v.Build == spec {
					return Repo{}, Build{}, failf("%s", incompatibleMessage(v.Build, v.Version, v.Interface))
				}
			}
		}
		missing := spec
		if missing == "" {
			missing = repoName
		}
		return Repo{}, Build{}, failf("Version '%s' not found in cache. Run 'camoufox sync'.", missing)
	}
	r, ok := findRepo(repos, repoData.Name)
	if !ok {
		return Repo{}, Build{}, failf("%s is no longer one of the repositories repos.yml lists. Run 'camoufox sync'.", repoData.Name)
	}
	return r, picked.build(r), nil
}

// build is the Build of a cache entry, which carries what a sync recorded: the
// asset's id, size and update time are not in version.json for an install made
// from it.
func (v cachedVersion) build(r Repo) Build {
	b := Build{Repo: r.Repos[0], RepoName: strings.ToLower(r.Name), Version: v.Version, Build: v.Build, URL: v.URL,
		SHA256: v.sha(), Prerelease: v.IsPrerelease, Asset: githubAsset{CreatedAt: v.created()}, Interface: 1}
	if v.Interface != nil {
		b.Interface = *v.Interface
	}
	return b
}

// update is CamoufoxUpdate.update: install b unless that build is the one in
// use, asking first for a prerelease unless it is the paired build.
func (e *Env) update(ctx context.Context, b Build, paired bool) error {
	verstr := b.Version + "-" + b.Build
	var current *installedVersion
	dir, err := activePath(ctx, e.Cache, e.Pin, e.Out)
	if err != nil {
		return err
	}
	cfg, err := loadConfig(ctx, e.Cache)
	if err != nil {
		return err
	}
	for _, i := range listInstalled(e.Cache, cfg, e.Pin) {
		if dir != "" && i.Dir == dir {
			current = &i
			break
		}
	}
	// update_needed: two releases can carry the same version and build, so
	// the asset's sha256 decides when both are known.
	if current != nil && current.fullString() == verstr && (current.SHA256 == "" || b.SHA256 == "" || current.SHA256 == b.SHA256) {
		e.say("Camoufox binaries up to date!\n")
		e.say("Current version: v%s\n", verstr)
		return nil
	}
	if b.Prerelease && !paired {
		e.say("Warning: v%s is a prerelease version!\n", verstr)
		confirmed, err := e.confirm("Continue with prerelease installation?")
		if errors.Is(err, ErrAborted) { // update catches click.Abort
			confirmed = false
		} else if err != nil {
			return err
		}
		if !confirmed {
			return failf("Installation cancelled.")
		}
	}
	action := "Fetching"
	if current != nil {
		action = "Installing"
	}
	e.say("%s Camoufox v%s...\n", action, verstr)
	if err := install(ctx, e.Cache, e.Pin, b, e.Out); err != nil {
		if isNotFound(err) { // as __main__.fetch does, which reads the 404 out of the message
			e.say("Release not found (404). Asset may have been removed.\n")
			return failf("Run 'camoufox sync' to refresh available versions.")
		}
		return failf("Error: %v", err)
	}
	return nil
}
