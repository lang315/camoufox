package fingerprint

import (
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
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
