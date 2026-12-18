//go:build !windows

package camoufox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// fakeDisplayScript stands in for Xvfb: it records its pid and argv, claims
// display :99 with a lock and a socket in FAKE_DIR, reports it and waits.
const fakeDisplayScript = `#!/bin/sh
echo "$@" > "$FAKE_DIR/args"
echo "$__GLX_VENDOR_LIBRARY_NAME $LIBGL_ALWAYS_SOFTWARE" > "$FAKE_DIR/env"
: > "$FAKE_DIR/.X99-lock"
mkdir -p "$FAKE_DIR/.X11-unix"
: > "$FAKE_DIR/.X11-unix/X99"
echo $$ > "$FAKE_DIR/pid"
echo 99 >&3
exec sleep 60
`

// fakeDisplayServer puts a fake Xvfb and setpriv on PATH, makes this host take
// the managed display, and returns the directory the fake writes to.
func fakeDisplayServer(t *testing.T, xvfb string) string {
	t.Helper()
	dir := t.TempDir()
	writeScript(t, filepath.Join(dir, "Xvfb"), xvfb)
	writeScript(t, filepath.Join(dir, "setpriv"), "#!/bin/sh\necho \"$1 $2\" > \"$FAKE_DIR/setpriv\"\nshift 2\nexec \"$@\"\n")
	t.Setenv("FAKE_DIR", dir)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	host, x11 := displayHostOS, x11Dir
	displayHostOS, x11Dir = "linux", dir
	t.Cleanup(func() { displayHostOS, x11Dir = host, x11 })
	return dir
}

func writeScript(t *testing.T, path, script string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

// checkDisplayStopped fails unless the fake Xvfb is gone, reaped (a zombie still
// takes signal 0), with its lock and socket removed.
func checkDisplayStopped(t *testing.T, dir string) {
	t.Helper()
	pid, err := strconv.Atoi(readFile(t, filepath.Join(dir, "pid")))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, 0); err != syscall.ESRCH {
		t.Errorf("Xvfb %d is still there: kill(pid, 0) = %v", pid, err)
	}
	for _, name := range []string{".X99-lock", ".X11-unix/X99"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s is left behind (%v)", name, err)
		}
	}
}

// #588: the display starts before the launch is planned, the browser runs on
// it, and every way the launch can fail stops it.
func TestLaunchManagedDisplayStopsXvfbWhenTheLaunchFails(t *testing.T) {
	for name, tc := range map[string]struct {
		browser string // the fake browser's script
		opts    []Option
		cancel  bool // cancel the context once the browser runs
		inPlan  bool // cancel it while the launch is planned, which then fails
		ran     bool // whether the browser got as far as running
		fails   string
	}{
		"plan error":            {browser: "#!/bin/sh\n", opts: []Option{WithOS("beos")}, fails: "does not support the OS"},
		"browser no start":      {browser: "not a program", fails: "camoufox: start:"},
		"no handshake":          {browser: "#!/bin/sh\necho \"$DISPLAY\" > \"$FAKE_DIR/display\"\n", ran: true, fails: "Browser.enable"},
		"cancelled in the plan": {browser: "#!/bin/sh\n", opts: []Option{WithOS(config.HostOS())}, inPlan: true, fails: "host GPU probe failed"},
		"cancelled ctx": {browser: "#!/bin/sh\necho \"$DISPLAY\" > \"$FAKE_DIR/display\"\nexec sleep 60\n", cancel: true,
			ran: true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := fakeDisplayServer(t, fakeDisplayScript)
			t.Cleanup(SetHostGPU("Mesa", "llvmpipe"))
			exe, _ := fakeBundle(t) // a Linux launch reads the bundle's fontconfig
			writeScript(t, exe, tc.browser)
			writeFile(t, filepath.Join(filepath.Dir(exe), "application.ini"), "[App]\nVersion=159.0\n")
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.inPlan {
				hostGPU = func(context.Context, *launchConfig) (*gpu, error) {
					cancel()
					return nil, errors.New("host GPU probe failed")
				}
			}
			if tc.cancel {
				go func() {
					for ctx.Err() == nil {
						if b, err := os.ReadFile(filepath.Join(dir, "display")); err == nil && len(b) > 0 {
							cancel()
							return
						}
						time.Sleep(10 * time.Millisecond)
					}
				}()
			}
			opts := append([]Option{WithExecutablePath(exe), WithManagedDisplay(), WithIKnowWhatImDoing()}, tc.opts...)
			b, err := Launch(ctx, opts...)
			if err == nil {
				b.Close()
				t.Fatal("Launch succeeded with a fake browser")
			}
			if !strings.Contains(err.Error(), tc.fails) {
				t.Errorf("Launch: %v, want it to fail with %q", err, tc.fails)
			}
			if (tc.cancel || tc.inPlan) && !errors.Is(err, context.Canceled) {
				t.Errorf("Launch: %v, want it to wrap context.Canceled", err)
			}
			if tc.ran {
				if got := readFile(t, filepath.Join(dir, "display")); got != ":99" {
					t.Errorf("the browser ran on DISPLAY=%q, want :99", got)
				}
			}
			checkDisplayStopped(t, dir)
		})
	}
}

