package camoufox_test

import (
	"testing"

	"github.com/lang315/camoufox/goapi/internal/testbrowser"
)

// browserBinary is testbrowser.Binary.
func browserBinary(t *testing.T) string {
	t.Helper()
	return testbrowser.Binary(t)
}
