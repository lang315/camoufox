package camoufox

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #792: the launch never claims an available area outside the screen, or a
// screen no Mac reports. The port of python/tests/test_launch_geometry.py's
// TestScreensNoMachineHas.
func geometryPlan(t *testing.T, macos bool, screen map[string]any, opts ...Option) (*config.Config, string) {
	t.Helper()
	osName, ua, platform := "windows", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:159.0) Gecko/20100101 Firefox/159.0", "Win32"
	if macos {
		osName, ua, platform = "macos", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:159.0) Gecko/20100101 Firefox/159.0", "MacIntel"
	}
	fp := fingerprint.Fingerprint{
		"navigator": map[string]any{"userAgent": ua, "platform": platform, "hardwareConcurrency": float64(8)},
		"screen":    screen,
		"window":    map[string]any{"outerWidth": float64(1000), "outerHeight": float64(600)},
	}
	lc := newLaunchConfig(append([]Option{WithExecutablePath(plannedLinuxBuild(t)), WithFirefoxVersion("159"), WithOS(osName),
		WithEnv("DISPLAY=:0"), WithFingerprint(fp), WithHeadless(false), WithDisplay(Display{Width: 2560, Height: 1440}),
		WithIKnowWhatImDoing()}, opts...)...)
	t.Cleanup(SetHostGPU("", ""))
	var warned bytes.Buffer
	plan, err := planLaunch(context.Background(), lc, "linux", &warned)
	if err != nil {
		t.Fatal(err)
	}
	return plan.cfg, warned.String()
}

func drawnScreen(width, height, left, top int) map[string]any {
	return map[string]any{"width": float64(width), "height": float64(height),
		"availWidth": float64(width), "availHeight": float64(height - 40),
		"availLeft": float64(left), "availTop": float64(top)}
}

func pixels(v *uint32) uint32 {
	if v == nil {
		return 0
	}
	return *v
}

func TestADrawnAvailableAreaLiesInsideTheScreen(t *testing.T) {
	for _, at := range [][2]int{{1920, 0}, {0, 1080}, {-1920, 0}, {0, -40}} {
		c, _ := geometryPlan(t, false, drawnScreen(1920, 1080, at[0], at[1]))
		if pixels(c.ScreenAvailLeft)+pixels(c.ScreenAvailWidth) > pixels(c.ScreenWidth) ||
			pixels(c.ScreenAvailTop)+pixels(c.ScreenAvailHeight) > pixels(c.ScreenHeight) {
			t.Errorf("drawn at %v: available area %d,%d %dx%d runs past the %dx%d screen", at,
				pixels(c.ScreenAvailLeft), pixels(c.ScreenAvailTop), pixels(c.ScreenAvailWidth), pixels(c.ScreenAvailHeight),
				pixels(c.ScreenWidth), pixels(c.ScreenHeight))
		}
	}
}

func TestACallersAvailableAreaIsKeptAndWarnedAbout(t *testing.T) {
	c, warned := geometryPlan(t, false, drawnScreen(1920, 1080, 0, 0), WithConfig(&config.Config{
		ScreenWidth: config.Uint32(1920), ScreenHeight: config.Uint32(1080),
		ScreenAvailWidth: config.Uint32(1920), ScreenAvailLeft: config.Uint32(1920),
	}))
	if pixels(c.ScreenAvailLeft) != 1920 || !strings.Contains(warned, "screen.availLeft") {
		t.Errorf("availLeft %d, warnings %q; want the caller's 1920 and a warning naming it", pixels(c.ScreenAvailLeft), warned)
	}
}

func TestAMacScreenIsOneAMacReports(t *testing.T) {
	for _, tc := range []struct{ drawn, want [2]int }{
		{[2]int{1280, 800}, [2]int{1280, 800}},
		{[2]int{1280, 832}, [2]int{1280, 832}},
		{[2]int{1296, 810}, [2]int{1296, 810}},
		{[2]int{1440, 700}, [2]int{1280, 800}},
	} {
		c, _ := geometryPlan(t, true, drawnScreen(tc.drawn[0], tc.drawn[1], 0, 0))
		if got := [2]int{int(pixels(c.ScreenWidth)), int(pixels(c.ScreenHeight))}; got != tc.want {
			t.Errorf("drawn %v: screen %v, want %v", tc.drawn, got, tc.want)
		}
	}
}
