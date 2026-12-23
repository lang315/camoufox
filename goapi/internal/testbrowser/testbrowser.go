// Package testbrowser is how a test gets the browser under test.
package testbrowser

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// Binary returns the browser under test, from CAMOUFOX_BIN. Without one the
// test skips on a developer machine and fails in CI unless the job lists "browser" in
// CAMOUFOX_TEST_ALLOW_MISSING, as e2e/util.py and typescript/tests/prereq.ts do: a
// skip reads as green, so a job that forgot the browser would pass having tested nothing.
func Binary(t *testing.T) string {
	t.Helper()
	bin, err := lookup(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	if bin == "" {
		t.Skip("set CAMOUFOX_BIN to run")
	}
	return bin
}

// lookup returns the binary path, "" when a skip is allowed, or an error when CI requires one.
func lookup(getenv func(string) string) (string, error) {
	if bin := getenv("CAMOUFOX_BIN"); bin != "" {
		return bin, nil
	}
	if getenv("CI") == "" {
		return "", nil
	}
	for _, name := range strings.Split(getenv("CAMOUFOX_TEST_ALLOW_MISSING"), ",") {
		if strings.TrimSpace(name) == "browser" {
			return "", nil
		}
	}
	return "", fmt.Errorf(`test prerequisite missing in CI: browser (CAMOUFOX_BIN is unset); provide it or add "browser" to CAMOUFOX_TEST_ALLOW_MISSING with the reason it cannot be`)
}
