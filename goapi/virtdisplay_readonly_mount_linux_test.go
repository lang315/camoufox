package camoufox

import (
	"errors"
	"os"
	"testing"
)

// #833: virtual-gpu sees a real read-only mount. It runs only under
// ci/readonly_x11.sh, as TestManagedDisplayUnderAReadOnlySocketFolder does.
func TestGPUDisplayRefusesTheRealReadOnlyMount(t *testing.T) {
	if os.Getenv("CAMOUFOX_READONLY_X11") == "" {
		t.Skip("run it under ci/readonly_x11.sh")
	}
	if _, err := startGPUDisplay(t.Context(), gpuDevice{}, false, true); !errors.Is(err, ErrCannotExecuteXorg) || !socketDirReadOnly() {
		t.Errorf("startGPUDisplay: %v, want the read-only mount refusal", err)
	}
}
