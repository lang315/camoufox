package camoufox_test

import (
	"context"
	"math/rand/v2"
	"strings"
	"testing"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/config"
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
		ow, oh := *got.WindowOuterWidth, *got.WindowOuterHeight
		if ow == w && oh == h {
			pinned++
		} else if ow > *got.ScreenAvailWidth || oh > *got.ScreenAvailHeight {
			t.Fatalf("draw %d: window %dx%d past the available screen %dx%d", i, ow, oh, *got.ScreenAvailWidth, *got.ScreenAvailHeight)
		} else {
			fitted++ // a screen smaller than the window shrinks it, as Python's clamp does
		}
		assertWindowOnScreen(t, got)
	}
	if pinned == 0 {
		t.Fatalf("no draw of 30 kept the %dx%d window (%d shrunk to fit its screen)", w, h, fitted)
	}
}

// The monitor shrinks a window it cannot hold, as utils.py's clamps do; a
// caller's screen.* key turns them off, and the launch then fails.
func TestWithWindowOnASmallMonitor(t *testing.T) {
	exe := fakeBuild(t, "159.0")
	t.Cleanup(camoufox.SetHostGPU("", ""))
	mac := camoufox.Display{Width: 1440, Height: 900, VisibleHeight: 790}
	opts := []camoufox.Option{camoufox.WithOS("windows"), camoufox.WithDisplay(mac), camoufox.WithWindow(3000, 2000),
		camoufox.WithRand(rand.New(rand.NewPCG(1, 618)))}
	got := drawnConfig(t, exe, opts...)
	if *got.WindowOuterWidth > 1440 || *got.WindowOuterHeight > 790 {
		t.Errorf("window %dx%d, want it inside the monitor's 1440 and 790 visible", *got.WindowOuterWidth, *got.WindowOuterHeight)
	}
	assertWindowOnScreen(t, got)
	_, err := camoufox.Launch(context.Background(), append(opts, camoufox.WithExecutablePath(exe),
		camoufox.WithConfig(&config.Config{ScreenWidth: config.Uint32(1440)}))...)
	if want := "window.outerWidth 3000 at display scale"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Launch error = %v, want %q", err, want)
	}
}
