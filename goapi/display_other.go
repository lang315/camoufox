//go:build !darwin && !linux && !windows

package camoufox

// probeDisplay has nothing to ask here: a headful launch is unbounded unless WithDisplay names the monitor.
func probeDisplay() *Display { return nil }
