package camoufox

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #671: with a screen of the caller's, the filled window is never larger than
// the available screen the browser reports, whatever the preset recorded.
func TestPresetWindowFitsACallersScreen(t *testing.T) {
	preset := fingerprint.Preset{
		Navigator: fingerprint.PresetNavigator{
			UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:150.0) Gecko/20100101 Firefox/150.0",
			Platform:  "Win32", HardwareConcurrency: 8,
		},
		Screen: fingerprint.PresetScreen{Width: 1920, Height: 1080, AvailWidth: 1920, AvailHeight: 1032},
	}
	for _, tc := range []struct {
		name          string
		cfg           config.Config
		width, height uint32
	}{
		{"narrow", config.Config{ScreenWidth: config.Uint32(800)}, 800, 1032},
		// availHeight reads 600 - 48
		{"short", config.Config{ScreenHeight: config.Uint32(600)}, 1920, 552},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan, _ := planWith(t, WithPreset(preset), WithConfig(&tc.cfg), WithIKnowWhatImDoing())
			w, h := plan.cfg.WindowOuterWidth, plan.cfg.WindowOuterHeight
			if w == nil || h == nil || *w != tc.width || *h != tc.height {
				t.Errorf("window %v x %v, want %d x %d", deref(w), deref(h), tc.width, tc.height)
			}
		})
	}
}

// A filled axis stays inside the headful monitor; a pinned one is the caller's,
// and fails the launch when it does not fit.
func TestPresetWindowFitsTheMonitor(t *testing.T) {
	preset := fingerprint.Preset{
		Navigator: fingerprint.PresetNavigator{
			UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:150.0) Gecko/20100101 Firefox/150.0",
			Platform:  "Win32", HardwareConcurrency: 8,
		},
		Screen: fingerprint.PresetScreen{Width: 1920, Height: 1080, AvailWidth: 1920, AvailHeight: 1032},
	}
	small := WithDisplay(Display{Width: 1280, Height: 720, VisibleHeight: 640})
	for _, tc := range []struct {
		name          string
		cfg           config.Config
		width, height uint32
	}{
		{"position only", config.Config{WindowScreenX: config.Int32(40)}, 1280, 640},
		{"height pinned", config.Config{WindowOuterHeight: config.Uint32(600)}, 1280, 600},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan, _ := planWith(t, WithPreset(preset), WithConfig(&tc.cfg), small, WithHeadless(false), WithIKnowWhatImDoing())
			w, h := plan.cfg.WindowOuterWidth, plan.cfg.WindowOuterHeight
			if w == nil || h == nil || *w != tc.width || *h != tc.height {
				t.Errorf("window %v x %v, want %d x %d", deref(w), deref(h), tc.width, tc.height)
			}
		})
	}
	t.Run("pinned too tall", func(t *testing.T) {
		lc := newLaunchConfig(WithExecutablePath(plannedBuild(t)), WithOS("windows"), WithEnv("PATH=/usr/bin"),
			WithPreset(preset), WithConfig(&config.Config{WindowOuterHeight: config.Uint32(900)}), small)
		_, err := planLaunch(context.Background(), lc, "macos", io.Discard)
		want := "window.outerHeight 900 at display scale 1 needs 900 pixels, but this monitor shows 640"
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want %q", err, want)
		}
	})
}

