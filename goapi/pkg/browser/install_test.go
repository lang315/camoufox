package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/internal/errs"
	"github.com/lang315/camoufox/goapi/internal/fakegithub"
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
	zip := fakegithub.Zip(map[string]string{ExecutableRel(p.OS): "browser", "lib/data.bin": "data"})
	return fakegithub.Start(t, "camoufox-156.0.1-beta.33-"+p.OS+"."+p.Arch+".zip", zip), p
}

func ensure(t *testing.T, out *bytes.Buffer) (string, error) {
	t.Helper()
	return Ensure(context.Background(), runtime.GOOS, runtime.GOARCH, out)
}

// Python's launcher refuses a build whose interface it does not speak, reading
// the number from version.json: goapi records what the release declares.
func TestEnsureRecordsTheInterfaceTheReleaseDeclares(t *testing.T) {
	cache := fakegithub.IsolateCache(t)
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

// multiversion.install_versioned touches the flag once the install succeeded:
// a refused download leaves the cache as it found it.
func TestEnsureLeavesNoFlagAfterARefusedDownload(t *testing.T) {
	cache := fakegithub.IsolateCache(t)
	gh, _ := serveBuild(t)
	gh.Digest = strings.Repeat("0", 64)
	if _, err := ensure(t, &bytes.Buffer{}); !errors.Is(err, errs.CorruptedDownload) {
		t.Fatalf("Ensure error = %v, want CorruptedDownload", err)
	}
	if _, err := os.Stat(filepath.Join(cache, ".0.5_FLAG")); err == nil {
		t.Error("the compatibility flag exists after a download that failed")
	}
}

// A fetch writes what Python's multiversion reads: browsers/<repo>/<version>-<build>-<sha8>/
// with version.json, and the flag that keeps Python from deleting the cache.
func TestEnsureWritesTheSharedLayout(t *testing.T) {
	cache := fakegithub.IsolateCache(t)
	gh, p := serveBuild(t)
	var out bytes.Buffer

	exe, err := ensure(t, &out)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(cache, "browsers", "lang315", "156.0.1-beta.33-"+gh.Digest[:8])
	if want := filepath.Join(dir, ExecutableRel(p.OS)); exe != want {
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
func TestFindInstalledPrefersThePinThenTheNewest(t *testing.T) {
	cache := fakegithub.IsolateCache(t)
	for _, b := range []struct{ repo, folder, version, build string }{
		{"lang315", "150.0.1-beta.22", "150.0.1", "beta.22"},
		{"lang315", "156.0.1-beta.33", "156.0.1", "beta.33"},
		{"official", "151.0-beta.28", "151.0", "beta.28"},
	} {
		dir := filepath.Join(cache, "browsers", b.repo, b.folder)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		meta := `{"version":"` + b.version + `","build":"` + b.build + `"}`
		if err := os.WriteFile(filepath.Join(dir, "version.json"), []byte(meta), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rel := func(dir string) string {
		r, _ := filepath.Rel(filepath.Join(cache, "browsers"), dir)
		return filepath.ToSlash(r)
	}

	if got := rel(findInstalled(cache, nil)); got != "official/151.0-beta.28" {
		t.Errorf("no pin: %s, want the first by repository, official/151.0-beta.28", got)
	}
	pin := &Pin{RepoName: "lang315", Version: "150.0.1", Build: "beta.22"}
	if got := rel(findInstalled(cache, pin)); got != "lang315/150.0.1-beta.22" {
		t.Errorf("pinned to beta.22: %s", got)
	}
	if got := findInstalled(cache, &Pin{RepoName: "lang315", Version: "150.0.3", Build: "beta.26"}); got != "" {
		t.Errorf("pinned to a build that is not installed: %s, want none", got)
	}
}

// Python skips the check in silence when a release publishes no sha256; goapi
// says so, and installs the build under a name without a sha8.
func TestEnsureWarnsWhenNoDigestIsPublished(t *testing.T) {
	cache := fakegithub.IsolateCache(t)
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
	cache := fakegithub.IsolateCache(t)
	serveBuild(t)
	var wg sync.WaitGroup
	paths := make([]string, 2)
	errsOut := make([]error, 2)
	for i := range paths {
		wg.Add(1)
		go func() {
			defer wg.Done()
			paths[i], errsOut[i] = Ensure(context.Background(), runtime.GOOS, runtime.GOARCH, &bytes.Buffer{})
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
	fakegithub.IsolateCache(t)
	old := retryDelays
	retryDelays = []time.Duration{0, 0}
	t.Cleanup(func() { retryDelays = old })
	gh, _ := serveBuild(t)

	gh.Fail503 = 2
	if _, err := ensure(t, &bytes.Buffer{}); err != nil {
		t.Fatalf("two 503s then the file: %v", err)
	}

	fakegithub.IsolateCache(t)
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
	for _, env := range []string{"HOME", "USERPROFILE", "LOCALAPPDATA"} {
		t.Setenv(env, home)
	}
	t.Setenv("XDG_CACHE_HOME", "") // blank is unset to platformdirs too: ~/.cache
	serveBuild(t)
	exe, err := ensure(t, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("EXECUTABLE=%s", exe)
}
