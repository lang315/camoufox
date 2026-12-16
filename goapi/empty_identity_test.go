package camoufox

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/juggler"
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

// #746: a preset's own userAgent "" is refused too, for a launch and a context.
// A preset without the key is not.
func TestAPresetsEmptyUserAgentIsRefused(t *testing.T) {
	const message = "navigator.userAgent must be a user agent string, not ''"
	b := &Browser{info: juggler.BrowserGetInfoResult{Version: "Firefox/152.0"}, window: launchWindow{outer: [2]uint32{1280, 1040}}}
	for name, tc := range map[string]struct {
		navigator string
		refused   bool
	}{
		"empty":  {`{"userAgent": "", "platform": "Win32"}`, true},
		"absent": {`{"platform": "Win32"}`, false},
	} {
		var preset fingerprint.Preset
		raw := `{"navigator": ` + tc.navigator + `, "screen": {"width": 1920, "height": 1080, "colorDepth": 24}}`
		if err := json.Unmarshal([]byte(raw), &preset); err != nil {
			t.Fatal(err)
		}
		_, launchErr := planExtra(t, &config.Config{}, WithPreset(preset))
		var co contextConfig
		WithContextPreset(preset)(&co)
		_, contextErr := b.planContext(context.Background(), co)
		for path, err := range map[string]error{"launch": launchErr, "context": contextErr} {
			if got := err != nil && strings.HasSuffix(err.Error(), message); got != tc.refused {
				t.Errorf("%s userAgent, %s: error %v, want refused %v", name, path, err, tc.refused)
			}
		}
	}
}
