package camoufox

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// monitorPlan plans a headful launch of a drawn identity, with this screen and
// window, on a Linux host: the only one that reports the monitor at the window's
// scale.
func monitorPlan(t *testing.T, macos bool, screen [2]int, window map[string]any, opts ...Option) *config.Config {
	t.Helper()
	return hostPlan(t, "linux", macos, screen, window, opts...).cfg
}

// hostPlan is monitorPlan on any host.
func hostPlan(t *testing.T, host string, macos bool, screen [2]int, window map[string]any, opts ...Option) *launchPlan {
	t.Helper()
	exe := plannedLinuxBuild(t)
	osName, ua, platform := "windows", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:150.0) Gecko/20100101 Firefox/150.0", "Win32"
	if macos {
		osName, ua, platform = "macos", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:150.0) Gecko/20100101 Firefox/150.0", "MacIntel"
	}
	fp := fingerprint.Fingerprint{
		"navigator": map[string]any{"userAgent": ua, "platform": platform, "hardwareConcurrency": float64(8)},
		"screen":    map[string]any{"width": float64(screen[0]), "height": float64(screen[1])},
		"window":    window,
	}
	lc := newLaunchConfig(append([]Option{WithExecutablePath(exe), WithFirefoxVersion("159"), WithOS(osName),
		WithEnv("DISPLAY=:0"), WithFingerprint(fp), WithHeadless(false), WithIKnowWhatImDoing()}, opts...)...)
	t.Cleanup(SetHostGPU("", ""))
	plan, err := planLaunch(context.Background(), lc, host, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func outerWindow(width, height, ratio, x int) map[string]any {
	return map[string]any{"outerWidth": float64(width), "outerHeight": float64(height),
		"devicePixelRatio": float64(ratio), "screenX": float64(x), "screenY": float64(0)}
}

// #699, #700, #706: the claimed screen shrinks to the monitor only when the
// result is a size a desktop has; otherwise only the window is fitted.
func TestClaimedScreenOnAMonitorSmallerThanIt(t *testing.T) {
	monitor := func(w, h uint32) Option { return WithDisplay(Display{Width: w, Height: h}) }
	pref := func(v string) Option { return WithFirefoxUserPref("layout.css.devPixelsPerPx", v) }
	zoomed := outerWindow(1600, 900, 1, 0)
	zoomed["devicePixelRatio"] = 2.2 // a 110% zoom on a 2x panel: 1745x982 is 1920x1080
	for _, tc := range []struct {
		name      string
		macos     bool
		screen    [2]int
		window    map[string]any
		opts      []Option
		want      [2]uint32
		cssWidth  uint32
		cssHeight uint32
		wantOuter uint32
		wantX     int32
	}{
		{"portrait monitor", false, [2]int{1920, 1080}, outerWindow(1900, 1000, 1, 15),
			[]Option{monitor(1080, 1920)}, [2]uint32{1920, 1080}, 1080, 1920, 1080, 0},
		{"position kept on the monitor", false, [2]int{1920, 1080}, outerWindow(1000, 900, 1, 500),
			[]Option{monitor(1080, 1920)}, [2]uint32{1920, 1080}, 1080, 1920, 1000, 80},
		{"ratio 2", true, [2]int{1745, 982}, zoomed,
			[]Option{monitor(1920, 1080)}, [2]uint32{1920, 1080}, 960, 540, 960, 0},
		{"page scale 2", false, [2]int{2560, 1440}, outerWindow(1900, 1000, 1, 0),
			[]Option{monitor(1920, 1080), pref("2")}, [2]uint32{2560, 1440}, 960, 540, 960, 0},
		{"page scale 1.25", false, [2]int{1920, 1080}, outerWindow(1900, 1000, 1, 0),
			[]Option{monitor(1920, 1080), pref("1.25")}, [2]uint32{1536, 864}, 1536, 864, 1536, 0},
		{"narrower than 1024", false, [2]int{1920, 1080}, outerWindow(1900, 1000, 1, 0),
			[]Option{monitor(1023, 1000)}, [2]uint32{1920, 1080}, 1023, 1000, 1023, 0},
		{"square", false, [2]int{1920, 1080}, outerWindow(1900, 1000, 1, 0),
			[]Option{monitor(1080, 1080)}, [2]uint32{1920, 1080}, 1080, 1080, 1080, 0},
		{"just landscape", false, [2]int{1920, 1080}, outerWindow(1900, 1000, 1, 0),
			[]Option{monitor(1024, 1023)}, [2]uint32{1024, 1023}, 1024, 1023, 1024, 0},
		{"the caller's screen bound", false, [2]int{1920, 1080}, outerWindow(1900, 1000, 1, 0),
			[]Option{monitor(1080, 1920), WithScreen(Screen{MaxWidth: 1080, MaxHeight: 1920})}, [2]uint32{1080, 1080}, 1080, 1920, 1080, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := monitorPlan(t, tc.macos, tc.screen, tc.window, tc.opts...)
			if got := [2]uint32{*cfg.ScreenWidth, *cfg.ScreenHeight}; got != tc.want {
				t.Errorf("screen %v, want %v", got, tc.want)
			}
			w, h := *cfg.WindowOuterWidth, *cfg.WindowOuterHeight
			if w != tc.wantOuter || h > tc.cssHeight || h > *cfg.ScreenAvailHeight {
				t.Errorf("window %dx%d, want width %d inside %dx%d", w, h, tc.wantOuter, tc.cssWidth, tc.cssHeight)
			}
			if x := *cfg.WindowScreenX; x != tc.wantX || *cfg.WindowScreenY < 0 || uint32(*cfg.WindowScreenY)+h > tc.cssHeight {
				t.Errorf("window at %d,%d, want x %d and on the monitor", x, *cfg.WindowScreenY, tc.wantX)
			}
		})
	}
}