// Every failure to start the display is Python's error and leaves no Xvfb.
func TestStartVirtualDisplayFailures(t *testing.T) {
	for name, tc := range map[string]struct {
		xvfb    string
		want    error
		message string
		timeout time.Duration // 0 keeps the default, far above what a loaded runner takes
		reap    time.Duration // 0 keeps the default
	}{
		"exits early": {
			xvfb:    "#!/bin/sh\nexit 1\n",
			want:    ErrCannotExecuteXvfb,
			message: "Xvfb did not report a display (got '', exit status 1)",
		},
		// EOF on the pipe comes before the exit (#763): the code must still be named.
		"closes the pipe before it exits": {
			xvfb:    "#!/bin/sh\nexec 3>&-\nsleep 0.5\nexit 1\n",
			want:    ErrCannotExecuteXvfb,
			message: "Xvfb did not report a display (got '', exit status 1)",
		},
		// A server that closes the pipe and keeps running is named, then killed.
		"closes the pipe and keeps running": {
			xvfb:    "#!/bin/sh\necho $$ > \"$FAKE_DIR/pid\"\nexec 3>&-\nexec sleep 60\n",
			want:    ErrCannotExecuteXvfb,
			message: "Xvfb did not report a display (got '', still running 1s after closing the pipe)",
			reap:    time.Second,
		},
		"not a number": {
			xvfb:    "#!/bin/sh\necho $$ > \"$FAKE_DIR/pid\"\necho nine >&3\nexec sleep 60\n",
			want:    ErrCannotExecuteXvfb,
			message: "Xvfb wrote non-integer display: 'nine'",
		},
		"hangs": {
			xvfb:    "#!/bin/sh\necho $$ > \"$FAKE_DIR/pid\"\nexec sleep 60\n",
			want:    ErrCannotExecuteXvfb,
			message: "Xvfb did not report a display within 2000ms",
			timeout: 2 * time.Second,
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := fakeDisplayServer(t, tc.xvfb)
			if tc.timeout != 0 {
				old := displayfdTimeout
				displayfdTimeout = tc.timeout
				t.Cleanup(func() { displayfdTimeout = old })
			}
			if tc.reap != 0 {
				old := exitReapTimeout
				exitReapTimeout = tc.reap
				t.Cleanup(func() { exitReapTimeout = old })
			}
			_, err := startVirtualDisplay(context.Background(), false)
			if !errors.Is(err, tc.want) || err.Error() != "camoufox: "+tc.message {
				t.Errorf("startVirtualDisplay: %v, want %q", err, tc.message)
			}
			if _, err := os.Stat(filepath.Join(dir, "pid")); err == nil {
				checkDisplayStopped(t, dir)
			}
		})
	}
}

// A caller may give up while Xvfb has made its socket but not yet reported its
// number. Only Xvfb knows that number then, so it must get to remove the socket.
func TestStartVirtualDisplayCancelledLeavesNoSocket(t *testing.T) {
	dir := fakeDisplayServer(t, `#!/bin/sh
trap 'kill $!; rm "$FAKE_DIR/.X99-lock" "$FAKE_DIR/.X11-unix/X99"; exit 0' TERM
: > "$FAKE_DIR/.X99-lock"
mkdir -p "$FAKE_DIR/.X11-unix"
: > "$FAKE_DIR/.X11-unix/X99"
sleep 60 &
echo $$ > "$FAKE_DIR/pid"
wait
`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if b, err := os.ReadFile(filepath.Join(dir, "pid")); err == nil && len(b) > 0 {
				cancel()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	if _, err := startVirtualDisplay(ctx, false); !errors.Is(err, context.Canceled) {
		t.Fatalf("startVirtualDisplay: %v, want context.Canceled", err)
	}
	checkDisplayStopped(t, dir)
}

// The command is Python's: setpriv's parent-death signal around Xvfb, its
// -displayfd, and Mesa's software GLX.
func TestStartVirtualDisplayRunsPythonsCommand(t *testing.T) {
	dir := fakeDisplayServer(t, fakeDisplayScript)
	d, err := startVirtualDisplay(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer d.kill()
	for file, want := range map[string]string{
		"setpriv": "--pdeathsig TERM",
		"args":    "-displayfd 3 " + strings.Join(xvfbArgs("1x1x24"), " "),
		"env":     "mesa 1",
	} {
		if got := readFile(t, filepath.Join(dir, file)); got != want {
			t.Errorf("%s: %q, want %q", file, got, want)
		}
	}
}

// keeperStack is the goroutine that waits for Xvfb in a stack dump, "" if none.
func keeperStack() string {
	buf := make([]byte, 1<<16)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]byte, 2*len(buf))
	}
	for _, g := range strings.Split(string(buf), "\n\n") {
		if strings.Contains(g, "(*Cmd).Wait") && strings.Contains(g, "startVirtualDisplay") {
			return g
		}
	}
	return ""
}

