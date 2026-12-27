package camoufox

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #790: a context of its launch's own OS takes the launch's font list, as
// python/tests/test_context_launch_fonts.py does for pythonlib.
func TestAContextOfTheLaunchsOSTakesItsFonts(t *testing.T) {
	seedContexts(t)
	list := []string{"Of The Launch", "Arial"}
	grid := &config.SpeechdGrid{Languages: [][]string{{"Of the launch", "en"}}, Variants: []string{"none"}}
	win := fingerprint.Preset{}
	win.Navigator.Platform = "Win32"
	win.Screen.Width, win.Screen.Height = 1920, 1080
	win.WebGL.UnmaskedVendor, win.WebGL.UnmaskedRenderer = "Google Inc. (Intel)", "ANGLE (Intel, Intel(R) HD Graphics Direct3D11 vs_5_0 ps_5_0), or similar"
	for _, c := range []struct {
		name, platform string
		opt            ContextOption
		takes          bool
	}{
		{"windows", "Win32", WithContextOS("windows"), true},
		{"linux", "Linux x86_64", WithContextOS("linux"), true},
		{"macos", "MacIntel", WithContextOS("macos"), true},
		{"another OS", "Win32", WithContextOS("linux"), false},
		{"a preset", "Win32", WithContextPreset(win), true},
		{"a preset of another OS", "Linux x86_64", WithContextPreset(win), false},
		{"no record of the launch", "", WithContextOS("windows"), false},
	} {
		b := cpuBrowser("")
		if c.platform != "" {
			cfg := &config.Config{NavigatorPlatform: c.platform, Fonts: list}
			if c.name == "linux" {
				cfg.VoicesSpeechd = grid
			}
			b.recordLaunch(&launchPlan{cfg: cfg})
		}
		for i := range uint64(8) {
			contextRand = func() *rand.Rand { return rand.New(rand.NewPCG(i, 790)) }
			plan := planOf(t, b, c.opt)
			if slices.Equal(plan.fonts, list) != c.takes {
				t.Fatalf("%s: a context claims %d fonts, launch's list taken: %v, want %v", c.name, len(plan.fonts), !c.takes, c.takes)
			}
			want := buildInitScript(initValues{Speechd: grid})
			if c.name == "linux" && voiceLine(plan.initScript) != voiceLine(want) {
				t.Fatalf("a Linux context's voices are not the launch's: %s", voiceLine(plan.initScript))
			}
		}
	}
}

// voiceLine is the init script's setSpeechVoices call.
func voiceLine(script string) string {
	for line := range strings.Lines(script) {
		if strings.Contains(line, "setSpeechVoices") {
			return strings.TrimSpace(line)
		}
	}
	return ""
}