// #703's rounding, for the window the monitor bounds: a filled or drawn window
// never fails the launch at a fractional page scale.
func TestClaimedScreenWindowFitsAtAFractionalScale(t *testing.T) {
	for _, tc := range []struct {
		pref          string
		width, height uint32
	}{
		// 2.06897 renders at 60/29, and int(1740 / (60/29)) * (60/29) passes 1740
		{"2.06897", 1740, 1080},
		{"1.09091", 1080, 1920}, {"1.09091", 1366, 768}, {"1.09091", 3840, 2160},
		{"1.66667", 1080, 1920}, {"1.66667", 1366, 768}, {"1.66667", 3840, 2160},
		{"2.66667", 1080, 1920}, {"2.66667", 1366, 768}, {"2.66667", 3840, 2160},
	} {
		t.Run(fmt.Sprintf("%s on %dx%d", tc.pref, tc.width, tc.height), func(t *testing.T) {
			// monitorPlan fails on a launch checkWindowFits refuses
			monitorPlan(t, false, [2]int{3840, 2160}, outerWindow(3840, 2112, 1, 0),
				WithDisplay(Display{Width: tc.width, Height: tc.height}),
				WithFirefoxUserPref("layout.css.devPixelsPerPx", tc.pref))
		})
	}
}

// Each seed claims on a portrait monitor the screen it claims with no monitor:
// the monitor bounds neither the draw nor the screen.
func TestClaimedScreenDrawOnAPortraitMonitor(t *testing.T) {
	exe := plannedLinuxBuild(t)
	defer SetHostGPU("", "")()
	for _, osName := range []string{"windows", "macos", "linux"} {
		for seed := range uint64(20) {
			var claimed [3][2]uint32
			// Nothing recorded fits 1080 wide; a bound of 1440 wide would be kept
			for i, opts := range [][]Option{
				{WithEnv("PATH=/usr/bin")},
				{WithEnv("DISPLAY=:0"), WithDisplay(Display{Width: 1080, Height: 1920})},
				{WithEnv("DISPLAY=:0"), WithDisplay(Display{Width: 1440, Height: 2560})},
			} {
				lc := newLaunchConfig(append([]Option{WithExecutablePath(exe), WithFirefoxVersion("159"), WithOS(osName),
					WithHeadless(false), WithIKnowWhatImDoing(), WithRand(rand.New(rand.NewPCG(seed, seed)))}, opts...)...)
				plan, err := planLaunch(context.Background(), lc, "linux", io.Discard)
				if err != nil {
					t.Fatal(err)
				}
				claimed[i] = [2]uint32{*plan.cfg.ScreenWidth, *plan.cfg.ScreenHeight}
			}
			if claimed[1] != claimed[0] || claimed[2] != claimed[0] {
				t.Errorf("%s seed %d: screen %v and %v on portrait monitors, %v with none", osName, seed, claimed[1], claimed[2], claimed[0])
			}
		}
	}
}

