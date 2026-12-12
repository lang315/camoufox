package camoufox_test

import (
	"context"
	"math/rand/v2"
	"strings"
	"testing"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #590: WithScreen bounds the drawn screen headless and headful, with minimums,
// as Python's screen=Screen(...). One axis per case: the draw honours only the
// height when both are bounded, as pythonlib's does (#463).
func TestScreenBoundsTheDraw(t *testing.T) {
	exe := fakeBuild(t, "159.0")
	for name, c := range map[string]struct {
		bound  camoufox.Screen
		inside func(width, height uint32) bool
	}{
		"min width":  {camoufox.Screen{MinWidth: 2560}, func(w, _ uint32) bool { return w >= 2560 }},
		"max height": {camoufox.Screen{MaxHeight: 800}, func(_, h uint32) bool { return h <= 800 }},
	} {
		outside := 0
		for i := range uint64(20) {
			seed := func() camoufox.Option { return camoufox.WithRand(rand.New(rand.NewPCG(i, 4))) }
			for _, headless := range []bool{true, false} {
				got := drawnConfig(t, exe, camoufox.WithOS("windows"), camoufox.WithScreen(c.bound), camoufox.WithHeadless(headless), seed())
				if !c.inside(*got.ScreenWidth, *got.ScreenHeight) {
					t.Fatalf("%s, headless %v, draw %d: screen %dx%d", name, headless, i, *got.ScreenWidth, *got.ScreenHeight)
				}
			}
			unbounded := drawnConfig(t, exe, camoufox.WithOS("windows"), camoufox.WithHeadless(true), seed())
			if !c.inside(*unbounded.ScreenWidth, *unbounded.ScreenHeight) {
				outside++
			}
		}
		if outside == 0 {
			t.Fatalf("%s: every unbounded draw was inside it: the control cannot tell a bound from none", name)
		}
	}
}

func scaledPreset(platform, userAgent string, width, height int, ratio float64) fingerprint.Preset {
	return fingerprint.Preset{
		Navigator: fingerprint.PresetNavigator{Platform: platform, UserAgent: userAgent, HardwareConcurrency: 8},
		Screen:    fingerprint.PresetScreen{Width: width, Height: height, ColorDepth: 24, DevicePixelRatio: ratio},
	}
}

const windowsUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:135.0) Gecko/20100101 Firefox/135.0"

// A caller's screen takes the place of the monitor's size in the headful clamp
// (Python's `screen or get_screen_cons()`); the monitor's visible height stays.
// A preset is never drawn to the bound, so headless it keeps its screen.
func TestScreenReplacesTheDisplaySize(t *testing.T) {
	exe := fakeBuild(t, "159.0")
	preset := camoufox.WithPreset(scaledPreset("Win32", windowsUA, 2560, 1440, 1))
	for name, c := range map[string]struct {
		opts          []camoufox.Option
		width, height uint32
	}{
		"monitor alone":                 {[]camoufox.Option{camoufox.WithDisplay(laptop)}, 1366, 768},
		"screen over a smaller monitor": {[]camoufox.Option{camoufox.WithDisplay(laptop), camoufox.WithScreen(camoufox.Screen{MaxWidth: 1920, MaxHeight: 1080})}, 1920, 1080},
		"screen with no maximum":        {[]camoufox.Option{camoufox.WithDisplay(laptop), camoufox.WithScreen(camoufox.Screen{MinWidth: 800})}, 2560, 1440},
		"empty screen":                  {[]camoufox.Option{camoufox.WithDisplay(laptop), camoufox.WithScreen(camoufox.Screen{})}, 2560, 1440},
		"headless":                      {[]camoufox.Option{camoufox.WithScreen(camoufox.Screen{MaxWidth: 1920}), camoufox.WithHeadless(true)}, 2560, 1440},
		"virtual display":               {[]camoufox.Option{camoufox.WithScreen(camoufox.Screen{MaxWidth: 1920}), camoufox.WithVirtualDisplay(":99")}, 2560, 1440},
	} {
		got := drawnConfig(t, exe, append(c.opts, preset)...)
		if *got.ScreenWidth != c.width || *got.ScreenHeight != c.height {
			t.Errorf("%s: screen %dx%d, want %dx%d", name, *got.ScreenWidth, *got.ScreenHeight, c.width, c.height)
		}
	}

	mac := camoufox.Display{Width: 1440, Height: 900, VisibleHeight: 790}
	got := drawnConfig(t, exe, preset, camoufox.WithDisplay(mac), camoufox.WithScreen(camoufox.Screen{MaxWidth: 2560, MaxHeight: 1440}))
	if *got.ScreenHeight != 1440 || *got.WindowOuterHeight != 790 {
		t.Errorf("screen height %d, window height %d, want 1440 and the 790 visible", *got.ScreenHeight, *got.WindowOuterHeight)
	}
}

// A pinned window is checked against the caller's maximum, with Python's text.
func TestPinnedWindowThatExceedsTheScreenBoundFailsTheLaunch(t *testing.T) {
	exe := fakeBuild(t, "159.0")
	t.Cleanup(camoufox.SetHostGPU("", ""))
	_, err := camoufox.Launch(context.Background(), camoufox.WithExecutablePath(exe), camoufox.WithOS("windows"),
		camoufox.WithScreen(camoufox.Screen{MaxWidth: 1920}), camoufox.WithRand(rand.New(rand.NewPCG(3, 3))),
		camoufox.WithConfig(&config.Config{WindowOuterWidth: config.Uint32(2000), WindowOuterHeight: config.Uint32(500)}))
	want := "window.outerWidth 2000 at display scale 1 needs 2000 pixels, but this monitor has 1920"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Launch error = %v, want %q", err, want)
	}
}

// resample_screen_for_dpr1 runs only when headless and screen is None.
func TestHeadlessScreenBoundKeepsThePresetsScreen(t *testing.T) {
	exe := fakeBuild(t, "159.0")
	preset := camoufox.WithPreset(scaledPreset("Win32", windowsUA, 1111, 777, 2))
	resampled := drawnConfig(t, exe, preset, camoufox.WithHeadless(true))
	if *resampled.ScreenWidth == 1111 {
		t.Fatal("control: a headless launch kept the screen recorded at dpr 2")
	}
	kept := drawnConfig(t, exe, preset, camoufox.WithHeadless(true), camoufox.WithScreen(camoufox.Screen{}))
	if *kept.ScreenWidth != 1111 || *kept.ScreenHeight != 777 {
		t.Errorf("screen %dx%d, want the preset's 1111x777", *kept.ScreenWidth, *kept.ScreenHeight)
	}
}
