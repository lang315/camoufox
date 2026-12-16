package camoufox

import (
	"context"
	"regexp"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

var hevcCall = regexp.MustCompile(`setHevcSupport\("(\w+)"\)`)

// hevcStateSent is the state the init script of a new context sends, on a browser launched
// on hostOS with opts; "" when it sends none.
func hevcStateSent(t *testing.T, hostOS string, launch []Option, opts ...ContextOption) string {
	t.Helper()
	bc, seen := answeringContext(t)
	b := bc.b
	b.info.Version = "Firefox/152.0"
	b.contexts = map[string]*BrowserContext{}
	b.recordLaunch(hostHidingPlan(t, hostOS, launch...))
	b.cpuArch = "" // the CPU the launch drew would refuse some OSes, whatever HEVC says
	if _, err := b.NewContext(context.Background(), opts...); err != nil {
		t.Fatal(err)
	}
	lastSent(t, seen) // Browser.createBrowserContext
	script := lastSent(t, seen)["scripts"].([]any)[0].(map[string]any)["script"].(string)
	if m := hevcCall.FindStringSubmatch(script); m != nil {
		return m[1]
	}
	return ""
}

// #739: every context is told its own HEVC state, as python/tests/test_context_hevc.py pins for
// Python: the host's own OS the real decoder, another Windows or macOS "yes", another Linux "no".
func TestContextIsSentItsOwnHEVCState(t *testing.T) {
	for _, c := range []struct{ host, launch, context, want string }{
		{"linux", "windows", "linux", "real"},
		{"linux", "windows", "windows", "yes"},
		{"linux", "windows", "macos", "yes"},
		{"linux", "linux", "linux", "real"},
		{"macos", "linux", "macos", "real"},
		{"macos", "linux", "windows", "yes"},
		{"macos", "windows", "linux", "no"},
		{"windows", "macos", "windows", "real"},
	} {
		if got := hevcStateSent(t, c.host, []Option{WithOS(c.launch)}, WithContextOS(c.context)); got != c.want {
			t.Errorf("%s host, %s launch, %s context: sent %q, want %q", c.host, c.launch, c.context, got, c.want)
		}
	}
	preset := fingerprint.Preset{}
	preset.Navigator.Platform = "Linux x86_64"
	if got := hevcStateSent(t, "macos", []Option{WithOS("windows")}, WithContextPreset(preset)); got != "no" {
		t.Errorf("a Linux preset on a macOS host: sent %q, want %q", got, "no")
	}
}

// A caller's codec keys answer for every context: none is told otherwise.
func TestContextKeepsACallersCodecKeys(t *testing.T) {
	keys := WithConfig(&config.Config{MediaCanPlayType: map[string]string{"hvc1": "maybe"}})
	for _, launch := range []string{"windows", "linux"} {
		if got := hevcStateSent(t, "linux", []Option{WithOS(launch), keys}, WithContextOS(launch)); got != "" {
			t.Errorf("%s launch with a caller's codec keys: sent %q", launch, got)
		}
	}
}
