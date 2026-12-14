package camoufox

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// needPrograms skips without the programs on PATH, and fails in CI, where a
// skip reads as green.
func needPrograms(t *testing.T, programs ...string) {
	t.Helper()
	for _, p := range programs {
		if _, err := exec.LookPath(p); err != nil {
			if os.Getenv("CI") != "" {
				t.Fatalf("test prerequisite missing in CI: %v", err)
			}
			t.Skip(err)
		}
	}
}

// running is whether pid is alive; a zombie its new parent has yet to reap is not.
func running(pid int) bool {
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	return err == nil && !strings.HasPrefix(string(stat[strings.LastIndexByte(string(stat), ')')+1:]), " Z")
}

func x11Files(number int) []string {
	n := strconv.Itoa(number)
	return []string{"/tmp/.X" + n + "-lock", "/tmp/.X11-unix/X" + n}
}

// onEndingThread runs fn on a goroutine locked to a thread that ends when the
// goroutine returns.
func onEndingThread(fn func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		if unix.Gettid() == os.Getpid() {
			// The main thread never ends: hold it, so the next goroutine takes another.
			defer runtime.UnlockOSThread()
			onEndingThread(fn)
			return
		}
		fn() // returning while locked ends the thread
	}()
	<-done
}

// The parent-death signal fires when the thread that spawned a process ends. A
// caller may launch from a goroutine whose thread then ends, so the display
// must not be a child of it. The control process is, and its death by that
// signal shows the thread ended; a display that got the signal too is past
// answering.
func TestVirtualDisplayOutlivesItsCallersThread(t *testing.T) {
	needPrograms(t, "setpriv")
	dir := t.TempDir()
	ping, pong := filepath.Join(dir, "ping"), filepath.Join(dir, "pong")
	pipes := map[string]*os.File{}
	for _, path := range []string{ping, pong} {
		if err := unix.Mkfifo(path, 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(path, os.O_RDWR, 0) // so that opening it never blocks
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		pipes[path] = f
	}
	writeScript(t, filepath.Join(dir, "Xvfb"), fmt.Sprintf("#!/bin/sh\necho 99 >&3\nexec cat < %q > %q\n", ping, pong))
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	old := x11Dir
	x11Dir = dir
	t.Cleanup(func() { x11Dir = old })

	var d *virtualDisplay
	var control *exec.Cmd
	var err error
	onEndingThread(func() {
		if d, err = startVirtualDisplay(context.Background(), false); err != nil {
			return
		}
		control = exec.Command("setpriv", "--pdeathsig", "TERM", "sh", "-c", "echo ready; exec sleep 60")
		var out io.ReadCloser
		if out, err = control.StdoutPipe(); err != nil {
			return
		}
		if err = control.Start(); err == nil {
			// The signal is set up once setpriv has run the shell.
			_, err = bufio.NewReader(out).ReadString('\n')
		}
	})
	defer d.kill()
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- control.Wait() }()
	select {
	case err = <-ended:
	case <-time.After(10 * time.Second):
		_ = control.Process.Kill()
		t.Fatal("the control process got no signal: the thread did not end")
	}
	if status, ok := control.ProcessState.Sys().(syscall.WaitStatus); !ok || status.Signal() != syscall.SIGTERM {
		t.Fatalf("the control process ended with %v, not by the parent-death signal", err)
	}

	if _, err := pipes[ping].WriteString("ping\n"); err != nil {
		t.Fatal(err)
	}
	if err := pipes[pong].SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if got, err := bufio.NewReader(pipes[pong]).ReadString('\n'); got != "ping\n" {
		t.Fatalf("the display did not answer (%q, %v): it died with its caller's thread", got, err)
	}
}

