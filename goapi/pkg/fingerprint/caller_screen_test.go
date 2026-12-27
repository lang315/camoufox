package fingerprint

import (
	"math/rand/v2"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// drawnLarge is a machine larger than the caller's screen, its window on a
// second monitor.
func drawnLarge(targetOS string, _ *Screen) (Fingerprint, error) {
	ua := map[string]string{
		"windows": "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:152.0) Gecko/20100101 Firefox/152.0",
		"macos":   "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:152.0) Gecko/20100101 Firefox/152.0",
		"linux":   "Mozilla/5.0 (X11; Linux x86_64; rv:152.0) Gecko/20100101 Firefox/152.0",
	}[targetOS]
	return Fingerprint{
		"navigator": map[string]any{"userAgent": ua},
		"screen": map[string]any{
			"width": 2560.0, "height": 1440.0, "availWidth": 2560.0, "availHeight": 1400.0,
		},
		"window": map[string]any{
			"outerWidth": 2576.0, "outerHeight": 1416.0, "screenX": -8.0, "screenY": -1088.0,
		},
	}, nil
}

func generateOn(t *testing.T, targetOS string, cfg *config.Config, headless bool) {
	t.Helper()
	err := Generate(cfg, Options{OS: targetOS, Headless: headless, Generator: drawnLarge, Rand: rand.New(rand.NewPCG(1, 2))})
	if err != nil {
		t.Fatal(err)
	}
}

// Port of python/tests/test_caller_screen_fit.py: the drawn values fit a
// caller's screen or window, and no value the caller set changes (#881).
func TestDrawnValuesFitACallersScreen(t *testing.T) {
	u := config.Uint32
	cases := []struct {
		name                                    string
		availHeight, outerWidth, innerW, innerH uint32
	}{{name: "screen"}, {name: "avail", availHeight: 700}, {name: "outer", outerWidth: 2000}, {name: "inner", innerW: 1200, innerH: 600}}
	set := func(v uint32) *uint32 {
		if v == 0 {
			return nil
		}
		return u(v)
	}
	for _, targetOS := range []string{"windows", "macos", "linux"} {
		taskbar := launcher.BaselineTaskbarHeight[osKey(targetOS)]
		for _, c := range cases {
			for _, headless := range []bool{true, false} {
				cfg := &config.Config{
					ScreenWidth: u(1280), ScreenHeight: u(800), ScreenAvailHeight: set(c.availHeight),
					WindowOuterWidth: set(c.outerWidth), WindowInnerWidth: set(c.innerW), WindowInnerHeight: set(c.innerH),
				}
				generateOn(t, targetOS, cfg, headless)

				avail := 800 - taskbar
				if c.availHeight != 0 {
					avail = c.availHeight
				}
				width := uint32(1280)
				if c.outerWidth != 0 {
					width = c.outerWidth
				}
				ow, oh := *cfg.WindowOuterWidth, *cfg.WindowOuterHeight
				x, y := *cfg.WindowScreenX, *cfg.WindowScreenY
				if *cfg.ScreenWidth != 1280 || *cfg.ScreenHeight != 800 ||
					*cfg.ScreenAvailWidth != 1280 || *cfg.ScreenAvailHeight != avail ||
					ow != width || oh > avail ||
					x < 0 || x > max(0, 1280-int32(ow)) || y < 0 || y > 800-int32(oh) ||
					(c.innerW != 0 && (*cfg.WindowInnerWidth != c.innerW || *cfg.WindowInnerHeight != c.innerH)) {
					t.Errorf("%s %s headless=%v: screen %dx%d avail %dx%d outer %dx%d at %d,%d",
						targetOS, c.name, headless, *cfg.ScreenWidth, *cfg.ScreenHeight,
						*cfg.ScreenAvailWidth, *cfg.ScreenAvailHeight, ow, oh, x, y)
				}
			}
		}
	}
}

func TestDrawnPositionIsOnTheScreenBesideACallersWindow(t *testing.T) {
	for _, targetOS := range []string{"windows", "macos", "linux"} {
		cfg := &config.Config{WindowOuterWidth: config.Uint32(1600), WindowOuterHeight: config.Uint32(900)}
		generateOn(t, targetOS, cfg, true)

		x, y := *cfg.WindowScreenX, *cfg.WindowScreenY
		avail := 1440 - launcher.BaselineTaskbarHeight[osKey(targetOS)]
		if *cfg.WindowOuterWidth != 1600 || *cfg.WindowOuterHeight != 900 || *cfg.ScreenAvailHeight != avail ||
			x < 0 || x > 2560-1600 || y < 0 || y > 1440-900 {
			t.Errorf("%s: avail height %d outer %dx%d at %d,%d",
				targetOS, *cfg.ScreenAvailHeight, *cfg.WindowOuterWidth, *cfg.WindowOuterHeight, x, y)
		}
	}
}

func TestAWindowAskedForIsKeptBesideACallersScreen(t *testing.T) {
	cfg := &config.Config{ScreenWidth: config.Uint32(1280), ScreenHeight: config.Uint32(800)}
	err := Generate(cfg, Options{OS: "windows", Headless: true, Generator: drawnLarge, Window: &[2]uint32{1600, 900}, Rand: rand.New(rand.NewPCG(1, 2))})
	if err != nil {
		t.Fatal(err)
	}
	if *cfg.WindowOuterWidth != 1600 || *cfg.WindowOuterHeight != 900 {
		t.Errorf("outer %dx%d, want 1600x900", *cfg.WindowOuterWidth, *cfg.WindowOuterHeight)
	}
}

// No launch fails where it did not: a screen shorter than the taskbar, and a
// monitor smaller than the caller's screen.
func TestOddCallerScreensStillGiveAGeometry(t *testing.T) {
	for _, targetOS := range []string{"windows", "macos", "linux"} {
		cfg := &config.Config{ScreenWidth: config.Uint32(800), ScreenHeight: config.Uint32(40)}
		generateOn(t, targetOS, cfg, true)
		if h := *cfg.ScreenAvailHeight; h < 1 || h > 40 {
			t.Errorf("%s: avail height %d of a 40 px screen", targetOS, h)
		}
	}
	cfg := &config.Config{ScreenWidth: config.Uint32(1920), ScreenHeight: config.Uint32(1080)}
	small := &Display{MaxWidth: 1280, MaxHeight: 720, WindowWidth: 1280, WindowHeight: 720, Measured: true}
	err := Generate(cfg, Options{OS: "windows", Generator: drawnLarge, Rand: rand.New(rand.NewPCG(1, 2)),
		Display: func(*float64) *Display { return small }})
	if err != nil {
		t.Fatal(err)
	}
	// The screen stays the caller's; the drawn window is fitted to it, not to
	// the monitor, which refuses it at launch as before (#671).
	if *cfg.ScreenWidth != 1920 || *cfg.WindowOuterWidth != 1920 || *cfg.WindowOuterHeight != 1032 {
		t.Errorf("screen %d outer %dx%d", *cfg.ScreenWidth, *cfg.WindowOuterWidth, *cfg.WindowOuterHeight)
	}
}
