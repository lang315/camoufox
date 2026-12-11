//go:build linux

package camoufox

import (
	"context"
	"os/exec"
	"time"
)

func init() { hostDisplay = probeDisplay }

// probeDisplay asks X11 through `xrandr --current`, which needs no mode probe
// and, like the Python launcher's, sees X11 only: a Wayland-only host reads as unprobed.
func probeDisplay() *Display {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "xrandr", "--current").Output()
	if err != nil {
		return nil
	}
	return roomiest(parseXrandr(string(out)))
}
