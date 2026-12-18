package browser

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const repoCacheFile = "repo_cache.json"

// The browser interfaces this library drives (CONSTRAINTS.MIN_INTERFACE and
// CONSTRAINTS.INTERFACE in __version__.py, which TestInterfaceRangeMatchesPythonlib
// holds this to). A release declares the interface of its browser in its manifest.
const (
	MinInterface = 1
	Interface    = 1
)

func interfaceSupported(i int) bool { return MinInterface <= i && i <= Interface }

// RepoCache is repo_cache.json, what `camoufox sync` found: the supported
// builds of every repository, newest first, and the ones that need a newer
// library.
type RepoCache struct {
	Repos        []CachedRepo   `json:"repos"`
	Incompatible []Incompatible `json:"incompatible"`
	SpoofOS      *string        `json:"spoof_os"`
	SpoofArch    *string        `json:"spoof_arch"`
}

type CachedRepo struct {
	Name     string          `json:"name"`
	Repo     string          `json:"repo"`
	Versions []CachedVersion `json:"versions"`
}

// CachedVersion is one build of a release, as a sync lists it. Several can share
// a version and build: a release published again carries the same names.
type CachedVersion struct {
	Version        string  `json:"version"`
	Build          string  `json:"build"`
	URL            string  `json:"url"`
	IsPrerelease   bool    `json:"is_prerelease"`
	AssetID        *int64  `json:"asset_id"`
	AssetSize      *int64  `json:"asset_size"`
	AssetUpdatedAt *string `json:"asset_updated_at"`
	SHA256         *string `json:"sha256"`
	CreatedAt      *string `json:"created_at"`
	Interface      *int    `json:"interface"`
}

type Incompatible struct {
	Repo      string `json:"repo"`
	Version   string `json:"version"`
	Build     string `json:"build"`
	Interface int    `json:"interface"`
}

func (v CachedVersion) sha() string     { return deref(v.SHA256) }
func (v CachedVersion) created() string { return deref(v.CreatedAt) }
func (v CachedVersion) vb() string      { return v.Version + "-" + v.Build }
func (v CachedVersion) full() string    { return v.vb() }
func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// repoCachePath is REPO_CACHE_FILE.
func repoCachePath(cache string) string { return filepath.Join(cache, repoCacheFile) }

// repoCacheExists is Python's _ensure_synced test: the file is there, whatever it holds.
func repoCacheExists(cache string) bool {
	_, err := os.Stat(repoCachePath(cache))
	return err == nil
}

// LoadRepoCache is multiversion.load_repo_cache: empty when the file is missing
// or is not JSON.
func LoadRepoCache(cache string) RepoCache {
	var c RepoCache
	if data, err := os.ReadFile(repoCachePath(cache)); err == nil {
		if json.Unmarshal(data, &c) != nil {
			c = RepoCache{}
		}
	}
	return c
}

// SaveRepoCache is multiversion.save_repo_cache.
func SaveRepoCache(cache string, c RepoCache) error {
	return saveJSONObject(cache, repoCacheFile, c)
}

func (c RepoCache) repo(name string) (CachedRepo, bool) {
	for _, r := range c.Repos {
		if strings.EqualFold(r.Name, name) {
			return r, true
		}
	}
	return CachedRepo{}, false
}

// latestPerBuild is multiversion.latest_per_build: one entry per version and
// build, the newest by creation time, ordered by version and then creation
// time, newest first. The version sorts as a string, as it does in Python.
func latestPerBuild(versions []CachedVersion) []CachedVersion {
	var keys []string
	best := map[string]CachedVersion{}
	for _, v := range versions {
		cur, ok := best[v.vb()]
		if !ok {
			keys = append(keys, v.vb())
		}
		if !ok || v.created() > cur.created() {
			best[v.vb()] = v
		}
	}
	out := make([]CachedVersion, len(keys))
	for i, k := range keys {
		out[i] = best[k]
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Version != out[j].Version {
			return out[i].Version > out[j].Version
		}
		return out[i].created() > out[j].created()
	})
	return out
}

// resolveSpec is __main__._resolve_spec: the build a <version>-<build> or
// <version>-<build>-<sha8> names. A sha8 names one asset and returns its sha; a
// bare build follows the latest of its releases, with no sha.
func resolveSpec(versions []CachedVersion, spec string) (CachedVersion, string, bool) {
	for _, v := range versions {
		if sha := v.sha(); sha != "" && spec == v.vb()+"-"+sha[:min(8, len(sha))] {
			return v, sha, true
		}
	}
	for _, v := range latestPerBuild(versions) {
		if spec == v.vb() {
			return v, "", true
		}
	}
	return CachedVersion{}, "", false
}

// pinTarget is __main__._pin_target: the cache entry a pin resolves to, the
// asset with that sha or the latest of the build.
func pinTarget(versions []CachedVersion, pinned, pinnedSHA string) (CachedVersion, bool) {
	if pinnedSHA != "" {
		for _, v := range versions {
			if v.sha() == pinnedSHA {
				return v, true
			}
		}
		return CachedVersion{}, false
	}
	for _, v := range latestPerBuild(versions) {
		if v.vb() == pinned {
			return v, true
		}
	}
	return CachedVersion{}, false
}

// findInstall is multiversion.find_install: the install of a cache entry. Its
// folder carries the sha8; one from before that does not, and is the entry's
// only when its recorded sha is, or when it records none and no other release
// of the build exists (count).
func findInstall(vb, sha string, installed []Installed, count int) (Installed, bool) {
	byFolder := map[string]Installed{}
	for _, i := range installed {
		byFolder[filepath.Base(i.Dir)] = i
	}
	if sha8 := sha[:min(8, len(sha))]; sha8 != "" {
		if exact, ok := byFolder[vb+"-"+sha8]; ok {
			return exact, true
		}
	}
	legacy, ok := byFolder[vb]
	switch {
	case !ok:
		return Installed{}, false
	case legacy.SHA256 != "":
		return legacy, legacy.SHA256 == sha
	}
	return legacy, count <= 1
}

// formatAssetDate is pkgman.format_asset_date: "Jan 2", or "Jan 2, 2024" when
// the year is not the current one. "" for a time it cannot read.
func formatAssetDate(iso string, now time.Time) string {
	if iso == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return ""
	}
	if t.Year() == now.Year() {
		return fmt.Sprintf("%s %d", t.Format("Jan"), t.Day())
	}
	return fmt.Sprintf("%s %d, %d", t.Format("Jan"), t.Day(), t.Year())
}
