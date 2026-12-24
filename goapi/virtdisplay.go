package camoufox

// The managed virtual display, python/src/camoufox/virtdisplay.py's twin.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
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
	// WSLg mounts /tmp/.X11-unix read-only (#833). There Xvfb gets only its abstract socket, on an explicit
	// number from this range (displayfd-not-lockfile-scan in ci/tribal-rules.yml).
	firstReadonlyDisplay = 99
	lastReadonlyDisplay  = 199
	// takenMessage is what an X server says when another one holds the number it was given.
	takenMessage = "server already running"
	// stderrTailBytes is how much of a server's stderr an early-exit error quotes.
	stderrTailBytes = 4096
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
	procNetUnix   = "/proc/net/unix"
	dirAccess     = access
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

// xDisplay is a display this package started: what Launch needs of an Xvfb and
// of a GPU's Xorg alike.
type xDisplay interface {
	name() string
	kill()
}

// virtualDisplay is an X server this package started: an Xvfb, or the Xorg of a gpuDisplay.
type virtualDisplay struct {
	number int // -1 until the server reports it
	// abstract marks a server with no lock or socket file (the read-only folder path).
	abstract bool
	cmd      *exec.Cmd
	exited   chan struct{} // closed once the server is reaped
	once     sync.Once
}

func (d *virtualDisplay) name() string { return ":" + strconv.Itoa(d.number) }

// xServer is an X server to start, and how it is told apart in its errors.
type xServer struct {
	name string // in its messages: "Xvfb"
	// prefix is the program and what execs it; args follow -displayfd.
	prefix, args []string
	env          []string // nil: this process's
	debug        bool
	fail         func(format string, a ...any) error
	// starting runs about every 100ms until the server reports its display; an
	// error stops it.
	starting func() error
	// deadline is when the display must be reported; zero is displayfdTimeout from the start.
	deadline time.Time
}

// socketDirUnwritable says whether a server run as this user cannot create its socket file.
func socketDirUnwritable() bool {
	dir := filepath.Join(x11Dir, ".X11-unix")
	info, err := os.Stat(dir)
	return err == nil && info.IsDir() && dirAccess(dir) != nil
}

// socketDirReadOnly says whether the folder is on a read-only mount, where not
// even root can create a socket.
func socketDirReadOnly() bool {
	return errors.Is(dirAccess(filepath.Join(x11Dir, ".X11-unix")), syscall.EROFS)
}

func abstractNameHeld(number int) bool {
	data, err := os.ReadFile(procNetUnix)
	if err != nil {
		return false // the server's own error is then returned
	}
	name := "@/tmp/.X11-unix/X" + strconv.Itoa(number)
	for line := range strings.Lines(string(data)) {
		if f := strings.Fields(line); len(f) > 0 && f[len(f)-1] == name {
			return true
		}
	}
	return false
}

// exitedEarly marks a server that exited before it reported a display.
type exitedEarly struct{ error }

func (e exitedEarly) Unwrap() error { return e.error }

// startAbstract starts srv on the first free number. The server binds its
// abstract socket atomically, and that bind decides; the checks before it only
// save a failed start and avoid shadowing a server that has a path socket alone.
func startAbstract(ctx context.Context, srv xServer) (*virtualDisplay, error) {
	srv.deadline = time.Now().Add(displayfdTimeout)
	args := srv.args
	for n := firstReadonlyDisplay; n <= lastReadonlyDisplay; n++ {
		num := strconv.Itoa(n)
		if abstractNameHeld(n) || fileExists(filepath.Join(x11Dir, ".X11-unix", "X"+num)) || fileExists(filepath.Join(x11Dir, ".X"+num+"-lock")) {
			continue
		}
		srv.args = slices.Concat([]string{":" + num}, args, []string{"-nolisten", "unix"})
		d, err := startX(ctx, srv)
		if err == nil {
			d.abstract = true
			return d, nil
		}
		var exited exitedEarly
		// The server's own line has no race: the holder may have stopped by now.
		// With debug on it went to the terminal, leaving the name.
		if !errors.As(err, &exited) || !(strings.Contains(err.Error(), takenMessage) || abstractNameHeld(n)) {
			return nil, err
		}
	}
	return nil, srv.fail("%s found no free display from :%d to :%d (/tmp/.X11-unix is not writable)",
		srv.name, firstReadonlyDisplay, lastReadonlyDisplay)
}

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
	srv := xServer{
		name: "Xvfb",
		// setpriv's parent-death signal stops Xvfb when this process dies without
		// reaching kill(), even by SIGKILL (xvfb-dies-with-its-launcher in
		// ci/tribal-rules.yml).
		prefix: []string{setpriv, "--pdeathsig", "TERM", xvfb},
		args:   xvfbArgs(screen),
		// Mesa's software GLX: Xvfb has no GPU to use.
		env:   append(os.Environ(), "__GLX_VENDOR_LIBRARY_NAME=mesa", "LIBGL_ALWAYS_SOFTWARE=1"),
		debug: debug,
		fail: func(format string, a ...any) error {
			return errs.Tag(errs.CannotExecuteXvfb, fmt.Errorf("camoufox: "+format, a...))
		},
	}
	if socketDirUnwritable() {
		return startAbstract(ctx, srv)
	}
	return startX(ctx, srv)
}

