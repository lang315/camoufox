package camoufox

import (
	"context"
	"fmt"
	"io"
	"os"
	"testing"
)

// TestMain unpacks the fpgen model's values.dat into a scratch directory, not
// the user's cache.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "fpgen-data")
	if err != nil {
		panic(err)
	}
	os.Setenv("CAMOUFOX_FPGEN_DATA", dir)
	// A launch with no executable path fetches a browser into the user's cache;
	// only a test that isolates the cache (isolatedCache) may reach that.
	ensureBrowser = func(context.Context, string, string, io.Writer) (string, error) {
		fmt.Fprintln(os.Stderr, "a test reached the browser fetch without isolatedCache; it would write to the user's cache")
		os.Exit(1)
		return "", nil
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
