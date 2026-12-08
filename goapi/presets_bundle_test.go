package camoufox_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/config"
)

type bundlePreset struct {
	Navigator struct {
		Platform            string `json:"platform"`
		HardwareConcurrency int    `json:"hardwareConcurrency"`
	} `json:"navigator"`
	Screen struct {
		Width            int     `json:"width"`
		Height           int     `json:"height"`
		DevicePixelRatio float64 `json:"devicePixelRatio"`
	} `json:"screen"`
	WebGL struct {
		UnmaskedRenderer string `json:"unmaskedRenderer"`
	} `json:"webgl"`
}

// pythonlibPresets reads one of pythonlib's preset bundles, the reference the
// launchers draw from.
func pythonlibPresets(t *testing.T, file string) map[string][]bundlePreset {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "python", "src", "camoufox", file))
	if err != nil {
		t.Fatal(err)
	}
	var b struct {
		Presets map[string][]bundlePreset `json:"presets"`
	}
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	return b.Presets
}

func presetID(platform, renderer string, width, height, cores uint32) string {
	return fmt.Sprintf("%s|%s|%dx%d|%d", platform, renderer, width, height, cores)
}

func drawnID(c *config.Config) string {
	return presetID(c.NavigatorPlatform, c.WebGLRenderer, *c.ScreenWidth, *c.ScreenHeight, *c.NavigatorHardwareConcurrency)
}

func bundleIDs(presets []bundlePreset) map[string]bool {
	ids := map[string]bool{}
	for _, p := range presets {
		ids[presetID(p.Navigator.Platform, p.WebGL.UnmaskedRenderer, uint32(p.Screen.Width), uint32(p.Screen.Height), uint32(p.Navigator.HardwareConcurrency))] = true
	}
	return ids
}

var bundleOSes = []string{"windows", "macos", "linux"}

// #570: the presets come from the bundle fingerprints.py _select_presets_file
// picks for the launched build: the v150 one from Firefox 149, the original below.
func TestPresetsComeFromTheBundleForTheBuildsVersion(t *testing.T) {
	// 0 keeps the preset's core count, which drawnID reads to name the preset (#610 sets the host's).
	t.Cleanup(camoufox.SetHostCPUCount(func() int { return 0 }))
	for version, file := range map[string]string{
		"159.0": "fingerprint-presets-v150.json",
		"149.0": "fingerprint-presets-v150.json",
		"148.0": "fingerprint-presets.json",
	} {
		bundle := pythonlibPresets(t, file)
		exe := fakeBuild(t, version)
		for _, osName := range bundleOSes {
			want := bundleIDs(bundle[osName])
			rng := rand.New(rand.NewPCG(1, 2))
			for i := 0; i < 40; i++ {
				c := drawnConfig(t, exe, camoufox.WithRandomPreset(), camoufox.WithOS(osName), camoufox.WithRand(rng))
				if id := drawnID(c); !want[id] {
					t.Fatalf("Firefox %s, %s draw %d: %s is not a preset of %s", version, osName, i, id, file)
				}
			}
		}
	}
}

// dpr1Screens are the screens fingerprints.py _real_dpr1_screens draws from:
// the bundle's own, recorded at a devicePixelRatio within 0.02 of 1.
func dpr1Screens(presets []bundlePreset) map[[2]uint32]bool {
	pool := map[[2]uint32]bool{}
	for _, p := range presets {
		if p.Screen.Width > 0 && p.Screen.DevicePixelRatio != 0 && math.Abs(p.Screen.DevicePixelRatio-1) < 0.02 {
			pool[[2]uint32{uint32(p.Screen.Width), uint32(p.Screen.Height)}] = true
		}
	}
	return pool
}

