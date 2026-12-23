package main

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/internal/scratchcache"
)

// TestMain points the cache directory at a scratch one, and stops before any
// test if it still resolves outside it: no test may touch the user's cache.
func TestMain(m *testing.M) {
	if started := os.Getenv(fakeBrowserEnv); started != "" {
		if err := os.WriteFile(started, nil, 0o600); err != nil {
			os.Exit(1)
		}
		time.Sleep(2 * time.Minute)
		os.Exit(1)
	}
	root, err := os.MkdirTemp("", "camoufox-cmd-cache")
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
