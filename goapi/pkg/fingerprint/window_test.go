package fingerprint

import (
	"math/rand/v2"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// #166: goapi left window.outer* unset, so browser-init.patch kept 1280x1040
// on any screen. The browser reports the available screen as the whole screen
// less the claimed OS's baseline taskbar (follow_baseline_protection in
// pythonlib), so every draw must claim exactly that and fit the window inside
// it. The old 40/25/27 taskbars put a go-macos window 51 px below the reported
// avail (e2e run 38413736022).
func TestGeneratedWindowFitsScreen(t *testing.T) {
	for _, osName := range []string{"windows", "macos", "linux"} {
		for _, src := range sources {
			rng := rand.New(rand.NewPCG(1, 2))
			for i := 0; i < src.draws; i++ {
				cfg := &config.Config{}
				if err := Generate(cfg, Options{OS: osName, Rand: rng, RandomPreset: src.preset}); err != nil {
					t.Fatal(err)
				}
				sw, sh := *cfg.ScreenWidth, *cfg.ScreenHeight
				aw, ah := *cfg.ScreenAvailWidth, *cfg.ScreenAvailHeight
				if cfg.WindowOuterWidth == nil || cfg.WindowOuterHeight == nil {
					t.Fatalf("%s draw %d: window.outer* unset", osName, i)
				}
				ow, oh := *cfg.WindowOuterWidth, *cfg.WindowOuterHeight
				if !(ow <= aw && aw == sw && oh <= ah && ah == sh-launcher.BaselineTaskbarHeight[osKey(osName)]) {
					t.Fatalf("%s %s draw %d: screen %dx%d avail %dx%d outer %dx%d", osName, src.name, i, sw, sh, aw, ah, ow, oh)
				}
			}
		}
	}
}

// sources are the identities Generate draws with no fingerprint or preset
// named: fpgen's by default, a bundled preset with RandomPreset. A preset is
// cheap to draw and the bundle is finite, so its draws cover it.
var sources = []struct {
	name   string
	preset bool
	draws  int
}{{"fpgen", false, 100}, {"preset", true, 300}}

// #166: with no voices for linux and no block flag, the browser registered
// the host's own voices (Microsoft voices on a Windows host).
func TestGenerateAlwaysBlocksHostVoices(t *testing.T) {
	for _, osName := range []string{"windows", "macos", "linux"} {
		cfg := &config.Config{}
		if err := Generate(cfg, Options{OS: osName, Rand: rand.New(rand.NewPCG(3, 4))}); err != nil {
			t.Fatal(err)
		}
		if cfg.VoicesBlockIfNotDefined == nil || !*cfg.VoicesBlockIfNotDefined {
			t.Fatalf("%s: voices:blockIfNotDefined not set", osName)
		}
	}
}

// pythonlib's follow_baseline_protection: more than one touch point reads as 5
// in the browser, so the identity must claim 5.
func TestGeneratedTouchPointsFollowBaseline(t *testing.T) {
	for _, osName := range []string{"windows", "macos", "linux"} {
		for _, src := range sources {
			rng := rand.New(rand.NewPCG(5, 6))
			for i := 0; i < src.draws; i++ {
				cfg := &config.Config{}
				if err := Generate(cfg, Options{OS: osName, Rand: rng, RandomPreset: src.preset}); err != nil {
					t.Fatal(err)
				}
				if p := cfg.NavigatorMaxTouchPoints; p != nil && *p > 1 && *p != launcher.BaselineMultiTouchPoints {
					t.Fatalf("%s %s draw %d: maxTouchPoints %d, the browser reports %d", osName, src.name, i, *p, launcher.BaselineMultiTouchPoints)
				}
			}
		}
	}
}
