package camoufox_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// basicRenderDriverSkipReason is why a test of a browser that renders as its
// host does not apply there, "" where it does.
func basicRenderDriverSkipReason(hostOS string, host *[2]string) string {
	if hostOS != "windows" || host == nil || !strings.Contains(host[1], "Microsoft Basic Render Driver") ||
		fingerprint.RecordedGPU(hostOS, host[0], host[1]) {
		return ""
	}
	return fmt.Sprintf("not applicable: this Windows host renders on %q, a software renderer in a spelling fpgen did not record", host[1])
}

// Only Windows' software renderer, where fpgen did not record it, is excused (windows-basic-render-driver-is-not-applicable
// in ci/tribal-rules.yml). Every other host runs the test and fails where its GPU is missing.
func TestOnlyWindowsBasicRenderDriverIsNotApplicable(t *testing.T) {
	// The pair a hosted Windows runner reports.
	basic := &[2]string{"Google Inc. (Microsoft)", "ANGLE (Microsoft, Microsoft Basic Render Driver (0x0000008C) Direct3D11 vs_5_0 ps_5_0), or similar"}
	// The spelling fpgen did record Firefox reporting on Windows.
	recorded := &[2]string{"Google Inc. (Microsoft)", "ANGLE (Microsoft, Microsoft Basic Render Driver Direct3D11 vs_5_0 ps_5_0), or similar"}
	for name, c := range map[string]struct {
		hostOS     string
		host       *[2]string
		applicable bool
	}{
		"Basic Render Driver on Windows":    {"windows", basic, false},
		"a recorded Basic Render Driver":    {"windows", recorded, true},
		"Basic Render Driver on another OS": {"linux", basic, true},
		"no WebGL":                          {"windows", nil, true},
		"an unrecorded hardware GPU":        {"windows", &[2]string{"Acme", "Acme Imaginary GPU"}, true},
		"another Microsoft renderer":        {"windows", &[2]string{"Google Inc. (Microsoft)", "ANGLE (Microsoft, Microsoft Remote Display Adapter Direct3D11 vs_5_0 ps_5_0), or similar"}, true},
	} {
		reason := basicRenderDriverSkipReason(c.hostOS, c.host)
		if (reason == "") != c.applicable {
			t.Errorf("%s: reason %q, want applicable %v", name, reason, c.applicable)
		}
		if reason != "" && !strings.Contains(reason, c.host[1]) {
			t.Errorf("%s: reason %q does not name the renderer", name, reason)
		}
	}
}
