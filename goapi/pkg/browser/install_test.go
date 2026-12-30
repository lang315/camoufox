package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/internal/errs"
	"github.com/lang315/camoufox/goapi/internal/fakegithub"
	"github.com/lang315/camoufox/goapi/internal/scratchcache"
)

func host(t *testing.T) Platform {
	t.Helper()
	p, err := HostPlatform(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func serveBuild(t *testing.T) (*fakegithub.Server, Platform) {
	t.Helper()
	p := host(t)
	zip := fakegithub.Zip(map[string]string{ExecutableRel(p): "browser", "lib/data.bin": "data"})
	return fakegithub.Start(t, "camoufox-156.0.1-beta.33-"+p.OS+"."+p.Arch+".zip", zip), p
}

func ensure(t *testing.T, out *bytes.Buffer) (string, error) {
	t.Helper()
	return Ensure(context.Background(), out)
}

// Python's launcher refuses a build whose interface it does not speak, reading
// the number from version.json: goapi records what the release declares.
func TestEnsureRecordsTheInterfaceTheReleaseDeclares(t *testing.T) {
	cache := scratchcache.Isolate(t)
	gh, _ := serveBuild(t)
	gh.Interface = 2
	if _, err := ensure(t, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(cache, "browsers", "lang315", "156.0.1-beta.33-"+gh.Digest[:8], "version.json"))
	if err != nil {
		t.Fatal(err)
	}
	var meta struct{ Interface int }
	if err := json.Unmarshal(raw, &meta); err != nil || meta.Interface != 2 {
		t.Errorf("version.json interface = %d (%v), want 2", meta.Interface, err)
	}
}

// check_asset reads the manifest while it selects, before anything is
// downloaded: an unreadable one fails the selection, as it does in Python.
func TestEnsureReadsTheManifestBeforeItDownloads(t *testing.T) {
	cache := scratchcache.Isolate(t)
	gh, _ := serveBuild(t)
	gh.Interface, gh.ManifestStatus = 2, http.StatusInternalServerError
	if _, err := ensure(t, &bytes.Buffer{}); err == nil {
		t.Fatal("Ensure succeeded with an unreadable manifest")
	}
	for _, r := range gh.Requests() {
		if strings.HasSuffix(r, ".zip") {
			t.Errorf("the build was downloaded (%s) before its manifest was read", r)
		}
	}
	if entries, _ := os.ReadDir(filepath.Join(cache, "browsers")); len(entries) != 0 {
		t.Errorf("browsers/ holds %d entries after a failed selection", len(entries))
	}
}

// GITHUB_TOKEN authenticates every request of a fetch, so a build of a private
// repository downloads and the release lookups are not rate limited as anonymous.
func TestEnsureSendsTheGitHubToken(t *testing.T) {
	scratchcache.Isolate(t)
	gh, _ := serveBuild(t)
	gh.Interface = 2
	t.Setenv("GITHUB_TOKEN", "tok")
	if _, err := ensure(t, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	auths := gh.Authorizations()
	if len(auths) != 3 {
		t.Fatalf("%d requests (%v), want the release list, the manifest and the download", len(auths), gh.Requests())
	}
	for i, a := range auths {
		if a != "Bearer tok" {
			t.Errorf("request %d (%s) carried Authorization %q", i, gh.Requests()[i], a)
		}
	}
}

// Python and TypeScript delete a cache that holds anything and has no flag, so
// the flag is there before the download starts, not only at its end (#860).
func TestEnsureFlagsTheCacheBeforeItDownloads(t *testing.T) {
	cache := scratchcache.Isolate(t)
	serveBuild(t)
	server, downloads := http.DefaultTransport, 0
	t.Cleanup(func() { http.DefaultTransport = server })
	http.DefaultTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, ".zip") { // the install waits here for its download
			downloads++
			if _, err := os.Stat(filepath.Join(cache, compatFlag)); err != nil {
				t.Errorf("no compatibility flag while the build downloads: %v", err)
			}
		}
		return server.RoundTrip(r)
	})
	if _, err := ensure(t, &bytes.Buffer{}); err != nil || downloads != 1 {
		t.Fatalf("Ensure: %v after %d downloads, want one", err, downloads)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The flag a refused download leaves does not make it an install: the next
// launch installs the build.
func TestEnsureInstallsAfterARefusedDownload(t *testing.T) {
	cache := scratchcache.Isolate(t)
	gh, _ := serveBuild(t)
	digest := gh.Digest
	gh.Digest = strings.Repeat("0", 64)
	if _, err := ensure(t, &bytes.Buffer{}); !errors.Is(err, errs.CorruptedDownload) {
		t.Fatalf("Ensure error = %v, want CorruptedDownload", err)
	}
	if found := listInstalled(cache, nil, nil); len(found) != 0 {
		t.Errorf("a refused download is listed as installed: %v", found)
	}
	gh.Digest = digest
	if _, err := ensure(t, &bytes.Buffer{}); err != nil {
		t.Errorf("the next Ensure: %v", err)
	}
}

// A fetch writes what Python's multiversion reads: browsers/<repo>/<version>-<build>-<sha8>/
// with version.json, and the flag that keeps Python from deleting the cache.
func TestEnsureWritesTheSharedLayout(t *testing.T) {
	cache := scratchcache.Isolate(t)
	gh, p := serveBuild(t)
	var out bytes.Buffer

	exe, err := ensure(t, &out)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(cache, "browsers", "lang315", "156.0.1-beta.33-"+gh.Digest[:8])
	if want := filepath.Join(dir, ExecutableRel(p)); exe != want {
		t.Errorf("executable %s, want %s", exe, want)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "version.json"))
	if err != nil {
		t.Fatal(err)
	}
	var meta map[string]any
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]any{"version": "156.0.1", "build": "beta.33", "prerelease": false,
		"sha256": gh.Digest, "asset_id": 7.0, "created_at": "2026-01-02T03:04:05Z", "interface": 1.0} {
		if meta[key] != want {
			t.Errorf("version.json %s = %v, want %v", key, meta[key], want)
		}
	}
	if _, err := os.Stat(filepath.Join(cache, ".0.5_FLAG")); err != nil {
		t.Errorf("no compatibility flag: %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(cache, "browsers")); len(entries) != 1 {
		t.Errorf("browsers/ holds %d entries, want only lang315/", len(entries))
	}
	if st, err := os.Stat(exe); err != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o755) {
		t.Errorf("executable %v (%v), want mode 755", st, err)
	}

	before := len(gh.Requests())
	if again, err := ensure(t, &out); err != nil || again != exe {
		t.Errorf("second Ensure: %s (%v), want %s", again, err, exe)
	}
	if n := len(gh.Requests()); n != before {
		t.Errorf("an installed build was fetched again: %d more requests", n-before)
	}
}

