package camoufox

import (
	"context"
	"io"
	"path/filepath"
	"testing"
)

// #622: with no WithExecutablePath, a launch uses the binary
// CAMOUFOX_EXECUTABLE_PATH names, as Python and TypeScript do. A blank value
// is as good as unset, and an explicit path wins.
func TestLaunchReadsExecutablePathFromEnv(t *testing.T) {
	t.Cleanup(SetHostGPU("", ""))   // the build is never run
	real := func(p string) string { // planLaunch resolves symlinks, and macOS temp dirs are one
		r, err := filepath.EvalSymlinks(p)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	envExe, optExe := plannedBuild(t), plannedBuild(t)
	for name, tc := range map[string]struct {
		env  string
		opts []Option
		want string
		fail bool
	}{
		"env":    {env: envExe, want: real(envExe)},
		"padded": {env: "  " + envExe + "\n", want: real(envExe)},
		"option": {env: envExe, opts: []Option{WithExecutablePath(optExe)}, want: real(optExe)},
		"blank":  {env: "   ", fail: true},
		"unset":  {env: "", fail: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("CAMOUFOX_EXECUTABLE_PATH", tc.env)
			lc := newLaunchConfig(append(tc.opts, WithHeadless(true), WithOS("macos"))...)
			if lc.executablePath == "" {
				if !tc.fail {
					t.Fatal("executable path not read from CAMOUFOX_EXECUTABLE_PATH")
				}
				return
			}
			if tc.fail {
				t.Fatalf("executable path %q, want none", lc.executablePath)
			}
			if _, err := planLaunch(context.Background(), lc, "macos", io.Discard); err != nil {
				t.Fatal(err)
			}
			if lc.executablePath != tc.want {
				t.Errorf("planned %q, want %q", lc.executablePath, tc.want)
			}
		})
	}
}