// startX starts the server and waits for it to report its display. The write
// end of the -displayfd pipe is fd 3 in the child (ExtraFiles).
func startX(ctx context.Context, srv xServer) (*virtualDisplay, error) {
	fail := srv.fail
	read, write, err := os.Pipe()
	if err != nil {
		return nil, fail("%s's -displayfd pipe: %w", srv.name, err)
	}
	defer read.Close()
	argv := append(slices.Clone(srv.prefix[1:]), append([]string{"-displayfd", "3"}, srv.args...)...)
	cmd := exec.Command(srv.prefix[0], argv...)
	cmd.ExtraFiles = []*os.File{write}
	cmd.Env = srv.env
	var stderr *os.File
	if srv.debug {
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	} else {
		// A file, not a pipe: the server can never block writing to it.
		stderr, err = os.CreateTemp("", "camoufox-x-*")
		if err != nil {
			return nil, fail("%s's stderr file: %w", srv.name, err)
		}
		defer stderr.Close()
		_ = os.Remove(stderr.Name())
		cmd.Stderr = stderr
	}
	newSession(cmd)

	d := &virtualDisplay{number: -1, cmd: cmd, exited: make(chan struct{})}
	started := make(chan error, 1)
	// The parent-death signal fires when the thread that spawned the server ends, not
	// the process, and Go ends a thread whose goroutine returns while locked. So
	// this goroutine keeps its thread to itself until the server is reaped, whatever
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
	_ = write.Close() // so the read ends when the server closes its end
	if err != nil {
		return nil, fail("%s did not start: %w", srv.name, err)
	}

	line := make(chan string, 1)
	go func() {
		s, _ := bufio.NewReader(read).ReadString('\n')
		line <- s
	}()
	var got string
	if srv.deadline.IsZero() {
		srv.deadline = time.Now().Add(displayfdTimeout)
	}
	timeout := time.After(time.Until(srv.deadline))
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
wait:
	for {
		select {
		case got = <-line:
			break wait
		case <-tick.C:
			if srv.starting != nil {
				if err := srv.starting(); err != nil {
					d.kill()
					return nil, err
				}
			}
		case <-timeout:
			d.kill()
			return nil, fail("%s did not report a display within %dms", srv.name, displayfdTimeout.Milliseconds())
		case <-ctx.Done():
			d.kill()
			return nil, fmt.Errorf("camoufox: start %s: %w", srv.name, ctx.Err())
		}
	}
	if !strings.HasSuffix(got, "\n") {
		status := d.exitStatus() // before kill, which would become the status
		exited := false
		select {
		case <-d.exited:
			exited = true
		default:
		}
		d.kill()
		err := fail("%s did not report a display (got '%s', %s)%s", srv.name, got, status, tail(stderr))
		if exited {
			err = exitedEarly{err}
		}
		return nil, err
	}
	number, err := strconv.Atoi(strings.TrimSpace(got))
	if err != nil || number < 0 {
		d.kill()
		return nil, fail("%s wrote non-integer display: '%s'", srv.name, strings.TrimSpace(got))
	}
	d.number = number
	return d, nil
}

// tail is the end of a server's stderr, "" when it went to the terminal.
func tail(f *os.File) string {
	if f == nil {
		return ""
	}
	size, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return ""
	}
	b := make([]byte, min(size, stderrTailBytes))
	n, _ := f.ReadAt(b, size-int64(len(b)))
	text := strings.TrimSpace(string(b[:n]))
	if text == "" {
		return ""
	}
	return "\nIts stderr ends:\n" + text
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

// kill stops Xvfb, reaps it and removes its lock and socket (not on the
// abstract path, where neither is ours), which a SIGKILLed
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
		// On the abstract path neither file is ours, whoever made it.
		if d.number < 0 || d.abstract {
			return
		}
		n := strconv.Itoa(d.number)
		// Missing is the normal case, and a number another user has since
		// claimed must not fail a teardown.
		_ = os.Remove(filepath.Join(x11Dir, ".X"+n+"-lock"))
		_ = os.Remove(filepath.Join(x11Dir, ".X11-unix", "X"+n))
	})
}
