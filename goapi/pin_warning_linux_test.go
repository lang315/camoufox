package camoufox

import (
	"bytes"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// #796: a pin the kernel refuses is a leak warning, once, and the browser still
// starts. Nothing to narrow is silent.
func TestARefusedPinWarnsOnce(t *testing.T) {
	refused := errors.New("operation not permitted")
	eight := func(_ int, set *unix.CPUSet) error {
		set.Zero()
		for c := range 8 {
			set.Set(c)
		}
		return nil
	}
	takes := func(int, *unix.CPUSet) error { return nil }
	refuse := func(int, *unix.CPUSet) error { return refused }
	for _, c := range []struct {
		name     string
		count    int
		get, set func(int, *unix.CPUSet) error
		warns    int
	}{
		{"the change is refused", 2, eight, refuse, 1},
		{"the cores cannot be read", 2, refuse, takes, 1},
		{"the pin takes", 2, eight, takes, 0},
		{"nothing to narrow", 8, eight, refuse, 0},
		{"no pin asked for", 0, refuse, refuse, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			var w bytes.Buffer
			oldGet, oldSet, oldW := schedGetaffinity, schedSetaffinity, pinWarnings
			t.Cleanup(func() { schedGetaffinity, schedSetaffinity, pinWarnings = oldGet, oldSet, oldW })
			schedGetaffinity, schedSetaffinity, pinWarnings = c.get, c.set, &w

			cmd := exec.Command("true")
			if err := startPinned(cmd, c.count); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err != nil {
				t.Fatal(err)
			}
			out := w.String()
			if got := strings.Count(out, "LeakWarning"); got != c.warns {
				t.Fatalf("%d warnings, want %d: %q", got, c.warns, out)
			}
			if c.warns == 1 && (!strings.Contains(out, "operation not permitted") ||
				!strings.Contains(out, "measure more cores than navigator.hardwareConcurrency claims") ||
				strings.ContainsAny(out, "{}")) {
				t.Errorf("warning %q", out)
			}
		})
	}
}
