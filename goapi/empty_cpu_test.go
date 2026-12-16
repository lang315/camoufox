package camoufox

import (
	"context"
	"io"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// #744: no machine reports an empty CPU architecture or maker, so a launch
// refuses one the caller set, as Python does, rather than sending it.
func TestPlanLaunchRefusesAnEmptyCPUKey(t *testing.T) {
	exe := plannedBuild(t)
	for key, message := range map[string]string{
		"cpu:arch":         "camoufox: cpu:arch must be one of ('x86', 'arm'), not ''",
		"cpu:manufacturer": "camoufox: cpu:manufacturer must name a CPU maker, not ''",
	} {
		for _, noFingerprint := range []bool{false, true} {
			lc := &launchConfig{}
			opts := []Option{
				WithExecutablePath(exe), WithHeadless(true), WithOS("linux"), WithEnv("PATH=/usr/bin"),
				WithIKnowWhatImDoing(), WithConfig(&config.Config{Extra: map[string]any{key: ""}}),
			}
			if noFingerprint {
				opts = append(opts, WithNoFingerprint())
			}
			for _, o := range opts {
				o(lc)
			}
			_, err := planLaunch(context.Background(), lc, "macos", io.Discard)
			if err == nil || err.Error() != message {
				t.Errorf("%s (no fingerprint %v): error %v, want %q", key, noFingerprint, err, message)
			}
		}
	}
}
