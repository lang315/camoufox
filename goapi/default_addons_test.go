package camoufox

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// planWithBundle plans a launch of a fake build that bundles UBO under
// addons/UBO when bundled, and returns the addons it loads and what it warned.
func planWithBundle(t *testing.T, bundled bool, opts ...Option) (addons []string, ubo, warned string) {
	t.Helper()
	exe, _ := fakeBundle(t)
	exe = ExeName(exe)
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(exe)) // planLaunch resolves the executable's symlinks
	if err != nil {
		t.Fatal(err)
	}
	ubo = filepath.Join(dir, "addons", "UBO")
	copyProperties(t, dir)
	if bundled {
		writeFile(t, filepath.Join(ubo, "manifest.json"), "{}")
	}
	t.Cleanup(SetHostGPU("", ""))
	lc := newLaunchConfig(append([]Option{WithExecutablePath(exe), WithFirefoxVersion("159"), WithOS("linux"),
		WithNoFingerprint()}, opts...)...)
	var warn bytes.Buffer
	p, err := planLaunch(context.Background(), lc, "linux", &warn)
	if err != nil {
		t.Fatal(err)
	}
	return p.cfg.Addons, ubo, warn.String()
}

// #856: stock Firefox has no ad blocker, and a page can see one.
func TestALaunchHasNoUBlockUnlessAsked(t *testing.T) {
	for _, bundled := range []bool{true, false} {
		got, _, warned := planWithBundle(t, bundled)
		if len(got) != 0 || strings.Contains(warned, "RuntimeWarning") {
			t.Errorf("bundled %v: addons %q, warnings %q: want none of either", bundled, got, warned)
		}
	}
}

// #589: WithUBlock loads the bundled copy after the caller's addons, as
// add_default_addons does.
func TestWithUBlockLoadsTheBundledCopy(t *testing.T) {
	custom := t.TempDir()
	writeFile(t, filepath.Join(custom, "manifest.json"), "{}")
	got, ubo, _ := planWithBundle(t, true, WithAddons(custom), WithUBlock())
	if want := []string{custom, ubo}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("addons %q, want %q", got, want)
	}
}

// A build that bundles none still launches, with the warning Python gives.
func TestABuildWithoutUBlockWarns(t *testing.T) {
	got, ubo, warned := planWithBundle(t, false, WithUBlock())
	if len(got) != 0 {
		t.Errorf("addons %q, want none", got)
	}
	if want := strings.NewReplacer("{addon}", "UBO", "{path}", ubo).Replace(goapiNames.Replace(warningTexts["addon_not_bundled"])); !strings.Contains(warned, want) {
		t.Errorf("warnings %q lack %q", warned, want)
	}
}

// WithExcludeAddons leaves a bundled addon out, with no warning for its absence.
func TestExcludedDefaultAddonsAreLeftOut(t *testing.T) {
	got, _, warned := planWithBundle(t, false, WithUBlock(), WithExcludeAddons(UBO))
	if len(got) != 0 || strings.Contains(warned, "RuntimeWarning") {
		t.Errorf("addons %q, warnings %q: want none of either", got, warned)
	}
	got, ubo, _ := planWithBundle(t, true, WithUBlock(), WithExcludeAddons(UBO))
	if len(got) != 0 {
		t.Errorf("addons %q from %s, want none", got, ubo)
	}
}