func TestClaimedScreenOnAPortraitOrSquareMonitor(t *testing.T) {
	// Each screen is wider than its monitor and short enough to stay landscape when cut
	for _, tc := range []struct{ monitor, drawn [2]uint32 }{
		{[2]uint32{1080, 1920}, [2]uint32{1366, 768}},
		{[2]uint32{1440, 2560}, [2]uint32{1920, 1080}},
		{[2]uint32{1200, 1200}, [2]uint32{1366, 768}},
	} {
		t.Run(fmt.Sprintf("%dx%d", tc.monitor[0], tc.monitor[1]), func(t *testing.T) {
			cfg := monitorPlan(t, false, [2]int{int(tc.drawn[0]), int(tc.drawn[1])}, outerWindow(1300, 700, 1, 0),
				WithDisplay(Display{Width: tc.monitor[0], Height: tc.monitor[1]}))
			if got := [2]uint32{*cfg.ScreenWidth, *cfg.ScreenHeight}; got != tc.drawn {
				t.Errorf("screen %v, want %v", got, tc.drawn)
			}
		})
	}
}

// macOS's visible frame (#514) still bounds the window under a kept screen.
func TestClaimedScreenKeptAboveTheDock(t *testing.T) {
	cfg := monitorPlan(t, true, [2]int{1920, 1080}, outerWindow(1700, 1000, 1, 0),
		WithDisplay(Display{Width: 1000, Height: 900, VisibleHeight: 600}))
	if got := [4]uint32{*cfg.ScreenWidth, *cfg.ScreenHeight, *cfg.WindowOuterWidth, *cfg.WindowOuterHeight}; got != [4]uint32{1920, 1080, 1000, 600} {
		t.Errorf("screen and window %v, want [1920 1080 1000 600]", got)
	}
}

func TestClaimedScreenOnAMonitorShorterThanTheTaskbar(t *testing.T) {
	cfg := monitorPlan(t, false, [2]int{1920, 1080}, outerWindow(1300, 700, 1, 0),
		WithDisplay(Display{Width: 1000, Height: 40}))
	if h := *cfg.WindowOuterHeight; h != 40 {
		t.Errorf("window height %d, want 40", h)
	}
}

