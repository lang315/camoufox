package browser

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/lang315/camoufox/goapi/internal/cachedir"
	"github.com/lang315/camoufox/goapi/internal/errs"
)

// compatFlag is multiversion.COMPAT_FLAG: Python deletes a cache directory that
// holds data and not this file, so an install writes it before anything else.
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
func Ensure(ctx context.Context, out io.Writer) (string, error) {
	cache, err := cachedir.User()
	if err != nil {
		return "", err
	}
	plat, err := HostPlatform(runtime.GOOS, runtime.GOARCH)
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
	dir, err := activePath(ctx, cache, pin, out)
	if err != nil {
		return "", err
	}
	if dir != "" {
		return executable(dir, plat)
	}
	cfg, err := loadConfig(ctx, cache)
	if err != nil {
		return "", err
	}
	b, err := selectBuild(repo, effectivePin(cfg, pin), plat,
		func(repo string) ([]githubRelease, error) { return listReleases(ctx, repo) },
		func(manifest string) (int, error) { return releaseInterface(ctx, manifest) })
	if err != nil {
		return "", err
	}
	if err := install(ctx, cache, pin, b, out); err != nil {
		return "", err
	}
	// As camoufox_path does, ask again: an install that was already there may
	// not be the one config.json names.
	if dir, err = activePath(ctx, cache, pin, out); err != nil {
		return "", err
	}
	if dir == "" {
		return "", errs.Tag(errs.CamoufoxNotInstalled, fmt.Errorf(
			"browser: %s-%s is installed, but config.json selects no install that exists. Run `camoufox set` to choose one",
			b.Version, b.Build))
	}
	return executable(dir, plat)
}

// defaultRepo is RepoConfig.get_default: the entry the file names as the
// default, else its first, as Python does.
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

// ExecutableRel is where an install for p keeps its browser, relative to its
// directory: pkgman.launch_path.
func ExecutableRel(p Platform) string {
	switch p.OS {
	case "win":
		return "camoufox.exe"
	case "mac":
		return filepath.Join("Camoufox.app", "Contents", "MacOS", "camoufox")
	}
	return "camoufox-bin"
}

func executable(dir string, p Platform) (string, error) {
	path := filepath.Join(dir, ExecutableRel(p))
	if _, err := os.Stat(path); err != nil {
		return "", errs.Tag(errs.CamoufoxNotInstalled, fmt.Errorf("browser: the install at %s has no executable: %w", dir, err))
	}
	return path, nil
}

// statusError is an HTTP answer that was not a success; Python's raise_for_status
// error, whose text the commands tested for "404".
type statusError struct {
	status int
	msg    string
}

func (e *statusError) Error() string { return e.msg }

func newStatusError(status int, format string, a ...any) error {
	return &statusError{status, fmt.Sprintf(format, a...)}
}

func isNotFound(err error) bool {
	var s *statusError
	return errors.As(err, &s) && s.status == http.StatusNotFound
}

// get is a GET that carries GITHUB_TOKEN when it is set, as pkgman.github_api
// does: a release of a private repository is reachable only that way, and an
// authenticated lookup has a higher rate limit.
func get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if token := os.Getenv("GITHUB_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return http.DefaultClient.Do(req)
}

// listReleases is pkgman.github_api("repos/<repo>/releases").
func listReleases(ctx context.Context, repo string) ([]githubRelease, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	url := "https://api.github.com/repos/" + repo + "/releases"
	resp, err := get(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("browser: list releases of %s: %w", repo, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, newStatusError(resp.StatusCode, "browser: list releases of %s: %s: status %d", repo, url, resp.StatusCode)
	}
	var releases []githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return nil, fmt.Errorf("browser: list releases of %s: %w", repo, err)
	}
	return releases, nil
}

// installDir is where b installs: browsers/<repo>/<version>-<build>-<sha8>, with
// no sha8 for an asset that publishes no digest.
func installDir(cache string, b Build) string {
	folder := b.Version + "-" + b.Build
	if b.SHA256 != "" {
		folder += "-" + strings.ToLower(shaPrefix(b.SHA256, 8))
	}
	return filepath.Join(cache, "browsers", b.RepoName, folder)
}

