package camoufox_test

import (
	"math/rand/v2"
	"testing"

	camoufox "github.com/lang315/camoufox/goapi"
)

// #618: WithWindow fixes the outer window of a drawn identity, centred on its
// screen, as Python's window=(w, h). The control draws the same seeds without
// it: they claim the available screen, so the window size is what the option made.
func TestWithWindowFixesTheOuterWindow(t *testing.T) {
	exe := fakeBuild(t, "159.0")
	const w, h = 1000, 600
	pinned, fitted := 0, 0
	for i := range uint64(30) {
		seed := func() camoufox.Option { return camoufox.WithRand(rand.New(rand.NewPCG(i, 618))) }
		got := drawnConfig(t, exe, camoufox.WithOS("windows"), camoufox.WithHeadless(true), camoufox.WithWindow(w, h), seed())
		control := drawnConfig(t, exe, camoufox.WithOS("windows"), camoufox.WithHeadless(true), seed())
		if *control.WindowOuterWidth == w && *control.WindowOuterHeight == h {
			t.Fatalf("draw %d: the control already claims %dx%d, so it cannot tell the option from none", i, w, h)
		}
		if *got.ScreenWidth != *control.ScreenWidth || *got.ScreenHeight != *control.ScreenHeight {
			t.Fatalf("draw %d: the window moved the screen from %dx%d to %dx%d", i, *control.ScreenWidth, *control.ScreenHeight, *got.ScreenWidth, *got.ScreenHeight)
		}
		sw, sh := *got.ScreenWidth, *got.ScreenHeight
		ow, oh := *got.WindowOuterWidth, *got.WindowOuterHeight
		if ow == w && oh == h {
			pinned++
		} else if ow > *got.ScreenAvailWidth || oh > *got.ScreenAvailHeight {
			t.Fatalf("draw %d: window %dx%d past the available screen %dx%d", i, ow, oh, *got.ScreenAvailWidth, *got.ScreenAvailHeight)
		} else {
			fitted++ // a screen smaller than the window shrinks it, as Python's clamp does
		}
		if x, y := *got.WindowScreenX, *got.WindowScreenY; x < 0 || y < 0 || uint32(x)+ow > sw || uint32(y)+oh > sh {
			t.Errorf("draw %d: window %dx%d at (%d,%d) outside the screen %dx%d", i, ow, oh, x, y, sw, sh)
		}
	}
	if pinned == 0 {
		t.Fatalf("no draw of 30 kept the %dx%d window (%d shrunk to fit its screen)", w, h, fitted)
	}
}
