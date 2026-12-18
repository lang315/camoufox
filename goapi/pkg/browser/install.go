package browser

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/lang315/camoufox/goapi/internal/cachedir"
	"github.com/lang315/camoufox/goapi/internal/errs"
)

// compatFlag is multiversion.COMPAT_FLAG: Python deletes a cache directory that
// holds data and not this file, so a finished install leaves it behind.
const compatFlag = ".0.5_FLAG"

// retryDelays is pkgman.DOWNLOAD_RETRY_DELAYS: GitHub's release-asset host has
// answered 504 for longer than 14 s (#421).
var retryDelays = []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second}

// Ensure returns the executable of the build this library runs, downloading it
// into the shared cache when none is installed. A copy of the library stamped
// with a browser release runs exactly that build; an unstamped one runs the
// newest installed, or the newest release of the default repository.
//
// Progress and warnings go to out.
func Ensure(ctx context.Context, goos, goarch string, out io.Writer) (string, error) {
	cache, err := cachedir.User()
	if err != nil {
		return "", err
	}
	plat, err := HostPlatform(goos, goarch)
	if err != nil {
		return "", err
	}
	pin, err := loadPin(rawPin)
	if err != nil {
		return "", err
	}
	defaultName, repos, err := parseRepos(rawRepos)
	if err != nil {
		return "", err
	}
	repo, err := defaultRepo(defaultName, repos)
	if err != nil {
		return "", err
	}
	if dir := findInstalled(cache, pin); dir != "" {
		return executable(dir, plat.OS)
	}
	b, err := Select(repo, pin, plat, func(repo string) ([]Release, error) { return listReleases(ctx, repo) })
	if err != nil {
		return "", err
	}
	dir, err := install(ctx, cache, b, out)
	if err != nil {
		return "", err
	}
	return executable(dir, plat.OS)
}

// defaultRepo is RepoConfig.get_default: the entry the file names as the
// default, else its first.
func defaultRepo(name string, repos []Repo) (Repo, error) {
	for _, r := range repos {
		if strings.EqualFold(r.Name, name) {
			return r, nil
		}
	}
	if len(repos) == 0 {
		return Repo{}, errNoDefault
	}
	return repos[0], nil
}

// ExecutableRel is where an install of osName (mac, win or lin) keeps its
// browser, relative to its directory: pkgman.launch_path.
func ExecutableRel(osName string) string {
	switch osName {
	case "win":
		return "camoufox.exe"
	case "mac":
		return filepath.Join("Camoufox.app", "Contents", "MacOS", "camoufox")
	}
	return "camoufox-bin"
}

func executable(dir, osName string) (string, error) {
	path := filepath.Join(dir, ExecutableRel(osName))
	if _, err := os.Stat(path); err != nil {
		return "", errs.Tag(errs.CamoufoxNotInstalled, fmt.Errorf("browser: the install at %s has no executable: %w", dir, err))
	}
	return path, nil
}

type installed struct {
	dir      string
	repoName string
	version  string
	build    string
}

// findInstalled is multiversion.get_active_path for a config with nothing set:
// with a pin, the install of that build; without one, the first install by
// repository and build, newest first. "" when there is none.
func findInstalled(cache string, pin *Pin) string {
	var found []installed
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
				Version string `json:"version"`
				Build   string `json:"build"`
				Release string `json:"release"`
				Tag     string `json:"tag"`
			}
			if json.Unmarshal(data, &meta) != nil {
				continue
			}
			build := meta.Build
			if meta.Release != "" {
				build = meta.Release
			} else if meta.Tag != "" {
				build = meta.Tag
			}
			found = append(found, installed{dir, rd.Name(), meta.Version, build})
		}
	}
	sort.Slice(found, func(i, j int) bool {
		a, b := found[i], found[j]
		if a.repoName != b.repoName {
			return a.repoName > b.repoName
		}
		if c := compareBuilds(newVersion(a.build), newVersion(b.build)); c != 0 {
			return c > 0
		}
		return a.dir > b.dir
	})
	for _, f := range found {
		if pin == nil || pin.matches(f.repoName, f.version, f.build) {
			return f.dir
		}
	}
	return ""
}

// listReleases is pkgman.github_api("repos/<repo>/releases").
func listReleases(ctx context.Context, repo string) ([]Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	url := "https://api.github.com/repos/" + repo + "/releases"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if token := os.Getenv("GITHUB_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("browser: list releases of %s: %w", repo, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("browser: list releases of %s: %s: status %d", repo, url, resp.StatusCode)
	}
	var releases []Release
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return nil, fmt.Errorf("browser: list releases of %s: %w", repo, err)
	}
	return releases, nil
}

