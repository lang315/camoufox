package camoufox

// The managed virtual display, python/src/camoufox/virtdisplay.py's twin.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/lang315/camoufox/goapi/internal/errs"
	"github.com/lang315/camoufox/goapi/pkg/config"
)

const (
	// defaultScreen stays 1x1x24: virtual-display-default-1x1x24 in ci/tribal-rules.yml.
	defaultScreen       = "1x1x24"
	screenEnvVar        = "CAMOUFOX_VIRTUAL_DISPLAY_SIZE"
	compositeEnvVar     = "CAMOUFOX_VIRTUAL_DISPLAY_COMPOSITE"
	displayNotSupported = "camoufox: Virtual display is only supported on Linux."
)

var (
	// displayfdTimeout bounds the wait for Xvfb to report its display: a cold
	// first launch took up to 8.4 s (displayfd-read-timeout in ci/tribal-rules.yml).
	displayfdTimeout = 30 * time.Second
	// exitReapTimeout bounds the wait for Xvfb's exit after its pipe closed (#763).
	exitReapTimeout = 5 * time.Second
	// Variables so that tests can run a fake Xvfb on any Unix, away from the
	// real locks and sockets.
	displayHostOS = config.HostOS()
	x11Dir        = "/tmp"
)

var screenSize = regexp.MustCompile(`^0*[1-9][0-9]*(x0*[1-9][0-9]*){1,2}$`)

// resolveScreen is the geometry for Xvfb's -screen argument.
func resolveScreen() (string, error) {
	value := strings.TrimSpace(os.Getenv(screenEnvVar))
	if value == "" {
		return defaultScreen, nil
	}
	screen := strings.ToLower(value)
	if !screenSize.MatchString(screen) {
		return "", errs.Tag(errs.VirtualDisplayNotSupported,
			fmt.Errorf("camoufox: %s must look like '1920x1080' or '1920x1080x24', got '%s'", screenEnvVar, value))
	}
	if strings.Count(screen, "x") == 1 {
		screen += "x24"
	}
	return screen, nil
}

// xvfbArgs are Xvfb's arguments after -displayfd. Composite is on unless the
// variable says otherwise: Playwright <=1.57 records no video without it (the
// measurement is on the Python twin).
func xvfbArgs(screen string) []string {
	composite := "+extension"
	if v := strings.TrimSpace(os.Getenv(compositeEnvVar)); v == "0" || v == "false" {
		composite = "-extension"
	}
	return []string{
		"-screen", "0", screen,
		"-ac",
		"-nolisten", "tcp",
		"-extension", "RENDER",
		"+extension", "GLX",
		composite, "COMPOSITE",
		"-extension", "XVideo",
		"-extension", "XVideo-MotionCompensation",
		"-extension", "XINERAMA",
		"-fp", "built-ins",
		"-nocursor",
		"-br",
	}
}

// virtualDisplay is an Xvfb this package started.
type virtualDisplay struct {
	number int // -1 until Xvfb reports it
	cmd    *exec.Cmd
	exited chan struct{} // closed once Xvfb is reaped
	once   sync.Once
}

func (d *virtualDisplay) name() string { return ":" + strconv.Itoa(d.number) }

