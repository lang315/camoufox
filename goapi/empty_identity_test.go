package camoufox

import (
	"context"
	"io"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #744, #746: no browser reports an empty CPU architecture, maker or user agent,
// so a launch refuses one the caller set, as Python does, rather than sending it.
func TestPlanLaunchRefusesAnEmptyIdentityKey(t *testing.T) {
	exe := plannedBuild(t)
	preset := fingerprint.Preset{
		Navigator: fingerprint.PresetNavigator{
			UserAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:135.0) Gecko/20100101 Firefox/135.0",
			Platform:  "MacIntel",
		},
		Screen: fingerprint.PresetScreen{Width: 1920, Height: 1080, ColorDepth: 24},
		WebGL:  fingerprint.PresetWebGL{UnmaskedVendor: "Apple", UnmaskedRenderer: "Apple M1, or similar"},
	}
	for key, message := range map[string]string{
		"cpu:arch":            "camoufox: cpu:arch must be one of ('x86', 'arm'), not ''",
		"cpu:manufacturer":    "camoufox: cpu:manufacturer must name a CPU maker, not ''",
		"navigator.userAgent": "camoufox: navigator.userAgent must be a user agent string, not ''",
	} {
		for name, source := range map[string]Option{
			"drawn": nil, "preset": WithPreset(preset), "no fingerprint": WithNoFingerprint(),
		} {
			lc := &launchConfig{}
			opts := []Option{
				WithExecutablePath(exe), WithHeadless(true), WithOS("linux"), WithEnv("PATH=/usr/bin"),
				WithIKnowWhatImDoing(), WithConfig(&config.Config{Extra: map[string]any{key: ""}}),
			}
			if source != nil {
				opts = append(opts, source)
			}
			for _, o := range opts {
				o(lc)
			}
			_, err := planLaunch(context.Background(), lc, "macos", io.Discard)
			if err == nil || err.Error() != message {
				t.Errorf("%s (%s): error %v, want %q", key, name, err, message)
			}
		}
	}
}