// The real Xvfb: it claims a display, and kill leaves no process, lock or socket.
func TestVirtualDisplayStartsAndStopsXvfb(t *testing.T) {
	needPrograms(t, "Xvfb", "setpriv")
	d, err := startVirtualDisplay(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer d.kill()
	pid := d.cmd.Process.Pid
	if !running(pid) {
		t.Fatalf("Xvfb %d is not running", pid)
	}
	// An Xvfb started with -displayfd takes no lock file, only the socket.
	if _, err := os.Stat(x11Files(d.number)[1]); err != nil {
		t.Errorf("display %s: %v", d.name(), err)
	}
	d.kill()
	if err := syscall.Kill(pid, 0); err != syscall.ESRCH {
		t.Errorf("Xvfb %d is still there: kill(pid, 0) = %v", pid, err)
	}
	for _, path := range x11Files(d.number) {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s is left behind (%v)", path, err)
		}
	}
}

// Displays started at once each get their own number, the one -displayfd
// reported, and every one stops.
func TestVirtualDisplaysStartedAtOnce(t *testing.T) {
	needPrograms(t, "Xvfb", "setpriv")
	displays := make([]*virtualDisplay, 20)
	var wg sync.WaitGroup
	for i := range displays {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var err error
			if displays[i], err = startVirtualDisplay(context.Background(), false); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	taken := map[int]bool{}
	for _, d := range displays {
		if d == nil {
			continue
		}
		defer d.kill()
		if taken[d.number] {
			t.Errorf("display %s was reported twice", d.name())
		}
		taken[d.number] = true
		if _, err := os.Stat(x11Files(d.number)[1]); err != nil {
			t.Errorf("display %s: %v", d.name(), err)
		}
	}
	for _, d := range displays {
		if d == nil {
			continue
		}
		d.kill()
		if err := syscall.Kill(d.cmd.Process.Pid, 0); err != syscall.ESRCH {
			t.Errorf("display %s: kill(pid, 0) = %v", d.name(), err)
		}
		if _, err := os.Stat(x11Files(d.number)[1]); !os.IsNotExist(err) {
			t.Errorf("display %s: its socket is left behind (%v)", d.name(), err)
		}
	}
	next, err := startVirtualDisplay(context.Background(), false)
	if err != nil {
		t.Fatalf("after %d displays stopped: %v", len(displays), err)
	}
	next.kill()
}

// A SIGKILLed launcher reaches no kill(), so the kernel stops Xvfb, which then
// removes its own lock and socket. The launcher is this test binary, run again.
func TestVirtualDisplayDiesWithItsLauncher(t *testing.T) {
	if os.Getenv("CAMOUFOX_TEST_DISPLAY_LAUNCHER") != "" {
		d, err := startVirtualDisplay(context.Background(), false)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Println("display", d.number, d.cmd.Process.Pid)
		time.Sleep(time.Minute)
		return
	}
	needPrograms(t, "Xvfb", "setpriv")
	launcher := exec.Command(os.Args[0], "-test.run=^TestVirtualDisplayDiesWithItsLauncher$")
	// TMPDIR: the killed launcher leaves its TestMain directory behind.
	launcher.Env = append(os.Environ(), "CAMOUFOX_TEST_DISPLAY_LAUNCHER=1", "TMPDIR="+t.TempDir())
	out, err := launcher.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := launcher.Start(); err != nil {
		t.Fatal(err)
	}
	var number, pid int
	line, err := bufio.NewReader(out).ReadString('\n')
	if err == nil {
		_, err = fmt.Sscanf(line, "display %d %d", &number, &pid)
	}
	_ = launcher.Process.Kill()
	_ = launcher.Wait()
	if err != nil {
		t.Fatalf("the launcher reported %q: %v", line, err)
	}

	left := func() (left []string) {
		if running(pid) {
			left = append(left, "Xvfb")
		}
		for _, path := range x11Files(number) {
			if _, err := os.Stat(path); err == nil {
				left = append(left, path)
			}
		}
		return left
	}
	for deadline := time.Now().Add(15 * time.Second); len(left()) > 0 && time.Now().Before(deadline); {
		time.Sleep(25 * time.Millisecond)
	}
	if got := left(); len(got) > 0 {
		t.Errorf("%v outlived the SIGKILLed launcher of :%d", got, number)
	}
}
