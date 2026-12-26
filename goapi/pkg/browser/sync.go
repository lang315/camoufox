package browser

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/lang315/camoufox/goapi/internal/errs"
)

func upgradeMessage(build, version string, iface int) string {
	return fmt.Sprintf("Camoufox v%s-%s needs a newer camoufox package: it uses browser interface %d, and this package supports %d-%d. "+
		"Upgrade with `go install github.com/lang315/camoufox/goapi/cmd/camoufox@latest` (the command) or `go get -u github.com/lang315/camoufox/goapi` (a library).", version, build, iface, minInterface, maxInterface)
}

func incompatibleMessage(build, version string, iface int) string {
	return upgradeMessage(build, version, iface) + " Or run `camoufox fetch` to install a browser this package supports."
}

// cached is the cache entry of a listed build.
func (b Build) cached() cachedVersion {
	v := cachedVersion{Version: b.Version, Build: b.Build, URL: b.URL, IsPrerelease: b.Prerelease || newVersion(b.Build).alpha(),
		SHA256: nilStr(b.SHA256), CreatedAt: nilStr(b.Asset.CreatedAt), AssetUpdatedAt: nilStr(b.Asset.UpdatedAt), Interface: &b.Interface}
	if b.Asset.ID != 0 {
		v.AssetID = &b.Asset.ID
	}
	if b.Asset.Size != 0 {
		v.AssetSize = &b.Asset.Size
	}
	return v
}

func nilStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// releaseBuilds is pkgman.release_versions: the assets of a release that name a
// build for the platform in the entry's version range. With includeIncompatible
// off, one that needs a newer library is reported on e.Out and left out.
func (e *Env) releaseBuilds(r Repo, p Platform, rel githubRelease, interfaceOf func(string) (int, error), includeIncompatible bool) ([]Build, error) {
	re := r.pattern(p)
	var builds []Build
	for _, a := range rel.Assets {
		b, ok, err := r.check(re, a, rel, nil, interfaceOf)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if !includeIncompatible && !interfaceSupported(b.Interface) {
			e.say("%s\n", incompatibleMessage(b.Build, b.Version, b.Interface))
			continue
		}
		builds = append(builds, b)
	}
	return builds, nil
}

// listAvailable is pkgman.list_available_versions: every build of the entry
// for p, newest first, from the first of its repositories that lists.
func (e *Env) listAvailable(ctx context.Context, r Repo, p Platform, includeIncompatible bool) ([]Build, error) {
	if !slices.Contains(osArchMatrix[p.OS], p.Arch) {
		return nil, errs.Tag(errs.UnsupportedArchitecture, fmt.Errorf("Architecture %s is not supported for %s", p.Arch, p.OS))
	}
	var releases []githubRelease
	var last error
	for _, repo := range r.Repos {
		var err error
		if releases, err = listReleases(ctx, repo); err == nil {
			last = nil
			break
		}
		last = err
	}
	if len(releases) == 0 && last != nil {
		return nil, last
	}
	interfaceOf := e.interfaceOf(ctx)
	var builds []Build
	for _, rel := range releases {
		found, err := e.releaseBuilds(r, p, rel, interfaceOf, includeIncompatible)
		if err != nil {
			return nil, err
		}
		for _, b := range found {
			b.Repo, b.RepoName = r.Repos[0], strings.ToLower(r.Name)
			builds = append(builds, b)
		}
	}
	sort.SliceStable(builds, func(i, j int) bool {
		if c := compareBuilds(newVersion(builds[i].Build), newVersion(builds[j].Build)); c != 0 {
			return c > 0
		}
		return builds[i].Asset.CreatedAt > builds[j].Asset.CreatedAt
	})
	return builds, nil
}

// Sync is `camoufox sync`: list the builds of every repository in repos.yml for
// the platform (spoofOS and spoofArch replace the host's, "" for the host's) and
// write them to repo_cache.json. A repository that cannot be listed is reported
// and left out.
func (e *Env) Sync(ctx context.Context, spoofOS, spoofArch string) error {
	_, repos, err := loadRepos()
	if err != nil {
		return err
	}
	p := e.Platform
	if spoofOS != "" {
		p.OS = spoofOS
	}
	if spoofArch != "" {
		p.Arch = spoofArch
	}
	e.say("Syncing repositories...\n")
	cache := repoCache{Repos: []cachedRepo{}, Incompatible: []incompatibleBuild{}, SpoofOS: nilStr(spoofOS), SpoofArch: nilStr(spoofArch)}
	for _, r := range repos {
		e.say("  %s...", r.Name)
		builds, err := e.listAvailable(ctx, r, p, true)
		if err != nil {
			e.say(" Error: %v\n", err)
			continue
		}
		repo := cachedRepo{Name: r.Name, Repo: r.Repos[0], Versions: []cachedVersion{}}
		for _, b := range builds {
			if interfaceSupported(b.Interface) {
				repo.Versions = append(repo.Versions, b.cached())
			} else {
				cache.Incompatible = append(cache.Incompatible, incompatibleBuild{r.Name, b.Version, b.Build, b.Interface})
			}
		}
		cache.Repos = append(cache.Repos, repo)
		e.say(" %d versions\n", len(repo.Versions))
	}
	if err := saveRepoCache(ctx, e.Cache, e.Out, cache); err != nil {
		return err
	}
	if len(cache.Incompatible) > 0 {
		newest := cache.Incompatible[0]
		for _, v := range cache.Incompatible[1:] {
			if compareBuilds(newVersion(v.Build), newVersion(newest.Build)) > 0 {
				newest = v
			}
		}
		e.say("%s\n", upgradeMessage(newest.Build, newest.Version, newest.Interface))
	}
	total := 0
	for _, r := range cache.Repos {
		total += len(r.Versions)
	}
	platform := ""
	if spoofOS != "" {
		arch := spoofArch
		if arch == "" {
			arch = "None" // Python formats the missing one as it is
		}
		platform = fmt.Sprintf(" (%s/%s)", spoofOS, arch)
	}
	e.say("\nSynced %d versions from %d repos%s.\n", total, len(cache.Repos), platform)
	return nil
}