// Python's get_active_path: with no config, the first install by repository and
// build, newest first; a pinned copy runs its own build whatever else is installed.
func TestActivePathPrefersThePinThenTheNewest(t *testing.T) {
	cache := scratchcache.Isolate(t)
	for _, b := range []struct{ repo, folder, version, build string }{
		{"lang315", "150.0.1-beta.22", "150.0.1", "beta.22"},
		{"lang315", "156.0.1-beta.33", "156.0.1", "beta.33"},
		{"official", "151.0-beta.28", "151.0", "beta.28"},
	} {
		writeInstall(t, cache, b.repo, b.folder, b.version, b.build)
	}
	rel := func(dir string) string {
		r, _ := filepath.Rel(filepath.Join(cache, "browsers"), dir)
		return filepath.ToSlash(r)
	}
	active := func(pin *Pin) string {
		t.Helper()
		dir, err := activePath(context.Background(), cache, pin, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		return dir
	}

	pin := &Pin{RepoName: "lang315", Version: "150.0.1", Build: "beta.22"}
	if got := rel(active(pin)); got != "lang315/150.0.1-beta.22" {
		t.Errorf("pinned to beta.22: %s", got)
	}
	if got := active(&Pin{RepoName: "lang315", Version: "150.0.3", Build: "beta.26"}); got != "" {
		t.Errorf("pinned to a build that is not installed: %s, want none", got)
	}
	if _, err := os.Stat(filepath.Join(cache, "config.json")); !os.IsNotExist(err) {
		t.Errorf("a pinned launch wrote config.json (%v)", err)
	}
	if got := rel(active(nil)); got != "official/151.0-beta.28" {
		t.Errorf("no pin: %s, want the first by repository, official/151.0-beta.28", got)
	}
}

// Python warns and skips the check when a release publishes no sha256 (on
// stdout); goapi warns on its writer, and installs the build under a name
// without a sha8.
func TestEnsureWarnsWhenNoDigestIsPublished(t *testing.T) {
	cache := scratchcache.Isolate(t)
	gh, _ := serveBuild(t)
	gh.Digest = ""
	var out bytes.Buffer

	if _, err := ensure(t, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "no sha256 published") {
		t.Errorf("no warning in %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(cache, "browsers", "lang315", "156.0.1-beta.33", "version.json")); err != nil {
		t.Error(err)
	}
}

// Two launches that fetch at once both end with the build, once.
func TestEnsureSurvivesAConcurrentFetch(t *testing.T) {
	cache := scratchcache.Isolate(t)
	serveBuild(t)
	var wg sync.WaitGroup
	paths := make([]string, 2)
	errsOut := make([]error, 2)
	for i := range paths {
		wg.Add(1)
		go func() {
			defer wg.Done()
			paths[i], errsOut[i] = Ensure(context.Background(), &bytes.Buffer{})
		}()
	}
	wg.Wait()
	if errsOut[0] != nil || errsOut[1] != nil || paths[0] != paths[1] {
		t.Fatalf("%s (%v) and %s (%v)", paths[0], errsOut[0], paths[1], errsOut[1])
	}
	if entries, _ := os.ReadDir(filepath.Join(cache, "browsers", "lang315")); len(entries) != 1 {
		t.Errorf("%d installs, want 1", len(entries))
	}
}

// pkgman._get_with_retry: a 5xx is retried, and a host that stays down fails.
func TestDownloadRetriesAnUnavailableHost(t *testing.T) {
	scratchcache.Isolate(t)
	old := retryDelays
	retryDelays = []time.Duration{0, 0}
	t.Cleanup(func() { retryDelays = old })
	gh, _ := serveBuild(t)

	gh.Fail503 = 2
	if _, err := ensure(t, &bytes.Buffer{}); err != nil {
		t.Fatalf("two 503s then the file: %v", err)
	}

	scratchcache.Isolate(t)
	gh.Fail503 = 10
	if _, err := ensure(t, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "status 503") {
		t.Fatalf("a host that stays down: %v, want status 503", err)
	}
}

// A zip entry cannot name a file outside the directory it unpacks into.
func TestUnzipRefusesAPathOutsideItsDirectory(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "evil.zip")
	if err := os.WriteFile(zipPath, fakegithub.Zip(map[string]string{"../escaped": "x"}), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := unzip(zipPath, filepath.Join(dir, "tree")); err == nil || !strings.Contains(err.Error(), "outside its directory") {
		t.Fatalf("unzip: %v, want a refusal", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "escaped")); err == nil {
		t.Error("the entry was written outside the tree")
	}
}

func TestHostPlatformRefusesWhatNoBuildIsPublishedFor(t *testing.T) {
	for _, c := range []struct {
		goos, goarch string
		kind         *errs.Kind
	}{{"plan9", "amd64", errs.UnsupportedOS}, {"windows", "arm64", errs.UnsupportedArchitecture}, {"linux", "riscv64", errs.UnsupportedArchitecture}} {
		if _, err := HostPlatform(c.goos, c.goarch); !errors.Is(err, c.kind) {
			t.Errorf("%s/%s: %v, want %s", c.goos, c.goarch, err, c.kind.Name())
		}
	}
	if p, err := HostPlatform("darwin", "arm64"); err != nil || p != (Platform{"mac", "arm64"}) {
		t.Errorf("darwin/arm64: %v (%v)", p, err)
	}
}

// Writes an install into the HOME ci/tests/test_goapi_browser_layout.py names,
// for pythonlib to find. Not a test of its own.
func TestEnsureForPython(t *testing.T) {
	home := os.Getenv("CAMOUFOX_LAYOUT_HOME")
	if home == "" {
		t.Skip("run by ci/tests/test_goapi_browser_layout.py, which sets CAMOUFOX_LAYOUT_HOME")
	}
	if err := scratchcache.InTempDir(home); err != nil {
		t.Fatalf("CAMOUFOX_LAYOUT_HOME: %v", err)
	}
	if _, err := scratchcache.Point(home, t.Setenv); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CACHE_HOME", "") // blank is unset to platformdirs too: ~/.cache
	if _, err := scratchcache.Check(home); err != nil {
		t.Fatal(err)
	}
	serveBuild(t)
	exe, err := ensure(t, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("EXECUTABLE=%s", exe)
}

// A launcher that was cut off while it unpacked into the target leaves a folder
// with no version.json, which a rename cannot land on (#862).
func TestEnsureReplacesAFolderWithoutVersionJSON(t *testing.T) {
	cache := scratchcache.Isolate(t)
	gh, _ := serveBuild(t)
	dest := filepath.Join(cache, "browsers", "lang315", "156.0.1-beta.33-"+gh.Digest[:8])
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "stale"), []byte("half"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ensure(t, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "stale")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the half install was unpacked over, not replaced: %v", err)
	}
}
