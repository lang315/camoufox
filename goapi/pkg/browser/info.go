package browser

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/lang315/camoufox/goapi/pkg/geoip"
)

// Version is `camoufox version`: this library and the browser in use, the GeoIP
// database and where the cache is. library is the library's own version.
func (e *Env) Version(library string) error {
	cfg := LoadConfig(e.Cache)
	channel := cfg.Str("channel")
	if channel == "" {
		var err error
		if channel, err = defaultChannel(); err != nil {
			return err
		}
	}
	var rows [][2]string
	header := func(title string) { rows = append(rows, [2]string{title, ""}) }
	row := func(label, value string) { rows = append(rows, [2]string{"  " + label, value}) }

	header("Packages")
	row("Camoufox (goapi)", library)
	row("Go", runtime.Version())

	header("Browser")
	if pinned := cfg.Str("pinned"); pinned != "" {
		row("Active", strings.ToLower(channel)+"/"+pinned)
	} else {
		row("Active", strings.ToLower(channel))
	}
	var active *Installed
	installed := ListInstalled(e.Cache, cfg)
	for i := range installed {
		if installed[i].Active {
			active = &installed[i]
			break
		}
	}
	if active == nil {
		row("Current browser", "Not installed")
		row("Installed", "No")
	} else {
		row("Current browser", "v"+active.FullString())
		if date := formatAssetDate(active.CreatedAt, e.Now); date != "" {
			row("Build date", date)
		}
		if active.SHA256 != "" {
			row("SHA256", active.SHA256[:min(12, len(active.SHA256))])
		}
		row("Installed", "Yes")
		row(fmt.Sprintf("Latest in %s/%s?", active.RepoName, buildType(active.Prerelease)), yesNo(e.isLatest(*active)))
	}
	if st, err := os.Stat(repoCachePath(e.Cache)); err == nil {
		row("Last Sync", st.ModTime().Format("2006-01-02 15:04"))
	} else {
		row("Last Sync", "Never")
	}

	header("GeoIP")
	if name, mmdb, err := geoip.ActiveDatabase(e.Cache); err != nil {
		row("Database", err.Error())
	} else if st, err := os.Stat(mmdb); err == nil {
		row("Database", name)
		row("Updated", st.ModTime().Format("2006-01-02 15:04"))
	} else {
		row("Database", "Not installed")
	}

	header("Storage")
	row("Install path", e.Cache)
	row("Browser(s) directory size", dirSize(filepath.Join(e.Cache, "browsers")))
	row("GeoIP database size", dirSize(filepath.Join(e.Cache, "geoip")))
	row("Config file", filepath.Join(e.Cache, configFile))
	row("Repo cache", repoCachePath(e.Cache))

	width := 0
	for _, r := range rows {
		width = max(width, len(r[0]))
	}
	for _, r := range rows {
		e.say("%s\n", strings.TrimRight(fmt.Sprintf("%-*s  %s", width, r[0], r[1]), " "))
	}
	return nil
}

func yesNo(b bool) string {
	if b {
		return "Yes"
	}
	return "No"
}

// isLatest is whether the build is the newest of its channel in the last sync.
func (e *Env) isLatest(v Installed) bool {
	repo, ok := LoadRepoCache(e.Cache).repo(v.RepoName)
	if !ok {
		return false
	}
	for _, c := range repo.Versions {
		if c.IsPrerelease == v.Prerelease {
			return c.Build == v.Build
		}
	}
	return false
}

// dirSize is the size of the files under dir, in the units `camoufox version` shows.
func dirSize(dir string) string {
	if _, err := os.Stat(dir); err != nil {
		return "Nothing here"
	}
	var total float64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += float64(info.Size())
			}
		}
		return nil
	})
	for _, unit := range []string{"B", "KB", "MB"} {
		if total < 1024 {
			if unit == "B" {
				return fmt.Sprintf("%d B", int64(total))
			}
			return fmt.Sprintf("%.1f %s", total, unit)
		}
		total /= 1024
	}
	return fmt.Sprintf("%.1f GB", total)
}
