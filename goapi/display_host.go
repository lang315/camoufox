package camoufox

import (
	"regexp"
	"strconv"
	"strings"
)

// hostDisplay measures the monitor a headful window opens on, as
// camoufox.display.largest_display and visible_height do, or nil when it cannot
// be read. A variable so the tests and the conformance replay can pin the host;
// probeDisplay is the host OS's own, in display_<os>.go.
var hostDisplay = probeDisplay

// monitor is one attached screen, in the units its probe reports.
type monitor struct {
	width, height, visibleHeight uint32
	// scale is physical pixels per CSS pixel, 0 or 1 where the probe already reports CSS pixels.
	scale float64
}

// hasDisplay is camoufox.display.has_display: DISPLAY and WAYLAND_DISPLAY exist
// only on Linux, where a session is not a given.
func hasDisplay(hostOS string, env []string) bool {
	if hostOS != "linux" {
		return true
	}
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, "DISPLAY="); ok && v != "" {
			return true
		}
		if v, ok := strings.CutPrefix(e, "WAYLAND_DISPLAY="); ok && v != "" {
			return true
		}
	}
	return false
}

// roomiest is largest_display: the monitor with the most pixels, the first of
// equals, in CSS pixels. Nil when there is none.
func roomiest(monitors []monitor) *Display {
	var best *monitor
	for i := range monitors {
		m := &monitors[i]
		if best == nil || uint64(m.width)*uint64(m.height) > uint64(best.width)*uint64(best.height) {
			best = m
		}
	}
	if best == nil {
		return nil
	}
	css := func(v uint32) uint32 {
		if best.scale > 0 {
			v = uint32(float64(v) / best.scale)
		}
		return max(v, 1)
	}
	return &Display{Width: css(best.width), Height: css(best.height), VisibleHeight: best.visibleHeight}
}

var (
	xrandrConnected = regexp.MustCompile(`^\S+ connected`)
	xrandrGeometry  = regexp.MustCompile(`\b(\d+)x(\d+)\+\d+\+\d+`)
)

// parseXrandr is the connected outputs' sizes: a "connected" line carries a
// "<w>x<h>+<x>+<y>" token when the output is on, and none when it is off.
func parseXrandr(out string) []monitor {
	var monitors []monitor
	for _, line := range strings.Split(out, "\n") {
		if !xrandrConnected.MatchString(line) {
			continue
		}
		if m := xrandrGeometry.FindStringSubmatch(line); m != nil {
			w, _ := strconv.ParseUint(m[1], 10, 32)
			h, _ := strconv.ParseUint(m[2], 10, 32)
			monitors = append(monitors, monitor{width: uint32(w), height: uint32(h)})
		}
	}
	return monitors
}
