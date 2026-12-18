// Package scratchcache points the launcher cache at a scratch directory for
// tests, and refuses to go on when it still resolves anywhere else: a test that
// fetches a browser must never write to the user's cache (pythonlib #280,
// typescript #269).
package scratchcache

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/internal/cachedir"
)

// Point sends every variable the cache directory is computed from to root, with
// set (os.Setenv, or a test's Setenv), and returns the cache directory.
func Point(root string, set func(key, value string)) (string, error) {
	for _, env := range []string{"HOME", "USERPROFILE", "XDG_CACHE_HOME", "LOCALAPPDATA"} {
		set(env, root)
	}
	return Check(root)
}

// Check returns the cache directory, or an error when it is outside root.
func Check(root string) (string, error) {
	cache, err := cachedir.User()
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(cache, root+string(os.PathSeparator)) {
		return "", fmt.Errorf("the cache directory %s is outside %s", cache, root)
	}
	return cache, nil
}

// InTempDir is an error unless dir is inside the OS temp directory.
func InTempDir(dir string) error {
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(real, tmp+string(os.PathSeparator)) {
		return fmt.Errorf("%s is not inside the temp directory %s", dir, tmp)
	}
	return nil
}

// Isolate gives the test a cache directory of its own and returns it.
func Isolate(t testing.TB) string {
	t.Helper()
	cache, err := Point(t.TempDir(), t.Setenv)
	if err != nil {
		t.Fatal(err)
	}
	return cache
}