// A ratio whose six-digit pref rounds up launches with the filled window inside
// the monitor.
func TestPresetWindowFitsAtARoundedScale(t *testing.T) {
	preset := fingerprint.Preset{
		Navigator: fingerprint.PresetNavigator{
			UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:150.0) Gecko/20100101 Firefox/150.0",
			Platform:  "Win32", HardwareConcurrency: 8,
		},
		Screen: fingerprint.PresetScreen{Width: 1920, Height: 1080, AvailWidth: 1920, AvailHeight: 1032},
	}
	bundle, _ := fakeBundle(t) // a Linux host's plan reads the build's fontconfig and fonts
	exe := filepath.Join(filepath.Dir(bundle), filepath.Base(plannedBuild(t)))
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, ratio := range []float64{1.0909090909090908, 5.0 / 3, 8.0 / 3} {
		t.Run(fmt.Sprint(ratio), func(t *testing.T) {
			// Only a Linux host reports the monitor at the window's scale
			lc := newLaunchConfig(WithExecutablePath(exe), WithFirefoxVersion("159"), WithOS("windows"), WithEnv("DISPLAY=:0"),
				WithPreset(preset), WithConfig(&config.Config{WindowDevicePixelRatio: config.Float64(ratio)}),
				WithDisplay(Display{Width: 1920, Height: 1080}), WithHeadless(false), WithIKnowWhatImDoing())
			if _, err := planLaunch(context.Background(), lc, "linux", io.Discard); err != nil {
				t.Error(err)
			}
		})
	}
}

// A hand-written preset can carry part of a screen: each axis fills from what
// it has, as in pythonlib.
func TestPresetWindowFillsAPartialScreen(t *testing.T) {
	width := fingerprint.PresetScreen{Width: 1600}
	avail := fingerprint.PresetScreen{AvailWidth: 1920, AvailHeight: 1040}
	for _, tc := range []struct {
		name          string
		screen        fingerprint.PresetScreen
		headless      bool
		width, height any
	}{
		{"width headless", width, true, uint32(1600), nil},
		{"width headed", width, false, uint32(1600), nil},
		{"avail headless", avail, true, uint32(1920), uint32(1040)},
		{"avail headed", avail, false, uint32(1920), uint32(1032)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			preset := fingerprint.Preset{
				Navigator: fingerprint.PresetNavigator{
					UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:150.0) Gecko/20100101 Firefox/150.0",
					Platform:  "Win32", HardwareConcurrency: 8,
				},
				Screen: tc.screen,
			}
			plan, _ := planWith(t, WithPreset(preset), WithDisplay(Display{Width: 1920, Height: 1080}),
				WithHeadless(tc.headless), WithIKnowWhatImDoing())
			w, h := deref(plan.cfg.WindowOuterWidth), deref(plan.cfg.WindowOuterHeight)
			if w != tc.width || h != tc.height {
				t.Errorf("window %v x %v, want %v x %v", w, h, tc.width, tc.height)
			}
		})
	}
}

// An axis whose filled size could not hold the caller's viewport stays unset,
// so the launch is not refused over a size nobody set. 86px is the chrome.
func TestPresetWindowLeavesAPinnedViewportItCannotHold(t *testing.T) {
	preset := fingerprint.Preset{
		Navigator: fingerprint.PresetNavigator{
			UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:150.0) Gecko/20100101 Firefox/150.0",
			Platform:  "Win32", HardwareConcurrency: 8,
		},
		Screen: fingerprint.PresetScreen{Width: 1366, Height: 768, AvailWidth: 1366, AvailHeight: 720},
	}
	for _, tc := range []struct {
		innerWidth, innerHeight uint32
		width, height           any
	}{
		{800, 500, uint32(960), nil},
		{1000, 400, nil, uint32(540)},
		{960, 454, uint32(960), uint32(540)},
		{961, 455, nil, nil},
	} {
		t.Run(fmt.Sprintf("%dx%d", tc.innerWidth, tc.innerHeight), func(t *testing.T) {
			cfg := config.Config{WindowInnerWidth: config.Uint32(tc.innerWidth), WindowInnerHeight: config.Uint32(tc.innerHeight)}
			plan, _ := planWith(t, WithPreset(preset), WithConfig(&cfg), WithDisplay(Display{Width: 960, Height: 540}),
				WithHeadless(false), WithIKnowWhatImDoing())
			w, h := deref(plan.cfg.WindowOuterWidth), deref(plan.cfg.WindowOuterHeight)
			if w != tc.width || h != tc.height {
				t.Errorf("window %v x %v, want %v x %v", w, h, tc.width, tc.height)
			}
		})
	}
}

func deref(p *uint32) any {
	if p == nil {
		return nil
	}
	return *p
}
