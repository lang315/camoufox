package camoufox_test

import (
	"math/rand/v2"
	"testing"

	camoufox "github.com/lang315/camoufox/goapi"
)

// #611: a headful launch that names no display is bounded by the host's, as
// Python's get_screen_cons is. The caller's WithDisplay still wins, and a
// headless or virtual-display launch never asks the host.
func TestHeadfulLaunchIsBoundedByTheHostDisplay(t *testing.T) {
	exe := fakeBuild(t, "159.0")
	t.Cleanup(camoufox.SetHostGPU("", "")) // a Windows host would run the fake build to probe its GPU
	t.Cleanup(camoufox.SetHostDisplay(func() *camoufox.Display { return &camoufox.Display{Width: 1366, Height: 768} }))
	// Linux counts a display only where DISPLAY names one.
	headful := []camoufox.Option{camoufox.WithOS("windows"), camoufox.WithEnv("DISPLAY=:0")}
	for i := uint64(0); i < 30; i++ {
		seed := camoufox.WithRand(rand.New(rand.NewPCG(i, 1)))
		c := drawnConfig(t, exe, append(headful, seed)...)
		if *c.ScreenWidth > 1366 || *c.ScreenHeight > 768 || *c.WindowOuterWidth > 1366 || *c.WindowOuterHeight > 768 {
			t.Fatalf("draw %d: screen %dx%d, window %dx%d on a 1366x768 host display", i, *c.ScreenWidth, *c.ScreenHeight, *c.WindowOuterWidth, *c.WindowOuterHeight)
		}
	}
}

func TestWithDisplayOverridesTheHostDisplay(t *testing.T) {
	exe := fakeBuild(t, "159.0")
	t.Cleanup(camoufox.SetHostGPU("", "")) // a Windows host would run the fake build to probe its GPU
	t.Cleanup(camoufox.SetHostDisplay(func() *camoufox.Display { return &camoufox.Display{Width: 800, Height: 600} }))
	wide := false
	for i := uint64(0); i < 30; i++ {
		c := drawnConfig(t, exe, camoufox.WithOS("windows"), camoufox.WithEnv("DISPLAY=:0"),
			camoufox.WithDisplay(camoufox.Display{Width: 3840, Height: 2160}), camoufox.WithRand(rand.New(rand.NewPCG(i, 1))))
		wide = wide || *c.ScreenWidth > 800
	}
	if !wide {
		t.Fatal("no draw was wider than the 800 host display: WithDisplay did not override it")
	}
}

func TestNoHostProbeWithoutAWindowToBound(t *testing.T) {
	exe := fakeBuild(t, "159.0")
	t.Cleanup(camoufox.SetHostGPU("", "")) // a Windows host would run the fake build to probe its GPU
	t.Cleanup(camoufox.SetHostDisplay(func() *camoufox.Display {
		t.Error("the host display was probed for a launch with no window to bound")
		return nil
	}))
	drawnConfig(t, exe, camoufox.WithOS("windows"), camoufox.WithEnv("DISPLAY=:0"), camoufox.WithHeadless(true))
	drawnConfig(t, exe, camoufox.WithOS("windows"), camoufox.WithEnv("DISPLAY=:0"), camoufox.WithVirtualDisplay(":99"))
}
