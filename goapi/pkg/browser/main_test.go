package browser

import (
	"fmt"
	"os"
	"testing"

	"github.com/lang315/camoufox/goapi/internal/scratchcache"
)

// TestMain points the cache directory at a scratch one, and stops before any
// test if it still resolves outside it.
func TestMain(m *testing.M) {
	root, err := os.MkdirTemp("", "browser-cache")
	if err != nil {
		panic(err)
	}
	os.Setenv("GITHUB_TOKEN", "")
	if _, err := scratchcache.Point(root, func(k, v string) { os.Setenv(k, v) }); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(root)
	os.Exit(code)
}
