package camoufox

import (
	"context"
	"io"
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

func deref(p *uint32) any {
	if p == nil {
		return nil
	}
	return *p
}
