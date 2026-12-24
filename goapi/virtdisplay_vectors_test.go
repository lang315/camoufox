//go:build !windows

package camoufox

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// #588: the Xvfb arguments, the two variables and the errors are pythonlib's
// (ci/tests/test_goapi_virtual_display_vectors.py).
func TestVirtualDisplayMatchesPythonlib(t *testing.T) {
	type failure struct{ Error, Message string }
	var vectors struct {
		Args []struct {
			Composite *string
			Args      []string
		}
		Screens []struct {
			Size   *string
			Screen string
			failure
		}
		Errors   map[string]failure
		Readonly struct {
			First, Last int
			Tail        int     `json:"stderr_tail_bytes"`
			GPU         failure `json:"gpu"`
			NoneFree    failure `json:"none free"`
		}
		TimeoutS float64 `json:"timeout_s"`
		ReapS    float64 `json:"reap_timeout_s"`
	}
	data, err := os.ReadFile("testdata/virtual-display-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &vectors); err != nil {
		t.Fatal(err)
	}
	setenv := func(name string, value *string) {
		t.Setenv(name, "")
		if value == nil {
			os.Unsetenv(name)
		} else {
			os.Setenv(name, *value)
		}
	}
	setenv("CAMOUFOX_VIRTUAL_DISPLAY_SIZE", nil)
	for _, c := range vectors.Args {
		setenv("CAMOUFOX_VIRTUAL_DISPLAY_COMPOSITE", c.Composite)
		if got := xvfbArgs(defaultScreen); !slices.Equal(got, c.Args) {
			t.Errorf("composite %v: args %q, want %q", envText(c.Composite), got, c.Args)
		}
	}
	exceptions := map[string]error{
		"CannotFindXvfb":             ErrCannotFindXvfb,
		"VirtualDisplayNotSupported": ErrVirtualDisplayNotSupported,
	}
	check := func(what string, err error, want failure) {
		if !errors.Is(err, exceptions[want.Error]) || err.Error() != "camoufox: "+want.Message {
			t.Errorf("%s: %v, want %s %q", what, err, want.Error, want.Message)
		}
	}
	for _, c := range vectors.Screens {
		setenv("CAMOUFOX_VIRTUAL_DISPLAY_SIZE", c.Size)
		got, err := resolveScreen()
		if c.Error != "" {
			check("size "+envText(c.Size), err, c.failure)
		} else if err != nil || got != c.Screen {
			t.Errorf("size %q: (%q, %v), want %q", envText(c.Size), got, err, c.Screen)
		}
	}
	setenv("CAMOUFOX_VIRTUAL_DISPLAY_SIZE", nil)
	if len(vectors.Errors) != 3 {
		t.Fatalf("vectors name %d errors, want 3", len(vectors.Errors))
	}
	for name, want := range vectors.Errors {
		old := displayHostOS
		displayHostOS = "linux"
		dir := t.TempDir()
		switch name {
		case "not Linux":
			displayHostOS = "macos"
		case "no setpriv":
			writeScript(t, dir+"/Xvfb", "#!/bin/sh\n")
		}
		t.Setenv("PATH", dir)
		_, err := startVirtualDisplay(t.Context(), false)
		check(name, err, want)
		displayHostOS = old
	}
	ro := vectors.Readonly
	if ro.First != firstReadonlyDisplay || ro.Last != lastReadonlyDisplay || ro.Tail != stderrTailBytes {
		t.Errorf("read-only range %d-%d, tail %d, want %+v", firstReadonlyDisplay, lastReadonlyDisplay, stderrTailBytes, ro)
	}
	dir := readOnlyX11(t, "")
	oldAccess := dirAccess
	dirAccess = func(string) error { return syscall.EROFS }
	t.Cleanup(func() { dirAccess = oldAccess })
	_, err = startGPUDisplay(t.Context(), gpuDevice{}, false, true)
	if !errors.Is(err, ErrCannotExecuteXorg) || err.Error() != "camoufox: "+ro.GPU.Message {
		t.Errorf("gpu: %v, want %q", err, ro.GPU.Message)
	}
	for n := ro.First; n <= ro.Last; n++ {
		writeScript(t, filepath.Join(dir, ".X"+strconv.Itoa(n)+"-lock"), "")
	}
	_, err = startVirtualDisplay(t.Context(), false)
	if !errors.Is(err, ErrCannotExecuteXvfb) || err.Error() != "camoufox: "+ro.NoneFree.Message {
		t.Errorf("none free: %v, want %q", err, ro.NoneFree.Message)
	}
	if want := time.Duration(vectors.TimeoutS * float64(time.Second)); displayfdTimeout != want {
		t.Errorf("displayfd timeout %v, want %v", displayfdTimeout, want)
	}
	if want := time.Duration(vectors.ReapS * float64(time.Second)); exitReapTimeout != want {
		t.Errorf("exit reap timeout %v, want %v", exitReapTimeout, want)
	}
}

// envText prints an unset variable apart from an empty one.
func envText(s *string) string {
	if s == nil {
		return "<unset>"
	}
	return *s
}