// #570: headless Firefox renders at a devicePixelRatio of 1, so a preset screen
// recorded on a scaled display is swapped for one a real device reports at 1, as
// resample_screen_for_dpr1 does.
func TestHeadlessDrawsAScreenRecordedAtRatioOne(t *testing.T) {
	bundle := pythonlibPresets(t, "fingerprint-presets-v150.json")
	exe := fakeBuild(t, "159.0")
	for _, osName := range bundleOSes {
		pool, taskbar := dpr1Screens(bundle[osName]), launcherTaskbar(t, osName)
		rng := rand.New(rand.NewPCG(3, 4))
		for i := 0; i < 40; i++ {
			c := drawnConfig(t, exe, camoufox.WithRandomPreset(), camoufox.WithOS(osName), camoufox.WithHeadless(true), camoufox.WithRand(rng))
			if s := [2]uint32{*c.ScreenWidth, *c.ScreenHeight}; !pool[s] {
				t.Fatalf("%s headless draw %d: screen %dx%d was not recorded at a devicePixelRatio of 1", osName, i, s[0], s[1])
			}
			if want := *c.ScreenHeight - taskbar; *c.ScreenAvailHeight != want || *c.ScreenAvailWidth != *c.ScreenWidth {
				t.Fatalf("%s headless draw %d: available %dx%d does not follow the screen %dx%d", osName, i, *c.ScreenAvailWidth, *c.ScreenAvailHeight, *c.ScreenWidth, *c.ScreenHeight)
			}
		}
	}
}

// launcherTaskbar is BASELINE_TASKBAR_HEIGHT, which the available screen follows.
func launcherTaskbar(t *testing.T, osName string) uint32 {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("pkg", "fingerprint", "data", "launcher-constants.json"))
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		BaselineTaskbarHeight map[string]uint32 `json:"baselineTaskbarHeight"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	h, ok := c.BaselineTaskbarHeight[map[string]string{"windows": "win", "macos": "mac", "linux": "lin"}[osName]]
	if !ok {
		t.Fatalf("launcher-constants.json has no taskbar height for %s", osName)
	}
	return h
}

// The swap is headless-only, and a screen the caller set is theirs.
func TestRatioOneSwapLeavesHeadfulAndCallerScreens(t *testing.T) {
	// 0 keeps the preset's core count, which drawnID reads to name the preset (#610 sets the host's).
	t.Cleanup(camoufox.SetHostCPUCount(func() int { return 0 }))
	bundle := pythonlibPresets(t, "fingerprint-presets-v150.json")
	exe := fakeBuild(t, "159.0")
	want, pool := bundleIDs(bundle["macos"]), dpr1Screens(bundle["macos"])
	scaled := 0
	rng := rand.New(rand.NewPCG(5, 6))
	for i := 0; i < 40; i++ {
		c := drawnConfig(t, exe, camoufox.WithRandomPreset(), camoufox.WithOS("macos"), camoufox.WithRand(rng))
		if id := drawnID(c); !want[id] {
			t.Fatalf("headful draw %d: %s is not a v150 macOS preset with its own screen", i, id)
		}
		if !pool[[2]uint32{*c.ScreenWidth, *c.ScreenHeight}] {
			scaled++
		}
	}
	if scaled == 0 {
		t.Fatal("no headful draw kept a scaled screen: the control cannot tell a swap from none")
	}
	// Any screen.* or window.* key the caller set keeps the drawn screen, as
	// utils.py's _user_set_screen_window does.
	for name, caller := range map[string]func() *config.Config{
		"screen size": func() *config.Config {
			return &config.Config{ScreenWidth: config.Uint32(1512), ScreenHeight: config.Uint32(982)}
		},
		"window only":  func() *config.Config { return &config.Config{WindowOuterWidth: config.Uint32(1200)} },
		"avail only":   func() *config.Config { return &config.Config{ScreenAvailWidth: config.Uint32(1512)} },
		"extra screen": func() *config.Config { return &config.Config{Extra: map[string]any{"screen.colorDepth": 30}} },
	} {
		rng := rand.New(rand.NewPCG(7, 8))
		for i := 0; i < 20; i++ { // most macOS presets are recorded at 2, so a swap would show
			c := caller()
			if _, err := camoufox.Launch(context.Background(), camoufox.WithExecutablePath(exe), camoufox.WithRandomPreset(), camoufox.WithOS("macos"),
				camoufox.WithHeadless(true), camoufox.WithConfig(c), camoufox.WithRand(rng)); err == nil {
				t.Fatal("launch of a build that cannot start succeeded")
			}
			kept := want[drawnID(c)] // the preset's own screen
			if name == "screen size" {
				kept = *c.ScreenWidth == 1512 && *c.ScreenHeight == 982
			}
			if !kept {
				t.Fatalf("%s, headless draw %d: screen %dx%d was swapped", name, i, *c.ScreenWidth, *c.ScreenHeight)
			}
		}
	}
}
