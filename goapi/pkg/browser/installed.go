package browser

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// installedVersion is an entry of the cache's browsers/ directory
// (multiversion.InstalledVersion).
type installedVersion struct {
	Dir            string
	RepoName       string // the directory's name under browsers/
	Version        string
	Build          string
	Active         bool // the install a launch runs, as config.json or the pin names it
	Prerelease     bool
	AssetSize      int64
	AssetUpdatedAt string
	SHA256         string
	CreatedAt      string
}

// relativePath is where the install is, relative to the cache, with forward
// slashes: browsers/<repo>/<folder>. config.json's active_version is one.
func (i installedVersion) relativePath() string {
	return path.Join("browsers", i.RepoName, filepath.Base(i.Dir))
}

// fullString is Version.full_string: <version>-<build>.
func (i installedVersion) fullString() string { return i.Version + "-" + i.Build }

// channelPath is InstalledVersion.channel_path: <repo>/<stable|prerelease>/<version>-<build>.
func (i installedVersion) channelPath() string {
	return i.RepoName + "/" + channelType(i.Prerelease) + "/" + i.fullString()
}

// channelType is the channel a build belongs to.
func channelType(prerelease bool) string {
	if prerelease {
		return "prerelease"
	}
	return "stable"
}

// activeInstall is the install config.json's active_version names.
func activeInstall(installed []installedVersion) (installedVersion, bool) {
	for _, v := range installed {
		if v.Active {
			return v, true
		}
	}
	return installedVersion{}, false
}

// listInstalled is multiversion.list_installed: the installs under browsers/,
// by repository and build, newest first. A directory without a version.json
// that reads as JSON naming a build is not an install. pin is the library's,
// which decides Active instead of active_version unless the user chose otherwise.
func listInstalled(cache string, cfg userConfig, pin *Pin) []installedVersion {
	var found []installedVersion
	active := cfg.str("active_version")
	repoDirs, _ := os.ReadDir(filepath.Join(cache, "browsers"))
	for _, rd := range repoDirs {
		if !rd.IsDir() || strings.HasPrefix(rd.Name(), ".") {
			continue
		}
		versionDirs, _ := os.ReadDir(filepath.Join(cache, "browsers", rd.Name()))
		for _, vd := range versionDirs {
			dir := filepath.Join(cache, "browsers", rd.Name(), vd.Name())
			data, err := os.ReadFile(filepath.Join(dir, "version.json"))
			if err != nil {
				continue
			}
			// Python reads the build from `release`, `tag` or `build`, whichever it finds first.
			var meta struct {
				Version        string  `json:"version"`
				Build          *string `json:"build"`
				Release        *string `json:"release"`
				Tag            *string `json:"tag"`
				Prerelease     bool    `json:"prerelease"`
				AssetSize      int64   `json:"asset_size"`
				AssetUpdatedAt string  `json:"asset_updated_at"`
				SHA256         string  `json:"sha256"`
				CreatedAt      string  `json:"created_at"`
			}
			if json.Unmarshal(data, &meta) != nil {
				continue
			}
			build := meta.Build
			if meta.Release != nil {
				build = meta.Release
			} else if meta.Tag != nil {
				build = meta.Tag
			}
			if build == nil {
				continue
			}
			i := installedVersion{Dir: dir, RepoName: rd.Name(), Version: meta.Version, Build: *build,
				Prerelease: meta.Prerelease, AssetSize: meta.AssetSize, AssetUpdatedAt: meta.AssetUpdatedAt,
				SHA256: meta.SHA256, CreatedAt: meta.CreatedAt}
			i.Active = i.relativePath() == active
			found = append(found, i)
		}
	}
	sort.Slice(found, func(i, j int) bool {
		a, b := found[i], found[j]
		if a.RepoName != b.RepoName {
			return a.RepoName > b.RepoName
		}
		if c := compareBuilds(newVersion(a.Build), newVersion(b.Build)); c != 0 {
			return c > 0
		}
		// Python leaves a tie in the order the directory lists, which the
		// filesystem decides; goapi takes the name order.
		return a.Dir < b.Dir
	})
	if p := effectivePin(cfg, pin); p != nil {
		marked := false
		for i := range found {
			found[i].Active = !marked && p.matches(found[i].RepoName, found[i].Version, found[i].Build)
			marked = marked || found[i].Active
		}
	}
	return found
}

// changes is InstalledVersion.get_changes: how the release b differs from the
// install, when it carries the same build.
func (i installedVersion) changes(b Build) []string {
	var changes []string
	switch {
	case i.Prerelease && !b.Prerelease:
		changes = append(changes, "prerelease -> stable")
	case !i.Prerelease && b.Prerelease:
		changes = append(changes, "stable -> prerelease")
	}
	switch {
	case i.AssetUpdatedAt != "" && b.Asset.UpdatedAt != "":
		if i.AssetUpdatedAt != b.Asset.UpdatedAt {
			changes = append(changes, "asset updated")
		}
	case i.AssetSize != 0 && b.Asset.Size != 0:
		if i.AssetSize != b.Asset.Size {
			changes = append(changes, "asset updated")
		}
	}
	return changes
}
