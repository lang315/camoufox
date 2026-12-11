//go:build !darwin && !linux && !windows

package camoufox

// No probe here: a headful launch is unbounded unless WithDisplay names the monitor.
