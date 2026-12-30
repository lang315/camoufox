package camoufox

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #753: a caller's user agent of another OS than the preset's is kept, as in
// Python: fonts and voices are that OS's, the navigator stays the preset's, and
// a warning i_know_what_im_doing does not silence names the contradiction.
func TestAUserAgentOfAnotherOSThanThePresets(t *testing.T) {
	const (
		macUA   = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:159.0) Gecko/20100101 Firefox/159.0"
		winUA   = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:159.0) Gecko/20100101 Firefox/159.0"
		linUA   = "Mozilla/5.0 (X11; Linux x86_64; rv:159.0) Gecko/20100101 Firefox/159.0"
		warning = "LEAK: config sets navigator.userAgent, which no real machine presents"
	)
	windows := fingerprint.Preset{
		Navigator: fingerprint.PresetNavigator{UserAgent: winUA, Platform: "Win32"},
		Screen:    fingerprint.PresetScreen{Width: 1920, Height: 1080, ColorDepth: 24},
	}
	mac := fingerprint.Preset{
		Navigator: fingerprint.PresetNavigator{UserAgent: macUA, Platform: "MacIntel"},
		Screen:    fingerprint.PresetScreen{Width: 1920, Height: 1080, ColorDepth: 30},
	}
	for _, tc := range []struct {
		preset                         fingerprint.Preset
		ua, font, lacks, platform, appVersion string
		warns                          bool
	}{
		{windows, macUA, "Helvetica Neue", "Segoe UI", "Win32", "5.0 (Windows)", true},
		{mac, winUA, "Segoe UI", "Helvetica Neue", "MacIntel", "5.0 (Macintosh)", true},
		// A Linux user agent rewrites platform and oscpu, so they agree.
		{windows, linUA, "Ubuntu", "Segoe UI", "Linux x86_64", "5.0 (Windows)", false},
		{windows, winUA, "Segoe UI", "Helvetica Neue", "Win32", "5.0 (Windows)", false},
	} {
		defer SetHostGPU("", "")()
		lc := newLaunchConfig(
			WithExecutablePath(plannedBuild(t)), WithHeadless(true), WithEnv("PATH=/usr/bin"), WithIKnowWhatImDoing(),
			WithPreset(tc.preset), WithConfig(&config.Config{NavigatorUserAgent: tc.ua}),
		)
		var warn strings.Builder
		p, err := planLaunch(context.Background(), lc, "macos", &warn)
		if err != nil {
			t.Fatal(err)
		}
		c := p.cfg
		if !slices.Contains(c.Fonts, tc.font) || slices.Contains(c.Fonts, tc.lacks) {
			t.Errorf("%s on %s preset: want fonts with %q and without %q, got %d", tc.ua, tc.platform, tc.font, tc.lacks, len(c.Fonts))
		}
		if c.NavigatorPlatform != tc.platform || c.NavigatorAppVersion != tc.appVersion {
			t.Errorf("%s: platform %q appVersion %q, want %q %q", tc.ua, c.NavigatorPlatform, c.NavigatorAppVersion, tc.platform, tc.appVersion)
		}
		if got := strings.Contains(warn.String(), warning); got != tc.warns {
			t.Errorf("%s: warned %v, want %v:\n%s", tc.ua, got, tc.warns, warn.String())
		}
	}
}

// #753: the same holds for a fingerprint= and for a drawn identity under an
// explicit os=.
func TestAUserAgentOfAnotherOSThanTheFingerprintsAndTheOS(t *testing.T) {
	const macUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:152.0) Gecko/20100101 Firefox/152.0"
	fp := fingerprint.Fingerprint{
		"navigator": map[string]any{"userAgent": strings.Replace(macUA, "Macintosh; Intel Mac OS X 10.15", "Windows NT 10.0; Win64; x64", 1),
			"platform": "Win32", "hardwareConcurrency": float64(8)},
		"screen": map[string]any{"width": float64(1920), "height": float64(1080)},
		"window": map[string]any{"outerWidth": float64(1600), "outerHeight": float64(900), "devicePixelRatio": float64(1), "screenX": float64(0), "screenY": float64(0)},
	}
	for name, source := range map[string]Option{"fingerprint": WithFingerprint(fp), "os": WithOS("windows")} {
		lc := newLaunchConfig(
			WithExecutablePath(plannedBuild(t)), WithHeadless(true), WithEnv("PATH=/usr/bin"), WithIKnowWhatImDoing(),
			WithOS("windows"), source, WithConfig(&config.Config{NavigatorUserAgent: macUA}),
		)
		defer SetHostGPU("", "")()
		var warn strings.Builder
		p, err := planLaunch(context.Background(), lc, "macos", &warn)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(p.cfg.Fonts, "Helvetica Neue") || p.cfg.NavigatorPlatform != "Win32" {
			t.Errorf("%s: platform %q, fonts lack Helvetica Neue", name, p.cfg.NavigatorPlatform)
		}
		if !strings.Contains(warn.String(), "LEAK: config sets navigator.userAgent, which no real machine presents") {
			t.Errorf("%s: no warning:\n%s", name, warn.String())
		}
	}
}
