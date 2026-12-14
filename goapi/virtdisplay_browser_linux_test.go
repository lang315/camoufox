package camoufox_test

import (
	"context"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi"
)

// #588: the launch starts an Xvfb, runs a headful browser on it, and Close
// stops it.
func TestManagedDisplayRunsAHeadfulBrowserAndStopsWithIt(t *testing.T) {
	bin := browserBinary(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	b, err := camoufox.Launch(ctx, camoufox.WithExecutablePath(bin), camoufox.WithManagedDisplay())
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	pid, number := camoufox.ManagedDisplay(b)
	display := ":" + strconv.Itoa(number)
	if display == os.Getenv("DISPLAY") {
		t.Fatalf("the managed display is the test's own, %s", display)
	}
	proc := "/proc/" + strconv.Itoa(camoufox.BrowserPID(b)) + "/"
	for file, check := range map[string]func([]string) bool{
		"environ": func(env []string) bool { return slices.Contains(env, "DISPLAY="+display) },
		"cmdline": func(args []string) bool { return !slices.Contains(args, "--headless") },
	} {
		data, err := os.ReadFile(proc + file)
		if err != nil {
			t.Fatal(err)
		}
		if !check(strings.Split(string(data), "\x00")) {
			t.Errorf("the browser's %s does not fit a headful browser on %s", file, display)
		}
	}
	page, err := b.DefaultContext().NewPage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := page.Goto(ctx, "data:text/html,<title>managed</title>"); err != nil {
		t.Fatal(err)
	}
	if title, err := page.Evaluate(ctx, "document.title"); err != nil || title != "managed" {
		t.Errorf("document.title = %v, %v", title, err)
	}

	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, 0); err != syscall.ESRCH {
		t.Errorf("Xvfb %d is still there: kill(pid, 0) = %v", pid, err)
	}
	for _, path := range []string{"/tmp/.X" + strconv.Itoa(number) + "-lock", "/tmp/.X11-unix/X" + strconv.Itoa(number)} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s is left behind (%v)", path, err)
		}
	}
}