// Xvfb dies with the thread that spawned it, so the goroutine that did must
// keep that thread until Xvfb is reaped. Blocking in Wait holds the thread too,
// except for the moments before Wait blocks, which no test can hit on demand;
// the runtime says whether the goroutine is locked.
func TestVirtualDisplayKeeperHoldsItsThreadUntilXvfbIsReaped(t *testing.T) {
	fakeDisplayServer(t, fakeDisplayScript)
	d, err := startVirtualDisplay(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer d.kill()
	g := keeperStack()
	if g == "" {
		t.Fatal("no goroutine is waiting for Xvfb")
	}
	if header, _, _ := strings.Cut(g, "\n"); !strings.Contains(header, "locked to thread") {
		t.Errorf("the goroutine that spawned Xvfb is not locked to its thread: %s", header)
	}
	d.kill()
	for deadline := time.Now().Add(5 * time.Second); keeperStack() != ""; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the keeper goroutine outlived Xvfb")
		}
	}
}

// A display number is free once its Xvfb is gone, so a second kill, or one
// running beside the first, must leave alone what another server has made there.
func TestVirtualDisplayKillActsOnce(t *testing.T) {
	dir := fakeDisplayServer(t, fakeDisplayScript)
	d, err := startVirtualDisplay(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() { defer wg.Done(); d.kill() }()
	}
	wg.Wait()
	checkDisplayStopped(t, dir)
	lock := filepath.Join(dir, ".X99-lock")
	writeScript(t, lock, "another server's")
	d.kill()
	if _, err := os.Stat(lock); err != nil {
		t.Errorf("a second kill removed the next server's lock: %v", err)
	}
}

// What refuses the option before anything starts.
func TestLaunchManagedDisplayRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		host     string
		path     []string // the programs on PATH; nil keeps the fake pair
		opts     []Option
		want     error
		message  string
		contains []string
	}{
		"not Linux": {host: "macos", want: ErrVirtualDisplayNotSupported, message: "Virtual display is only supported on Linux."},
		"no Xvfb":   {path: []string{"setpriv"}, want: ErrCannotFindXvfb, message: "Please install Xvfb to use headless mode."},
		"no setpriv": {path: []string{"Xvfb"}, want: ErrCannotFindXvfb,
			message: "Please install util-linux (for setpriv) to use headless mode."},
		"headless":           {opts: []Option{WithHeadless(true)}, contains: []string{"WithManagedDisplay", "WithHeadless"}},
		"a caller's display": {opts: []Option{WithVirtualDisplay(":5")}, contains: []string{"WithManagedDisplay", "WithVirtualDisplay"}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := fakeDisplayServer(t, fakeDisplayScript)
			if tc.host != "" {
				displayHostOS = tc.host
			}
			if tc.path != nil {
				only := t.TempDir()
				for _, p := range tc.path {
					writeScript(t, filepath.Join(only, p), "#!/bin/sh\n")
				}
				t.Setenv("PATH", only)
			}
			opts := append([]Option{WithExecutablePath(plannedBuild(t)), WithManagedDisplay()}, tc.opts...)
			_, err := Launch(context.Background(), opts...)
			if err == nil {
				t.Fatal("Launch succeeded")
			}
			if tc.want != nil && (!errors.Is(err, tc.want) || err.Error() != "camoufox: "+tc.message) {
				t.Errorf("Launch: %v, want %q", err, tc.message)
			}
			for _, s := range tc.contains {
				if !strings.Contains(err.Error(), s) {
					t.Errorf("Launch: %v, want it to name %s", err, s)
				}
			}
			if _, err := os.Stat(filepath.Join(dir, "pid")); !os.IsNotExist(err) {
				t.Errorf("an Xvfb was started (%v)", err)
			}
		})
	}
}
