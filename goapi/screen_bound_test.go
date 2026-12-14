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
// as Python's screen=Screen(...), on both axes when both are bounded (#677).
func TestScreenBoundsTheDraw(t *testing.T) {
	exe := fakeBuild(t, "159.0")
	for name, c := range map[string]struct {
		bound  camoufox.Screen
		inside func(width, height uint32) bool
	}{
		"min width":  {camoufox.Screen{MinWidth: 2560}, func(w, _ uint32) bool { return w >= 2560 }},
		"max height": {camoufox.Screen{MaxHeight: 800}, func(_, h uint32) bool { return h <= 800 }},
		"both maximums": {camoufox.Screen{MaxWidth: 1366, MaxHeight: 1080},
			func(w, h uint32) bool { return w <= 1366 && h <= 1080 }},
		"both minimums": {camoufox.Screen{MinWidth: 1920, MinHeight: 900},
			func(w, h uint32) bool { return w >= 1920 && h >= 900 }},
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

// #677: a bound no recorded screen of the OS fits is dropped whole. A headful
// launch then shrinks the screen to the display.
func TestAScreenBoundNothingFitsIsDropped(t *testing.T) {
	exe := fakeBuild(t, "159.0")
	t.Cleanup(camoufox.SetHostGPU("", ""))
	// The gate pins an OS and the runner has its own core count; neither is this test's subject.
	t.Cleanup(camoufox.SetDefaultOS(""))
	for _, cores := range []int{4, 10} {
		t.Cleanup(camoufox.SetHostCPUCount(func() int { return cores }))
		droppedBoundLaunches(t, exe)
	}
}

func droppedBoundLaunches(t *testing.T, exe string) {
	t.Helper()
	for _, c := range []struct {
		os            string
		width, height uint32
	}{{"macos", 1366, 768}, {"macos", 1280, 720}, {"windows", 1024, 768}, {"linux", 1024, 768}} {
		for i := uint64(0); i < 10; i++ {
			options := func(more ...camoufox.Option) []camoufox.Option {
				return append([]camoufox.Option{camoufox.WithOS(c.os), camoufox.WithCanvasPlaceholder(true),
					camoufox.WithRand(rand.New(rand.NewPCG(i, 677)))}, more...)
			}
			bounded := drawnConfig(t, exe, options(camoufox.WithHeadless(true), camoufox.WithScreen(camoufox.Screen{MaxWidth: c.width, MaxHeight: c.height}))...)
			free := drawnConfig(t, exe, options(camoufox.WithHeadless(true))...)
			if *bounded.ScreenWidth != *free.ScreenWidth || *bounded.ScreenHeight != *free.ScreenHeight {
				t.Fatalf("%s %dx%d, draw %d: screen %dx%d, unbounded %dx%d", c.os, c.width, c.height, i,
					*bounded.ScreenWidth, *bounded.ScreenHeight, *free.ScreenWidth, *free.ScreenHeight)
			}
			for _, cpu := range []fingerprint.CPU{{}, {Arch: "x86"}} {
				if cpu.Arch != "" && c.os != "macos" {
					continue
				}
				more := []camoufox.Option{camoufox.WithDisplay(camoufox.Display{Width: c.width, Height: c.height})}
				if cpu.Arch != "" {
					more = append(more, camoufox.WithCPU(cpu))
				}
				headful := drawnConfig(t, exe, options(more...)...)
				if *headful.ScreenWidth > c.width || *headful.ScreenHeight > c.height {
					t.Fatalf("%s %dx%d, draw %d: screen %dx%d", c.os, c.width, c.height, i, *headful.ScreenWidth, *headful.ScreenHeight)
				}
				violations, err := fingerprint.ValidateCoherence(headful, c.os)
				if err != nil || len(violations) != 0 {
					t.Errorf("%s %dx%d, draw %d, cpu %v: %v %v", c.os, c.width, c.height, i, cpu, violations, err)
				}
			}
		}
	}
}

// #677: a Windows screen fits this bound, so the sampler accepts it beside two
// other OSes and then has nothing to sample for either.
func TestAScreenBoundNoneOfSeveralOSesFitsIsDropped(t *testing.T) {
	exe := fakeBuild(t, "159.0")
	t.Cleanup(camoufox.SetHostGPU("", ""))
	// The gate pins an OS (CAMOUFOX_TEST_OS, #345); this launch names several.
	t.Cleanup(camoufox.SetDefaultOS(""))
	for i := uint64(0); i < 10; i++ {
		for _, cpu := range []fingerprint.CPU{{}, {Arch: "x86"}} {
			draw := func(more ...camoufox.Option) *config.Config {
				opts := []camoufox.Option{camoufox.WithOS("macos", "linux"), camoufox.WithCanvasPlaceholder(true),
					camoufox.WithHeadless(true), camoufox.WithRand(rand.New(rand.NewPCG(i, 677)))}
				if cpu.Arch != "" {
					opts = append(opts, camoufox.WithCPU(cpu))
				}
				return drawnConfig(t, exe, append(opts, more...)...)
			}
			bounded := draw(camoufox.WithScreen(camoufox.Screen{MaxWidth: 1152, MaxHeight: 864}))
			free := draw()
			if *bounded.ScreenWidth != *free.ScreenWidth || *bounded.ScreenHeight != *free.ScreenHeight {
				t.Fatalf("draw %d, cpu %v: screen %dx%d, unbounded %dx%d", i, cpu,
					*bounded.ScreenWidth, *bounded.ScreenHeight, *free.ScreenWidth, *free.ScreenHeight)
			}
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
