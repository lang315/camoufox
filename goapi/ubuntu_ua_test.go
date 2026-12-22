package camoufox

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/juggler"
)

// #800: a drawn Linux identity presents Ubuntu's Firefox, whose fonts and
// voices it has; a user agent from the caller, a preset or a saved fingerprint
// is kept.
const ubuntuToken = "(X11; Ubuntu; Linux x86_64; rv:"

const mozillaUA = "Mozilla/5.0 (X11; Linux x86_64; rv:159.0) Gecko/20100101 Firefox/159.0"

func ubuntuPlan(t *testing.T, opts ...Option) *config.Config {
	t.Helper()
	cfg, err := PlannedConfig(append([]Option{
		WithExecutablePath(plannedBuild(t)), WithOS("linux"), WithHeadless(true), WithEnv("PATH=/usr/bin"),
	}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestADrawnLinuxLaunchIsUbuntusFirefox(t *testing.T) {
	c := ubuntuPlan(t)
	// Recorded Ubuntu Firefox 146 in fpgen's data: these values.
	if !strings.Contains(c.NavigatorUserAgent, ubuntuToken) || c.NavigatorAppVersion != "5.0 (X11; Ubuntu)" ||
		c.NavigatorOscpu != "Linux x86_64" || c.NavigatorPlatform != "Linux x86_64" {
		t.Errorf("UA %q, appVersion %q, oscpu %q, platform %q: want Ubuntu's Firefox",
			c.NavigatorUserAgent, c.NavigatorAppVersion, c.NavigatorOscpu, c.NavigatorPlatform)
	}
}

func TestADrawnLinuxContextIsUbuntusFirefox(t *testing.T) {
	defer SetHostGPU("", "")()
	b := &Browser{info: juggler.BrowserGetInfoResult{Version: "Firefox/152.0"}, window: launchWindow{outer: [2]uint32{1280, 1040}}}
	plan, err := b.planContext(context.Background(), contextConfig{os: "linux"})
	if err != nil {
		t.Fatal(err)
	}
	ua, err := json.Marshal(plan.userAgent)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.userAgent, ubuntuToken) ||
		!strings.Contains(plan.initScript, "setNavigatorUserAgent("+string(ua)+")") ||
		!strings.Contains(plan.initScript, `setNavigatorAppVersion("5.0 (X11; Ubuntu)")`) {
		t.Errorf("UA %q, script %s: want Ubuntu's Firefox in both", plan.userAgent, plan.initScript)
	}
}

func TestALinuxUserAgentTheLaunchDidNotDrawIsKept(t *testing.T) {
	saved := fingerprint.Fingerprint{"navigator": map[string]any{"userAgent": mozillaUA, "platform": "Linux x86_64"}}
	preset := fingerprint.Preset{Navigator: fingerprint.PresetNavigator{UserAgent: mozillaUA, Platform: "Linux x86_64"}}
	for name, opt := range map[string]Option{
		"caller":            WithConfig(&config.Config{NavigatorUserAgent: mozillaUA}),
		"preset":            WithPreset(preset),
		"saved fingerprint": WithFingerprint(saved),
	} {
		if ua := ubuntuPlan(t, opt).NavigatorUserAgent; strings.Contains(ua, "Ubuntu") {
			t.Errorf("%s: UA %q, want it kept", name, ua)
		}
	}
	if v := ubuntuPlan(t, WithConfig(&config.Config{NavigatorAppVersion: "5.0 (X11)"})).NavigatorAppVersion; v != "5.0 (X11)" {
		t.Errorf("appVersion %q, want the caller's", v)
	}
}
