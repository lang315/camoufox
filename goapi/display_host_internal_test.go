package camoufox

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestHasDisplay(t *testing.T) {
	for _, c := range []struct {
		host string
		env  []string
		want bool
	}{
		{"linux", []string{"HOME=/h"}, false},
		{"linux", []string{"DISPLAY="}, false},
		{"linux", []string{"DISPLAY=:0"}, true},
		{"linux", []string{"WAYLAND_DISPLAY=wayland-0"}, true},
		{"windows", nil, true},
		{"macos", nil, true},
	} {
		if got := hasDisplay(c.host, c.env); got != c.want {
			t.Errorf("hasDisplay(%s, %v) = %v, want %v", c.host, c.env, got, c.want)
		}
	}
}

// planLaunch asks hasDisplay with the launch's environment: on a Linux host only
// a launch that names a display probes it.
func TestPlanLaunchProbesTheDisplayTheEnvironmentNames(t *testing.T) {
	bundle, _ := fakeBundle(t) // a Linux host's plan reads the build's fontconfig and fonts
	exe := filepath.Join(filepath.Dir(bundle), filepath.Base(plannedBuild(t)))
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	probed := false
	t.Cleanup(SetHostDisplay(func() *Display { probed = true; return nil }))
	for name, env := range map[string][]string{"DISPLAY": {"DISPLAY=:0"}, "no display": {"PATH=/usr/bin"}} {
		probed = false
		lc := newLaunchConfig(WithExecutablePath(exe), WithFirefoxVersion("159"), WithOS("windows"), WithEnv(env...))
		if _, err := planLaunch(context.Background(), lc, "linux", io.Discard); err != nil {
			t.Fatal(err)
		}
		if want := name == "DISPLAY"; probed != want {
			t.Errorf("%s: host display probed = %v, want %v", name, probed, want)
		}
	}
}

// The roomiest monitor wins by physical area, the first of equals, and only
// then is it scaled to CSS pixels (display.py largest_display).
func TestRoomiest(t *testing.T) {
	got := roomiest([]monitor{
		{width: 1280, height: 720},
		{width: 1920, height: 1080, scale: 1.5, visibleHeight: 700},
		{width: 1080, height: 1920},
	})
	if want := (Display{Width: 1280, Height: 720, VisibleHeight: 700}); got == nil || *got != want {
		t.Errorf("roomiest = %v, want %v", got, want)
	}
	if roomiest(nil) != nil {
		t.Error("no monitors must read as an unprobed display")
	}
}

func TestParseXrandr(t *testing.T) {
	out := `Screen 0: minimum 320 x 200, current 4480 x 1440, maximum 16384 x 16384
eDP-1 connected primary 1920x1080+0+0 (normal left inverted right x axis y axis) 344mm x 193mm
   1920x1080     60.01*+  59.97
HDMI-1 connected 2560x1440+1920+0 (normal left inverted right x axis y axis) 597mm x 336mm
   2560x1440     59.95*+
DP-1 connected (normal left inverted right x axis y axis)
   1024x768      60.00
DP-2 disconnected (normal left inverted right x axis y axis)
`
	got := parseXrandr(out)
	if len(got) != 2 || got[0].width != 1920 || got[0].height != 1080 || got[1].width != 2560 || got[1].height != 1440 {
		t.Errorf("parseXrandr = %+v, want the two outputs that are on", got)
	}
	if len(parseXrandr("Can't open display\n")) != 0 {
		t.Error("an xrandr failure must read as no monitors")
	}
}

// The host's own probe runs on every OS the tests do. What it finds is the
// machine's, so only its shape is checked: no monitor is nil, never a zero size.
func TestProbeDisplayRuns(t *testing.T) {
	if d := probeDisplay(); d != nil && (d.Width == 0 || d.Height == 0) {
		t.Errorf("probeDisplay = %+v, want nil or a monitor with a size", *d)
	}
}
