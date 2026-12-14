//go:build !linux && !windows

package camoufox

import "os/exec"

// startPinned starts cmd: these hosts have no affinity API, so nothing is pinned.
func startPinned(cmd *exec.Cmd, _ int) error { return cmd.Start() }
