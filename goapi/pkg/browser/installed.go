package browser

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Installed is an entry of the cache's browsers/ directory
// (multiversion.InstalledVersion).
type Installed struct {
	Dir            string
	RepoName       string // the directory's name under browsers/
	Version        string
	Build          string
	Active         bool // its RelativePath is config.json's active_version
	Prerelease     bool
	AssetSize      int64
	AssetUpdatedAt string
	SHA256         string
	CreatedAt      string
}

// RelativePath is where the install is, relative to the cache, with forward
// slashes: browsers/<repo>/<folder>. config.json's active_version is one.
func (i Installed) RelativePath() string {
	return path.Join("browsers", i.RepoName, filepath.Base(i.Dir))
}

// FullString is Version.full_string: <version>-<build>.
func (i Installed) FullString() string { return i.Version + "-" + i.Build }

// ChannelPath is InstalledVersion.channel_path: <repo>/<stable|prerelease>/<version>-<build>.
func (i Installed) ChannelPath() string {
	ctype := "stable"
	if i.Prerelease {
		ctype = "prerelease"
	}
	return i.RepoName + "/" + ctype + "/" + i.FullString()
}

// ListInstalled is multiversion.list_installed: the installs under browsers/,
// by repository and build, newest first. A directory without a version.json
// that reads as JSON naming a build is not an install.
func ListInstalled(cache string, cfg Config) []Installed {
	var found []Installed
	active := cfg.Str("active_version")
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
			i := Installed{Dir: dir, RepoName: rd.Name(), Version: meta.Version, Build: *build,
				Prerelease: meta.Prerelease, AssetSize: meta.AssetSize, AssetUpdatedAt: meta.AssetUpdatedAt,
				SHA256: meta.SHA256, CreatedAt: meta.CreatedAt}
			i.Active = i.RelativePath() == active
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
	return found
}

// changes is InstalledVersion.get_changes: how the release b differs from the
// install, when it carries the same build.
func (i Installed) changes(b Build) []string {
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
