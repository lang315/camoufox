package camoufox_test

import (
	"math/rand/v2"
	"testing"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/config"
)

// #618: a drawn window lies inside its own screen, as Python's
// clamp_window_position leaves it.
func TestDrawnWindowStaysOnItsScreen(t *testing.T) {
	exe := fakeBuild(t, "159.0")
	for i := range uint64(30) {
		assertWindowOnScreen(t, drawnConfig(t, exe, camoufox.WithOS("windows"), camoufox.WithHeadless(true),
			camoufox.WithRand(rand.New(rand.NewPCG(i, 618)))))
	}
}

func assertWindowOnScreen(t *testing.T, cfg *config.Config) {
	t.Helper()
	x, y := int64(*cfg.WindowScreenX), int64(*cfg.WindowScreenY)
	if x < 0 || y < 0 || x+int64(*cfg.WindowOuterWidth) > int64(*cfg.ScreenWidth) || y+int64(*cfg.WindowOuterHeight) > int64(*cfg.ScreenHeight) {
		t.Errorf("window %dx%d at (%d,%d) outside the screen %dx%d", *cfg.WindowOuterWidth, *cfg.WindowOuterHeight, x, y, *cfg.ScreenWidth, *cfg.ScreenHeight)
	}
}