// startVirtualDisplay starts an Xvfb that picks a free display number itself
// and reports it down -displayfd. debug passes its output through.
func startVirtualDisplay(ctx context.Context, debug bool) (*virtualDisplay, error) {
	screen, err := resolveScreen()
	if err != nil {
		return nil, err
	}
	if displayHostOS != "linux" {
		return nil, errs.Tag(errs.VirtualDisplayNotSupported, errors.New(displayNotSupported))
	}
	xvfb, err := exec.LookPath("Xvfb")
	if err != nil {
		return nil, errs.Tag(errs.CannotFindXvfb, errors.New("camoufox: Please install Xvfb to use headless mode."))
	}
	setpriv, err := exec.LookPath("setpriv")
	if err != nil {
		return nil, errs.Tag(errs.CannotFindXvfb, errors.New("camoufox: Please install util-linux (for setpriv) to use headless mode."))
	}
	fail := func(format string, a ...any) error {
		return errs.Tag(errs.CannotExecuteXvfb, fmt.Errorf("camoufox: "+format, a...))
	}

	read, write, err := os.Pipe()
	if err != nil {
		return nil, fail("Xvfb's -displayfd pipe: %w", err)
	}
	defer read.Close()
	// setpriv's parent-death signal stops Xvfb when this process dies without
	// reaching kill(), even by SIGKILL (xvfb-dies-with-its-launcher in
	// ci/tribal-rules.yml). The write end is fd 3 in the child (ExtraFiles).
	cmd := exec.Command(setpriv, append([]string{"--pdeathsig", "TERM", xvfb, "-displayfd", "3"}, xvfbArgs(screen)...)...)
	cmd.ExtraFiles = []*os.File{write}
	// Mesa's software GLX: Xvfb has no GPU to use.
	cmd.Env = append(os.Environ(), "__GLX_VENDOR_LIBRARY_NAME=mesa", "LIBGL_ALWAYS_SOFTWARE=1")
	if debug {
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	}
	newSession(cmd)

	d := &virtualDisplay{number: -1, cmd: cmd, exited: make(chan struct{})}
	started := make(chan error, 1)
	// The parent-death signal fires when the thread that spawned Xvfb ends, not
	// the process, and Go ends a thread whose goroutine returns while locked. So
	// this goroutine keeps its thread to itself until Xvfb is reaped, whatever
	// becomes of the caller's.
	go func() {
		runtime.LockOSThread()
		err := cmd.Start()
		started <- err
		if err == nil {
			_ = cmd.Wait()
			close(d.exited)
		}
	}()
	err = <-started
	_ = write.Close() // so the read ends when Xvfb closes its end
	if err != nil {
		return nil, fail("Xvfb did not start: %w", err)
	}

	line := make(chan string, 1)
	go func() {
		s, _ := bufio.NewReader(read).ReadString('\n')
		line <- s
	}()
	var got string
	select {
	case got = <-line:
	case <-time.After(displayfdTimeout):
		d.kill()
		return nil, fail("Xvfb did not report a display within %dms", displayfdTimeout.Milliseconds())
	case <-ctx.Done():
		d.kill()
		return nil, fmt.Errorf("camoufox: start Xvfb: %w", ctx.Err())
	}
	if !strings.HasSuffix(got, "\n") {
		status := d.exitStatus() // before kill, which would become the status
		d.kill()
		return nil, fail("Xvfb did not report a display (got '%s', %s)", got, status)
	}
	number, err := strconv.Atoi(strings.TrimSpace(got))
	if err != nil || number < 0 {
		d.kill()
		return nil, fail("Xvfb wrote non-integer display: '%s'", strings.TrimSpace(got))
	}
	d.number = number
	return d, nil
}

// exitStatus is how Xvfb ended. The pipe's end can come before the exit, so it
// waits a bounded time for Xvfb to be reaped; Wait is still writing the status
// before that.
func (d *virtualDisplay) exitStatus() string {
	select {
	case <-d.exited:
		return d.cmd.ProcessState.String()
	case <-time.After(exitReapTimeout):
		return fmt.Sprintf("still running %s after closing the pipe", exitReapTimeout)
	}
}

// kill stops Xvfb, reaps it and removes its lock and socket, which a SIGKILLed
// or crashed Xvfb leaves behind. Before Xvfb has reported its number those
// cannot be named, so SIGTERM comes first and Xvfb removes them itself. It acts
// once: by a later call, the number may be another process's. A nil display has
// nothing to stop.
func (d *virtualDisplay) kill() {
	if d == nil {
		return
	}
	d.once.Do(func() {
		reap := func() {
			select {
			case <-d.exited:
			case <-time.After(5 * time.Second):
			}
		}
		if d.number < 0 {
			_ = d.cmd.Process.Signal(syscall.SIGTERM)
			reap()
		}
		_ = d.cmd.Process.Kill() // an error means it has already been reaped
		reap()
		if d.number < 0 {
			return
		}
		n := strconv.Itoa(d.number)
		// Missing is the normal case, and a number another user has since
		// claimed must not fail a teardown.
		_ = os.Remove(filepath.Join(x11Dir, ".X"+n+"-lock"))
		_ = os.Remove(filepath.Join(x11Dir, ".X11-unix", "X"+n))
	})
}
