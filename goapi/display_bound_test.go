package camoufox_test

import (
	"context"
	"math/rand/v2"
	"strings"
	"testing"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/config"
)

var laptop = camoufox.Display{Width: 1366, Height: 768}

// #571: a headful window is bounded by the monitor the caller names, as the
// Python launcher bounds it by the one it measures (clamp_screen_to_display,
// then clamp_window_dimensions). Headless has no window to overflow.
func TestHeadfulScreenFitsTheDisplay(t *testing.T) {
	exe := fakeBuild(t, "159.0")
	larger := 0
	for i := uint64(0); i < 30; i++ {
		seed := func() camoufox.Option { return camoufox.WithRand(rand.New(rand.NewPCG(i, 1))) }
		headful := drawnConfig(t, exe, camoufox.WithOS("windows"), camoufox.WithDisplay(laptop), seed())
		if *headful.ScreenWidth > 1366 || *headful.ScreenHeight > 768 || *headful.WindowOuterWidth > 1366 || *headful.WindowOuterHeight > 768 {
			t.Fatalf("draw %d: screen %dx%d, window %dx%d on a 1366x768 display", i, *headful.ScreenWidth, *headful.ScreenHeight, *headful.WindowOuterWidth, *headful.WindowOuterHeight)
		}
		for _, other := range []*config.Config{
			drawnConfig(t, exe, camoufox.WithOS("windows"), seed()),                                                            // the same draw, no display named
			drawnConfig(t, exe, camoufox.WithOS("windows"), camoufox.WithDisplay(laptop), camoufox.WithHeadless(true), seed()), // headless
		} {
			if *other.ScreenWidth > 1366 {
				larger++
			}
		}
	}
	if larger < 2 {
		t.Fatal("no unbounded draw had a screen wider than 1366: the control cannot tell a bound from none")
	}
}

// macOS's menu bar and Dock leave less height than the screen: the window
// fits between them (#514).
func TestHeadfulWindowFitsTheVisibleHeight(t *testing.T) {
	exe := fakeBuild(t, "159.0")
	mac := camoufox.Display{Width: 1440, Height: 900, VisibleHeight: 790}
	taller := 0
	for i := uint64(0); i < 20; i++ {
		c := drawnConfig(t, exe, camoufox.WithOS("macos"), camoufox.WithDisplay(mac), camoufox.WithRand(rand.New(rand.NewPCG(i, 2))))
		if *c.WindowOuterHeight > 790 {
			t.Fatalf("draw %d: window height %d, more than the 790 visible", i, *c.WindowOuterHeight)
		}
		if u := drawnConfig(t, exe, camoufox.WithOS("macos"), camoufox.WithDisplay(camoufox.Display{Width: 1440, Height: 900}), camoufox.WithRand(rand.New(rand.NewPCG(i, 2)))); *u.WindowOuterHeight > 790 {
			taller++
		}
	}
	if taller == 0 {
		t.Fatal("no draw without a visible height had a window taller than 790: the control cannot tell the bound from none")
	}
}

// A window the caller pinned is theirs, so it is never shrunk; one that does
// not fit fails the launch, as Python raises ValueError.
func TestPinnedWindowThatDoesNotFitFailsTheLaunch(t *testing.T) {
	exe := fakeBuild(t, "159.0")
	// The fit is checked after the rendering plan, which on a macOS host asks
	// the fake build for its GPU.
	t.Cleanup(camoufox.SetHostGPU("", ""))
	// Each window overflows one monitor in width and another in height, and each
	// refusal quotes the pinned size: neither side was shrunk to fit.
	for name, c := range map[string]struct {
		display camoufox.Display
		cfg     *config.Config
		want    string
	}{
		"too wide": {camoufox.Display{Width: 1920, Height: 1080}, &config.Config{WindowOuterWidth: config.Uint32(2000), WindowOuterHeight: config.Uint32(1000)},
			"window.outerWidth 2000 at display scale 1 needs 2000 pixels, but this monitor has 1920"},
		"the wide window on a short monitor": {camoufox.Display{Width: 2560, Height: 900}, &config.Config{WindowOuterWidth: config.Uint32(2000), WindowOuterHeight: config.Uint32(1000)},
			"window.outerHeight 1000 at display scale 1 needs 1000 pixels, but this monitor has 900"},
		"taller than the visible frame": {camoufox.Display{Width: 1440, Height: 900, VisibleHeight: 790}, &config.Config{WindowOuterWidth: config.Uint32(1200), WindowOuterHeight: config.Uint32(850)},
			"window.outerHeight 850 at display scale 1 needs 850 pixels, but this monitor shows 790 between the menu bar and the Dock"},
		"the tall window on a narrow monitor": {camoufox.Display{Width: 1100, Height: 900, VisibleHeight: 790}, &config.Config{WindowOuterWidth: config.Uint32(1200), WindowOuterHeight: config.Uint32(850)},
			"window.outerWidth 1200 at display scale 1 needs 1200 pixels, but this monitor has 1100"},
	} {
		_, err := camoufox.Launch(context.Background(), camoufox.WithExecutablePath(exe), camoufox.WithOS("macos"),
			camoufox.WithDisplay(c.display), camoufox.WithConfig(c.cfg), camoufox.WithRand(rand.New(rand.NewPCG(3, 3))))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Launch error = %v, want %q", name, err, c.want)
		}
	}
	// A caller who sets only the ratio gets the preset's window, unresized, and
	// a launch refused when it does not fit (the browser would otherwise open
	// its own 1280x1040 window, checked by nothing).
	ratio := &config.Config{WindowDevicePixelRatio: config.Float64(2)}
	_, err := camoufox.Launch(context.Background(), camoufox.WithExecutablePath(exe), camoufox.WithOS("windows"),
		camoufox.WithDisplay(camoufox.Display{Width: 800, Height: 600}), camoufox.WithConfig(ratio), camoufox.WithRand(rand.New(rand.NewPCG(4, 4))))
	if err == nil || !strings.Contains(err.Error(), "window.outerWidth ") || !strings.Contains(err.Error(), "this monitor has 800") {
		t.Errorf("ratio only: Launch error = %v; want the preset's window refused by the 800 px monitor", err)
	}

	// The same window fits headless, where there is no monitor to overflow.
	cfg := &config.Config{WindowOuterWidth: config.Uint32(2000), WindowOuterHeight: config.Uint32(1000)}
	_, err = camoufox.Launch(context.Background(), camoufox.WithExecutablePath(exe), camoufox.WithOS("macos"), camoufox.WithHeadless(true),
		camoufox.WithDisplay(camoufox.Display{Width: 1920, Height: 1080}), camoufox.WithConfig(cfg))
	if err != nil && strings.Contains(err.Error(), "this monitor") {
		t.Errorf("headless: Launch error = %v, want no display error", err)
	}
}