// install is multiversion.install_versioned for a fresh install: it downloads
// b, checks its digest, and unpacks it in a hidden directory of the cache that
// Python's scan skips, renamed into browsers/<repo>/<version>-<build>-<sha8>
// once version.json is written, so no reader sees half a build.
func install(ctx context.Context, cache string, b Build, out io.Writer) (string, error) {
	browsers := filepath.Join(cache, "browsers")
	if err := os.MkdirAll(browsers, 0o755); err != nil {
		return "", fmt.Errorf("browser: %w", err)
	}
	work, err := os.MkdirTemp(browsers, ".fetch-")
	if err != nil {
		return "", fmt.Errorf("browser: %w", err)
	}
	defer os.RemoveAll(work)

	fmt.Fprintf(out, "camoufox: downloading %s\n", b.URL)
	zipPath := filepath.Join(work, "download.zip")
	sum, err := download(ctx, b.URL, zipPath)
	if err != nil {
		return "", err
	}
	desc := fmt.Sprintf("Camoufox v%s-%s", b.Version, b.Build)
	if b.SHA256 == "" {
		fmt.Fprintf(out, "camoufox: warning: no sha256 published for %s; skipping verification.\n", desc)
	} else if !strings.EqualFold(sum, b.SHA256) {
		return "", errs.Tag(errs.CorruptedDownload, fmt.Errorf(
			"browser: checksum mismatch for %s.\n  expected sha256: %s\n  actual   sha256: %s\nThe download was corrupted or tampered with. Installation aborted.",
			desc, strings.ToLower(b.SHA256), sum))
	}

	tree := filepath.Join(work, "tree")
	if err := unzip(zipPath, tree); err != nil {
		return "", err
	}
	iface, err := releaseInterface(ctx, b.Manifest)
	if err != nil {
		return "", err
	}
	if err := writeVersionJSON(filepath.Join(tree, "version.json"), b, iface); err != nil {
		return "", err
	}
	folder := b.Version + "-" + b.Build
	if b.SHA256 != "" {
		folder += "-" + strings.ToLower(b.SHA256[:min(8, len(b.SHA256))])
	}
	dest := filepath.Join(browsers, b.RepoName, folder)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", fmt.Errorf("browser: %w", err)
	}
	if err := os.Rename(tree, dest); err != nil {
		// A launch that installed the same build first is as good as ours.
		if _, statErr := os.Stat(filepath.Join(dest, "version.json")); statErr != nil {
			return "", fmt.Errorf("browser: %w", err)
		}
	}
	flag, err := os.OpenFile(filepath.Join(cache, compatFlag), os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return "", fmt.Errorf("browser: %w", err)
	}
	flag.Close()
	fmt.Fprintf(out, "camoufox: %s installed at %s\n", desc, dest)
	return dest, nil
}

// releaseInterface is pkgman.release_interface: the browser interface the
// release's manifest declares, 1 for a release that has no manifest or a
// manifest without the field.
func releaseInterface(ctx context.Context, manifest string) (int, error) {
	if manifest == "" {
		return 1, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifest, nil)
	if err != nil {
		return 0, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("browser: read manifest %s: %w", manifest, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("browser: read manifest %s: status %d", manifest, resp.StatusCode)
	}
	var m struct {
		Interface *int `json:"interface"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return 0, fmt.Errorf("browser: read manifest %s: %w", manifest, err)
	}
	if m.Interface == nil {
		return 1, nil
	}
	return *m.Interface, nil
}

// download writes url to path and returns the sha256 of what it wrote. A
// connection error, a 429 or a 5xx is retried after each of retryDelays
// (pkgman._get_with_retry); any other status is an answer.
func download(ctx context.Context, url, path string) (string, error) {
	var resp *http.Response
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return "", err
		}
		if strings.Contains(url, "api.github") {
			if token := os.Getenv("GITHUB_TOKEN"); token != "" {
				req.Header.Set("Authorization", "Bearer "+token)
			}
		}
		resp, err = http.DefaultClient.Do(req)
		retry := err != nil || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		if !retry || attempt == len(retryDelays) {
			if err != nil {
				return "", fmt.Errorf("browser: download %s: %w", url, err)
			}
			break
		}
		if resp != nil {
			resp.Body.Close()
		}
		select {
		case <-time.After(retryDelays[attempt]):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("browser: download %s: status %d", url, resp.StatusCode)
	}
	f, err := os.Create(path)
	if err != nil {
		return "", fmt.Errorf("browser: %w", err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), resp.Body); err != nil {
		return "", fmt.Errorf("browser: download %s: %w", url, err)
	}
	return hex.EncodeToString(h.Sum(nil)), f.Close()
}

// unzip is pkgman.unzip and `chmod -R 755`: every file lands as a plain file,
// executable off Windows.
func unzip(zipPath, dest string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("browser: open download: %w", err)
	}
	defer zr.Close()
	perm := os.FileMode(0o755)
	if runtime.GOOS == "windows" {
		perm = 0o644
	}
	root := filepath.Clean(dest) + string(os.PathSeparator)
	for _, f := range zr.File {
		target := filepath.Join(dest, f.Name)
		if !strings.HasPrefix(target, root) {
			return fmt.Errorf("browser: the download holds %q, outside its directory", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("browser: %w", err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("browser: %w", err)
		}
		if err := extract(f, target, perm); err != nil {
			return err
		}
	}
	return nil
}

func extract(f *zip.File, target string, perm os.FileMode) error {
	src, err := f.Open()
	if err != nil {
		return fmt.Errorf("browser: read %s: %w", f.Name, err)
	}
	defer src.Close()
	dst, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return fmt.Errorf("browser: %w", err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return fmt.Errorf("browser: write %s: %w", f.Name, err)
	}
	if err := dst.Close(); err != nil {
		return fmt.Errorf("browser: %w", err)
	}
	return os.Chmod(target, perm) // OpenFile's mode is cut by the umask
}

// writeVersionJSON is AvailableVersion.to_metadata, as install_versioned
// writes it.
func writeVersionJSON(path string, b Build, iface int) error {
	meta := map[string]any{
		"version":          b.Version,
		"build":            b.Build,
		"prerelease":       b.Prerelease,
		"asset_id":         b.Asset.ID,
		"asset_size":       b.Asset.Size,
		"asset_updated_at": b.Asset.UpdatedAt,
		"sha256":           nilIfEmpty(b.SHA256),
		"created_at":       b.Asset.CreatedAt,
		"interface":        iface,
	}
	data, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
