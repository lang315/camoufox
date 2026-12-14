package camoufox_test

import (
	"math/rand/v2"
	"testing"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #677: a screen bound holds on both axes, as fpgen keeps one condition per
// node and the height's replaced the width's.
func TestAScreenBoundHoldsOnBothAxes(t *testing.T) {
	exe := fakeBuild(t, "159.0")
	for name, b := range map[string]camoufox.Screen{
		"maximums": {MaxWidth: 1366, MaxHeight: 1080},
		"minimums": {MinWidth: 1920, MinHeight: 900},
	} {
		for i := uint64(0); i < 20; i++ {
			c := drawnConfig(t, exe, camoufox.WithOS("windows"), camoufox.WithScreen(b), camoufox.WithHeadless(true),
				camoufox.WithRand(rand.New(rand.NewPCG(i, 677))))
			w, h := *c.ScreenWidth, *c.ScreenHeight
			if w < b.MinWidth || h < b.MinHeight || b.MaxWidth != 0 && (w > b.MaxWidth || h > b.MaxHeight) {
				t.Fatalf("%s, draw %d: screen %dx%d", name, i, w, h)
			}
		}
	}
}

// #677: a bound no recorded screen of the OS fits is dropped whole. A headful
// launch then shrinks the screen to the display.
func TestAScreenBoundNothingFitsIsDropped(t *testing.T) {
	exe := fakeBuild(t, "159.0")
	t.Cleanup(camoufox.SetHostGPU("", ""))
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