// install is multiversion.install_versioned, without its replace: it downloads
// b, checks its digest, and unpacks it in a hidden directory of the cache that
// Python's scan skips, renamed into place once version.json is written, so no
// reader sees half a build. The install becomes config.json's active_version,
// unless pin decides.
//
// A build that is already there is left as it is and reported on out; it
// becomes the active one only when config.json names none and pin does not
// decide.
func install(ctx context.Context, cache string, pin *Pin, b Build, out io.Writer) error {
	dest := installDir(cache, b)
	if _, err := os.Stat(filepath.Join(dest, "version.json")); err == nil {
		return alreadyInstalled(ctx, cache, pin, b, dest, out)
	}
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return fmt.Errorf("browser: %w", err)
	}
	// First, or a Python or TypeScript launch deletes the cache during the
	// download. goapi does not look for data from before 0.5, so such data then
	// stays on the disk.
	if err := touchFlag(cache); err != nil {
		return err
	}
	browsers := filepath.Join(cache, "browsers")
	if err := os.MkdirAll(browsers, 0o755); err != nil {
		return fmt.Errorf("browser: %w", err)
	}
	work, err := os.MkdirTemp(browsers, ".fetch-")
	if err != nil {
		return fmt.Errorf("browser: %w", err)
	}
	defer os.RemoveAll(work)

	fmt.Fprintf(out, "camoufox: downloading %s\n", b.URL)
	zipPath := filepath.Join(work, "download.zip")
	sum, err := download(ctx, b.URL, zipPath)
	if err != nil {
		return err
	}
	desc := fmt.Sprintf("Camoufox v%s-%s", b.Version, b.Build)
	if b.SHA256 == "" {
		fmt.Fprintf(out, "camoufox: warning: no sha256 published for %s; skipping verification.\n", desc)
	} else if !strings.EqualFold(sum, b.SHA256) {
		return errs.Tag(errs.CorruptedDownload, fmt.Errorf(
			"browser: checksum mismatch for %s.\n  expected sha256: %s\n  actual   sha256: %s\nThe download was corrupted or tampered with. Installation aborted.",
			desc, strings.ToLower(b.SHA256), sum))
	}

	tree := filepath.Join(work, "tree")
	if err := unzip(zipPath, tree); err != nil {
		return err
	}
	if err := writeVersionJSON(filepath.Join(tree, "version.json"), b); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fmt.Errorf("browser: %w", err)
	}
	if err := moveIntoPlace(tree, dest, work); err != nil {
		return err
	}
	if err := setActive(ctx, cache, pin, dest, out); err != nil {
		return err
	}
	fmt.Fprintf(out, "camoufox: %s installed at %s\n", desc, dest)
	return nil
}

// moveIntoPlace renames tree to dest, and leaves an install another process
// finished there. A folder with no version.json, which a cut-off install of an
// older launcher leaves, is moved into work first.
func moveIntoPlace(tree, dest, work string) error {
	complete := func(dir string) bool {
		_, err := os.Stat(filepath.Join(dir, "version.json"))
		return err == nil
	}
	rename := func(from, to string) error {
		return waitWhileRefused(func() error { return os.Rename(from, to) })
	}
	if _, err := os.Stat(dest); err == nil && !complete(dest) {
		old := filepath.Join(work, "old")
		if err := rename(dest, old); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("browser: %w", err)
		}
		if complete(old) { // finished since we looked
			tree = old
		}
	}
	if err := rename(tree, dest); err != nil && !complete(dest) {
		return fmt.Errorf("browser: %w", err)
	}
	return nil
}

// setActive is multiversion.set_active for the install at dir.
func setActive(ctx context.Context, cache string, pin *Pin, dir string, out io.Writer) error {
	return updateConfig(ctx, cache, out, func(cfg userConfig) bool {
		if effectivePin(cfg, pin) != nil {
			return false
		}
		cfg["active_version"] = relativePathOf(dir)
		return true
	})
}

func relativePathOf(dir string) string {
	return installedVersion{RepoName: filepath.Base(filepath.Dir(dir)), Dir: dir}.relativePath()
}

// alreadyInstalled is install_versioned's answer to a build that is there: say
// so, with what the release changed, and activate it if nothing is active.
func alreadyInstalled(ctx context.Context, cache string, pin *Pin, b Build, dest string, out io.Writer) error {
	var changes []string
	for _, i := range listInstalled(cache, nil, nil) {
		if i.Build == b.Build && i.RepoName == b.RepoName {
			changes = i.changes(b)
			break
		}
	}
	note := ""
	if len(changes) > 0 {
		note = " (" + strings.Join(changes, ", ") + ")"
	}
	fmt.Fprintf(out, "camoufox: Camoufox v%s-%s is already installed%s.\n", b.Version, b.Build, note)
	cfg, err := loadConfig(ctx, cache)
	if err != nil || cfg.str("active_version") != "" || effectivePin(cfg, pin) != nil {
		return err
	}
	return updateConfig(ctx, cache, out, func(cfg userConfig) bool {
		if cfg.str("active_version") != "" || effectivePin(cfg, pin) != nil {
			return false
		}
		cfg["active_version"] = relativePathOf(dest)
		return true
	})
}

// releaseInterface is pkgman.release_interface: the browser interface a
// release's manifest declares, 1 for a manifest without the field.
func releaseInterface(ctx context.Context, manifest string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	resp, err := get(ctx, manifest)
	if err != nil {
		return 0, fmt.Errorf("browser: read manifest %s: %w", manifest, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, newStatusError(resp.StatusCode, "browser: read manifest %s: status %d", manifest, resp.StatusCode)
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
		var err error
		resp, err = get(ctx, url)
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
		return "", newStatusError(resp.StatusCode, "browser: download %s: status %d", url, resp.StatusCode)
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
func writeVersionJSON(path string, b Build) error {
	meta := map[string]any{
		"version":          b.Version,
		"build":            b.Build,
		"prerelease":       b.Prerelease,
		"asset_id":         nilIfZero(b.Asset.ID),
		"asset_size":       nilIfZero(b.Asset.Size),
		"asset_updated_at": nilIfEmpty(b.Asset.UpdatedAt),
		"sha256":           nilIfEmpty(b.SHA256),
		"created_at":       nilIfEmpty(b.Asset.CreatedAt),
		"interface":        b.Interface,
	}
	data, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// nilIfZero is null for a number the release did not publish: a build installed
// from a sync's cache carries no asset id, size or update time, as in Python.
func nilIfZero(n int64) any {
	if n == 0 {
		return nil
	}
	return n
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
