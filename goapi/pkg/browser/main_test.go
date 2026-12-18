package browser

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/internal/cachedir"
)

// TestMain points the cache directory at a scratch one, and stops before any
// test if it still resolves outside it: a test that fetches a browser must
// never write to the user's cache (pythonlib #280, typescript #269).
func TestMain(m *testing.M) {
	root, err := os.MkdirTemp("", "browser-cache")
	if err != nil {
		panic(err)
	}
	for _, env := range []string{"HOME", "USERPROFILE", "XDG_CACHE_HOME", "LOCALAPPDATA"} {
		os.Setenv(env, root)
	}
	os.Setenv("GITHUB_TOKEN", "")
	cache, err := cachedir.User()
	if err != nil || !strings.HasPrefix(cache, root+string(os.PathSeparator)) {
		fmt.Fprintf(os.Stderr, "the cache directory %q (%v) is outside the test's %s\n", cache, err, root)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(root)
	os.Exit(code)
}
