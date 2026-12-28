package camoufox

import (
	"encoding/json"
	"math/rand/v2"
	"os"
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
			b.recordLaunch(&launchPlan{cfg: &config.Config{NavigatorPlatform: c.platform, Fonts: list}}, "linux", false, false)
		}
		for i := range uint64(8) {
			contextRand = func() *rand.Rand { return rand.New(rand.NewPCG(i, 790)) }
			if plan := planOf(t, b, c.opt); slices.Equal(plan.fonts, list) != c.takes {
				t.Fatalf("%s: a context claims %d fonts, launch's list taken: %v, want %v", c.name, len(plan.fonts), !c.takes, c.takes)
			}
		}
	}
}

// A Linux context's voices are those of the Ubuntu release its launch's list
// shows, also where the launch's caller set voices and so has no grid.
func TestALinuxContextsVoicesAreOfTheLaunchListsRelease(t *testing.T) {
	seedContexts(t)
	var lists struct {
		Lin []struct {
			Release string
			Fonts   []string
		}
	}
	var voices struct {
		Lin struct {
			Releases map[string]struct{ Speechd config.SpeechdGrid }
		}
	}
	for name, into := range map[string]any{"font-lists.json": &lists, "voice-manifests.json": &voices} {
		raw, err := os.ReadFile("pkg/fingerprint/data/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, into); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range lists.Lin {
		if e.Release == "ubuntu2404" { // the commoner release, which most draws name
			continue
		}
		grid := voices.Lin.Releases[e.Release].Speechd
		want := "w.setSpeechVoices(" + pyJSONString(speechdJSON(grid)) + ")"
		b := cpuBrowser("")
		b.recordLaunch(&launchPlan{cfg: &config.Config{NavigatorPlatform: "Linux x86_64", Fonts: append(slices.Clone(e.Fonts), "Mine")}}, "linux", false, false)
		for i := range uint64(8) {
			contextRand = func() *rand.Rand { return rand.New(rand.NewPCG(i, 790)) }
			if plan := planOf(t, b, WithContextOS("linux")); !strings.Contains(plan.initScript, want) {
				t.Fatalf("draw %d: the voices are not %s's", i, e.Release)
			}
		}
		return
	}
	t.Fatal("every Linux list is of the common release")
}
