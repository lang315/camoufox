//go:build !windows

package camoufox

import (
	"os"
	"os/exec"
	"syscall"
)

// newSession keeps the child out of a process-group kill, Python's
// start_new_session.
func newSession(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// access is access(2) asking to write: EROFS on a read-only mount, even for root.
func access(dir string) error { return syscall.Access(dir, 2) }

// cmdProc adapts *exec.Cmd to browserProc on Unix.
type cmdProc struct{ cmd *exec.Cmd }

func (p cmdProc) Signal(sig os.Signal) error { return p.cmd.Process.Signal(sig) }
func (p cmdProc) Kill() error                { return p.cmd.Process.Kill() }
func (p cmdProc) Wait() error                { return p.cmd.Wait() }

// startBrowser launches the command, on pinCores of the host's cores (0: all).
// On Unix the child inherits the juggler pipe as FDs 3/4 via cmd.ExtraFiles
// (set by setupPipes).
func startBrowser(cmd *exec.Cmd, pinCores int) (browserProc, error) {
	if err := startPinned(cmd, pinCores); err != nil {
		return nil, err
	}
	releaseChildSide(cmd)
	return cmdProc{cmd}, nil
}
