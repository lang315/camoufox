package camoufox

import (
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// physicalScale is _physical_scale: only a Linux host reports the monitor at
// scale 1, so only there does the window's own scale multiply its size, the
// caller's pref first.
func TestPhysicalScale(t *testing.T) {
	for _, c := range []struct {
		host  string
		prefs map[string]any
		ratio *float64
		want  float64
	}{
		{"macos", map[string]any{"layout.css.devPixelsPerPx": "2"}, config.Float64(2), 1},
		{"windows", nil, config.Float64(1.5), 1},
		{"linux", nil, nil, 1},
		{"linux", nil, config.Float64(2), 2},
		{"linux", map[string]any{"layout.css.devPixelsPerPx": "1.5"}, config.Float64(2), 1.5},
		{"linux", map[string]any{"layout.css.devPixelsPerPx": "1.25"}, nil, 1.25},
		{"linux", map[string]any{"layout.css.devPixelsPerPx": "-1.0"}, config.Float64(2), 2}, // Firefox's "the system's"
	} {
		if got := physicalScale(c.host, c.prefs, c.ratio); got != c.want {
			t.Errorf("physicalScale(%s, %v, %v) = %v, want %v", c.host, c.prefs, c.ratio, got, c.want)
		}
	}
}

// At a scale of 2 the monitor holds half the CSS pixels, and a window needs
// twice its size in the monitor's pixels.
func TestDisplayAtScaleTwo(t *testing.T) {
	d := Display{Width: 2560, Height: 1440, VisibleHeight: 1415}
	if b := displayBound(d, 2, true); b.MaxWidth != 1280 || b.MaxHeight != 720 || b.MaxOuterHeight != 707 {
		t.Errorf("displayBound at 2 = %+v, want 1280x720, outer height 707", *b)
	}
	fits := &config.Config{WindowOuterWidth: config.Uint32(1280), WindowOuterHeight: config.Uint32(700)}
	if err := checkWindowFits(fits, d, 2); err != nil {
		t.Errorf("a 1280x700 window at 2 on 2560x1440 (1415 visible): %v", err)
	}
	wide := &config.Config{WindowOuterWidth: config.Uint32(1281), WindowOuterHeight: config.Uint32(700)}
	if err := checkWindowFits(wide, d, 2); err == nil || !strings.Contains(err.Error(), "window.outerWidth 1281 at display scale 2 needs 2562 pixels, but this monitor has 2560.") {
		t.Errorf("a 1281 px window at 2: %v", err)
	}
	tall := &config.Config{WindowOuterWidth: config.Uint32(1200), WindowOuterHeight: config.Uint32(708)}
	if err := checkWindowFits(tall, d, 2); err == nil || !strings.Contains(err.Error(), "needs 1416 pixels, but this monitor shows 1415 between the menu bar and the Dock.") {
		t.Errorf("a 708 px tall window at 2: %v", err)
	}
}