// plannedLinuxBuild is a build a Linux host's plan reads: its fontconfig and fonts.
func plannedLinuxBuild(t *testing.T) string {
	t.Helper()
	bundle, _ := fakeBundle(t)
	exe := filepath.Join(filepath.Dir(bundle), filepath.Base(plannedBuild(t)))
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

// #725: coherence moved the ratio to a display mode after the window was fitted,
// and the fit check refused the window it had grown.
func TestAPrefNoDisplayModeOffersLeavesTheRatioToTheBrowser(t *testing.T) {
	for _, tc := range []struct {
		host          string
		macos         bool
		drawn         float64
		screen        [2]int
		pref          string
		width, height uint32
		filled        bool
	}{
		{"linux", false, 1.09091, [2]int{1760, 990}, "1.09091", 1920, 1080, false},
		{"linux", false, 1.09091, [2]int{1760, 990}, "2.66667", 1920, 1080, false},
		{"linux", true, 2.2, [2]int{1745, 982}, "2.66667", 1920, 1080, false},
		{"linux", true, 2.2, [2]int{1745, 982}, "1.25", 1920, 1080, false},
		{"linux", false, 1.09091, [2]int{1760, 990}, "1.09091", 1080, 1920, false},
		// No outer size recorded: the launcher fills the window
		{"linux", false, 1.09091, [2]int{1760, 990}, "1.09091", 1920, 1080, true},
		// Windows and macOS report the monitor already scaled
		{"windows", false, 1.09091, [2]int{1760, 990}, "1.09091", 1366, 768, false},
		{"macos", true, 2.2, [2]int{1745, 982}, "2.66667", 1366, 768, false},
	} {
		t.Run(fmt.Sprintf("%s host macos=%t at %s on %dx%d filled=%t", tc.host, tc.macos, tc.pref, tc.width, tc.height, tc.filled), func(t *testing.T) {
			window := outerWindow(tc.screen[0], tc.screen[1]-48, 1, 0)
			window["devicePixelRatio"] = tc.drawn
			if tc.filled {
				delete(window, "outerWidth")
				delete(window, "outerHeight")
			}
			plan := hostPlan(t, tc.host, tc.macos, tc.screen, window,
				WithDisplay(Display{Width: tc.width, Height: tc.height}),
				WithFirefoxUserPref("layout.css.devPixelsPerPx", tc.pref))
			cfg := plan.cfg
			if r := cfg.WindowDevicePixelRatio; r != nil {
				t.Errorf("window.devicePixelRatio %v, want none", *r)
			}
			if got := plan.prefs["layout.css.devPixelsPerPx"]; got != tc.pref {
				t.Errorf("layout.css.devPixelsPerPx %v, want %v", got, tc.pref)
			}
			scale := 1.0
			if tc.host == "linux" {
				scale = map[string]float64{"1.09091": 60.0 / 55, "2.66667": 60.0 / 22, "1.25": 1.25}[tc.pref]
			}
			x, y := *cfg.WindowScreenX, *cfg.WindowScreenY
			if x < 0 || y < 0 || float64(uint32(x)+*cfg.WindowOuterWidth)*scale > float64(tc.width) ||
				float64(uint32(y)+*cfg.WindowOuterHeight)*scale > float64(tc.height) {
				t.Errorf("window %dx%d at %d,%d leaves the %dx%d monitor at %g",
					*cfg.WindowOuterWidth, *cfg.WindowOuterHeight, x, y, tc.width, tc.height, scale)
			}
		})
	}
}

func TestAPrefNoDisplayModeOffersLeavesTheRatioToTheBrowserHeadless(t *testing.T) {
	window := outerWindow(1760, 942, 1, 0)
	window["devicePixelRatio"] = 1.09091
	cfg := hostPlan(t, "linux", false, [2]int{1760, 990}, window, WithHeadless(true),
		WithFirefoxUserPref("layout.css.devPixelsPerPx", "1.09091")).cfg
	if r := cfg.WindowDevicePixelRatio; r != nil {
		t.Errorf("window.devicePixelRatio %v, want none", *r)
	}
	if got := [2]uint32{*cfg.ScreenWidth, *cfg.ScreenHeight}; got != [2]uint32{1760, 990} {
		t.Errorf("screen %v, want [1760 990]", got)
	}
}

// #762: Windows at 175% renders at 60/34, not 1.75, so a drawn ratio that renders there is
// claimed at 60/34 and the screen is what the browser renders.
func TestAWindowsRatioIsClaimedAtTheScaleTheBrowserRendersAt(t *testing.T) {
	for _, tc := range []struct {
		name   string
		macos  bool
		drawn  float64
		screen [2]int
		want   [2]uint32
		ratio  float64
	}{
		{"60/34", false, 60.0 / 34, [2]int{2176, 1224}, [2]uint32{2176, 1224}, 60.0 / 34},
		{"a preset's 15 digits", false, 1.76470588235294, [2]int{2176, 1224}, [2]uint32{2176, 1224}, 60.0 / 34},
		{"the nominal 1.75", false, 1.75, [2]int{2194, 1234}, [2]uint32{2176, 1224}, 60.0 / 34},
		{"60/35, a zoom", false, 60.0 / 35, [2]int{2240, 1260}, [2]uint32{2176, 1224}, 60.0 / 34},
		{"a macOS zoom", true, 2.4, [2]int{1200, 750}, [2]uint32{1440, 900}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			window := outerWindow(tc.screen[0], tc.screen[1]-48, 1, 0)
			window["devicePixelRatio"] = tc.drawn
			cfg := hostPlan(t, "linux", tc.macos, tc.screen, window, WithHeadless(true)).cfg
			// an exact 60/34 is no repair: the config leaves the ratio to the browser
			if r := cfg.WindowDevicePixelRatio; r != nil && *r != tc.ratio {
				t.Errorf("window.devicePixelRatio %v, want %v", *r, tc.ratio)
			}
			if got := [2]uint32{*cfg.ScreenWidth, *cfg.ScreenHeight}; got != tc.want {
				t.Errorf("screen %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAPrefThatIsADisplayModeIsClaimed(t *testing.T) {
	for _, tc := range []struct {
		macos  bool
		drawn  float64
		screen [2]int
		pref   string
		want   float64
	}{
		{false, 1.09091, [2]int{1760, 990}, "1.25", 1.25},
		{true, 2.2, [2]int{1745, 982}, "2", 2},
	} {
		window := outerWindow(tc.screen[0], tc.screen[1]-48, 1, 0)
		window["devicePixelRatio"] = tc.drawn
		cfg := monitorPlan(t, tc.macos, tc.screen, window, WithDisplay(Display{Width: 1920, Height: 1080}),
			WithFirefoxUserPref("layout.css.devPixelsPerPx", tc.pref))
		if r := cfg.WindowDevicePixelRatio; r == nil || *r != tc.want {
			t.Errorf("pref %s: window.devicePixelRatio %v, want %v", tc.pref, r, tc.want)
		}
	}
}

// #749: Gecko rounds 60 app units per CSS pixel / the pref to a whole number, in
// float32, so 2.66667 renders at 60/22 and 4.8 at 60/12.
func TestTheScreenIsCutAtTheScaleGeckoRoundsThePrefTo(t *testing.T) {
	for _, tc := range []struct {
		pref     string
		headless bool
		drawn    float64
		screen   [2]int
		monitor  Display
		want     [2]uint32
	}{
		{"2.66667", false, 1, [2]int{3840, 2160}, Display{Width: 3840, Height: 2160}, [2]uint32{1408, 792}},
		{"4.8", false, 1, [2]int{3840, 2160}, Display{Width: 7680, Height: 4320}, [2]uint32{1536, 864}},
		// A drawn zoom moves to the rendered scale: 3520 x 1.09091 device pixels at 60/22
		{"2.66667", true, 1.09091, [2]int{3520, 1980}, Display{}, [2]uint32{1408, 792}},
	} {
		window := outerWindow(tc.screen[0], tc.screen[1]-48, 1, 0)
		window["devicePixelRatio"] = tc.drawn
		opts := []Option{WithFirefoxUserPref("layout.css.devPixelsPerPx", tc.pref), WithHeadless(tc.headless)}
		if !tc.headless {
			opts = append(opts, WithDisplay(tc.monitor))
		}
		cfg := monitorPlan(t, false, tc.screen, window, opts...)
		if got := [2]uint32{*cfg.ScreenWidth, *cfg.ScreenHeight}; got != tc.want {
			t.Errorf("pref %s headless=%t: screen %v, want %v", tc.pref, tc.headless, got, tc.want)
		}
	}
}

// #750: Firefox reads <= 0 and an empty value as the system's scale, so it is no
// pref. A value it cannot take as a scale, or that is not a string (camoufox.cfg
// quits on a number for a float pref), is refused by name.
func TestAScalePrefIsAPositiveStringOrNone(t *testing.T) {
	const pref = "layout.css.devPixelsPerPx"
	type named string
	exe := plannedLinuxBuild(t)
	defer SetHostGPU("", "")()
	plan := func(value any) (*launchPlan, error) {
		window := outerWindow(1760, 942, 1, 0)
		window["devicePixelRatio"] = 1.09091
		fp := fingerprint.Fingerprint{
			"navigator": map[string]any{
				"userAgent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:150.0) Gecko/20100101 Firefox/150.0",
				"platform":  "Win32", "hardwareConcurrency": float64(8),
			},
			"screen": map[string]any{"width": float64(1760), "height": float64(990)},
			"window": window,
		}
		return planLaunch(context.Background(), newLaunchConfig(WithExecutablePath(exe), WithFirefoxVersion("159"),
			WithOS("windows"), WithEnv("DISPLAY=:0"), WithFingerprint(fp), WithHeadless(false),
			WithDisplay(Display{Width: 1920, Height: 1080}), WithIKnowWhatImDoing(),
			WithFirefoxUserPref(pref, value)), "linux", io.Discard)
	}
	for _, value := range []any{"-1", "0", "", "-0.5"} {
		p, err := plan(value)
		if err != nil {
			t.Errorf("%q: %v", value, err)
			continue
		}
		if r := p.cfg.WindowDevicePixelRatio; r == nil || *r != 1 || p.prefs[pref] != "1" {
			t.Errorf("%q: window.devicePixelRatio %v, pref %v, want 1 and \"1\"", value, r, p.prefs[pref])
		}
	}
	for _, value := range []any{"abc", "nan", "inf", "-inf", "1e39", "1e-40", "1e-50", "1e-400", " 2", "1_0", "0x2", 2, 2.0, float32(1.5), true, nil} {
		if _, err := plan(value); err == nil || !strings.Contains(err.Error(), pref) {
			t.Errorf("%#v: error %v, want one naming the pref", value, err)
		}
	}
	// A named string type reaches the browser as a string
	p, err := plan(named("1.25"))
	if err != nil {
		t.Fatal(err)
	}
	if r := p.cfg.WindowDevicePixelRatio; r == nil || *r != 1.25 {
		t.Errorf("named string: window.devicePixelRatio %v, want 1.25", r)
	}
}
