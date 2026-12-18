package camoufox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/internal/cachedir"
	"github.com/lang315/camoufox/goapi/internal/fakegithub"
	"github.com/lang315/camoufox/goapi/pkg/browser"
)

// isolatedCache points every variable the cache directory is computed from at a
// temp dir, and fails the test if it still resolves outside it: a launch that
// fetches a browser writes there. It also lifts main_test.go's guard on the
// fetch for the test.
func isolatedCache(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, env := range []string{"HOME", "USERPROFILE", "XDG_CACHE_HOME", "LOCALAPPDATA"} {
		t.Setenv(env, root)
	}
	t.Setenv("CAMOUFOX_EXECUTABLE_PATH", "")
	t.Setenv("GITHUB_TOKEN", "")
	guard := ensureBrowser
	ensureBrowser = browser.Ensure
	t.Cleanup(func() { ensureBrowser = guard })
	cache, err := cachedir.User()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cache, root+string(os.PathSeparator)) {
		t.Fatalf("the cache directory %s is outside the test's %s", cache, root)
	}
	return cache
}

func hostAsset(t *testing.T, version string) (name string, zip []byte) {
	t.Helper()
	p, err := browser.HostPlatform(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Skip(err) // no build is published for this host
	}
	return "camoufox-" + version + "-" + p.OS + "." + p.Arch + ".zip",
		fakegithub.Zip(map[string]string{browser.ExecutableRel(p.OS): "not a browser"})
}

// #595: a launch with no executable path and no installed build downloads the
// browser into the cache the other launchers share, as they do, and a second
// launch finds it there.
func TestLaunchFetchesTheBrowserItLacks(t *testing.T) {
	cache := isolatedCache(t)
	t.Cleanup(SetHostGPU("", "")) // the downloaded file is not a browser
	name, zip := hostAsset(t, "156.0.1-beta.33")
	gh := fakegithub.Start(t, name, zip)

	_, err := launch(context.Background())
	if errors.Is(err, ErrCamoufoxNotInstalled) {
		t.Fatalf("launch did not fetch a browser: %v", err)
	}
	var exe string
	_ = filepath.WalkDir(filepath.Join(cache, "browsers"), func(p string, d os.DirEntry, _ error) error {
		if d != nil && !d.IsDir() && d.Name() == filepath.Base(exe0()) {
			exe = p
		}
		return nil
	})
	if exe == "" {
		t.Fatalf("no browser under %s after the launch (launch error: %v)", cache, err)
	}
	fetched := len(gh.Requests())

	_, _ = launch(context.Background())
	if n := len(gh.Requests()); n != fetched {
		t.Errorf("a second launch made %d more requests; the installed build is the one to run", n-fetched)
	}
}

func exe0() string {
	p, _ := browser.HostPlatform(runtime.GOOS, runtime.GOARCH)
	return browser.ExecutableRel(p.OS)
}

// #595: a download that is not the asset's published sha256 fails the launch
// with Python's CorruptedDownload, and installs nothing.
func TestLaunchRefusesADownloadThatIsNotThePublishedOne(t *testing.T) {
	cache := isolatedCache(t)
	name, zip := hostAsset(t, "156.0.1-beta.33")
	gh := fakegithub.Start(t, name, zip)
	gh.Digest = strings.Repeat("0", 64)

	_, err := launch(context.Background())
	if !errors.Is(err, ErrCorruptedDownload) {
		t.Fatalf("launch error %v, want ErrCorruptedDownload", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(cache, "browsers", "lang315")); len(entries) != 0 {
		t.Errorf("a refused download left %d entries in the cache", len(entries))
	}
}

// Python raises MissingRelease when no release holds a build for the platform.
func TestLaunchWithoutAMatchingReleaseMatchesPythonsException(t *testing.T) {
	isolatedCache(t)
	_, zip := hostAsset(t, "156.0.1-beta.33")
	fakegithub.Start(t, "camoufox-156.0.1-beta.33-other.platform.zip", zip)

	_, err := launch(context.Background())
	if !errors.Is(err, ErrMissingRelease) {
		t.Errorf("launch error %v, want ErrMissingRelease", err)
	}
}
