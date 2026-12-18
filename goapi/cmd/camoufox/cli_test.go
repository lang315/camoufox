package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/internal/fakegithub"
	"github.com/lang315/camoufox/goapi/internal/scratchcache"
	"github.com/lang315/camoufox/goapi/pkg/browser"
)

// execCLI runs the command line against the scratch cache and returns what it
// printed, with both streams in one, and its exit status.
func execCLI(t *testing.T, stdin string, args ...string) (string, int) {
	t.Helper()
	var out bytes.Buffer
	code := run(args, strings.NewReader(stdin), &out, &out)
	return out.String(), code
}

// serveBuild serves a release holding one build for this host, and returns its sha256.
func serveBuild(t *testing.T, build string) string {
	t.Helper()
	p, err := browser.HostPlatform(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	zip := fakegithub.Zip(map[string]string{browser.ExecutableRel(p): "browser"})
	return fakegithub.Start(t, "camoufox-156.0.1-"+build+"-"+p.OS+"."+p.Arch+".zip", zip).Digest
}

func TestFetchListActiveRemove(t *testing.T) {
	cache := scratchcache.Isolate(t)
	sha := serveBuild(t, "beta.33")

	out, code := execCLI(t, "", "fetch")
	if code != 0 || !strings.Contains(out, "Fetching Camoufox v156.0.1-beta.33...") {
		t.Fatalf("fetch: %d\n%s", code, out)
	}
	folder := filepath.Join(cache, "browsers", "lang315", "156.0.1-beta.33-"+sha[:8])
	if _, err := os.Stat(filepath.Join(folder, "version.json")); err != nil {
		t.Fatal(err)
	}
	if out, _ := execCLI(t, "", "fetch"); !strings.Contains(out, "Camoufox binaries up to date!\nCurrent version: v156.0.1-beta.33\n") {
		t.Errorf("a second fetch:\n%s", out)
	}
	if out, _ := execCLI(t, "", "active"); out != "lang315/stable/156.0.1-beta.33 ("+sha[:8]+")\n" {
		t.Errorf("active: %q", out)
	}
	if out, _ := execCLI(t, "", "path"); out != cache+"\n" {
		t.Errorf("path: %q, want the cache %s", out, cache)
	}
	if out, _ := execCLI(t, "", "list"); !strings.Contains(out, "lang315/\n    └── v156.0.1-beta.33 (stable) (") || !strings.Contains(out, "(active)") {
		t.Errorf("list:\n%s", out)
	}
	out, code = execCLI(t, "", "version")
	for _, row := range []string{`Current browser +v156\.0\.1-beta\.33\n`, `Installed +Yes\n`, `Latest in lang315/stable\? +Yes\n`} {
		if !regexp.MustCompile(row).MatchString(out) {
			t.Errorf("version has no row %s (exit %d):\n%s", row, code, out)
		}
	}

	// Declining the question removes nothing.
	if out, code := execCLI(t, "n\n", "remove", "beta.33"); code != 0 || !strings.Contains(out, "Remove lang315/stable/156.0.1-beta.33? [y/N]: ") {
		t.Errorf("remove, declined: %d\n%s", code, out)
	}
	if _, err := os.Stat(folder); err != nil {
		t.Errorf("the build was removed after a no: %v", err)
	}
	// An input that ends unanswered aborts, as click does: remove does not catch it.
	if out, code := execCLI(t, "", "remove", "beta.33"); code != 1 || !strings.HasSuffix(out, "[y/N]: Aborted.\n") {
		t.Errorf("remove, input at its end: %d\n%s", code, out)
	}
	if _, err := os.Stat(folder); err != nil {
		t.Errorf("the build was removed after an abort: %v", err)
	}
	if out, code := execCLI(t, "maybe\nyes\n", "remove", "beta.33"); code != 0 ||
		!strings.Contains(out, "[y/N]: Error: invalid input\nRemove lang315/stable/156.0.1-beta.33? [y/N]: Removing: ") ||
		!strings.HasSuffix(out, "Removed lang315/stable/156.0.1-beta.33\n") {
		t.Errorf("remove, answered after an invalid input: %d\n%s", code, out)
	}
	if _, err := os.Stat(folder); err == nil {
		t.Error("the build is still there")
	}
}

// Without a build, remove empties the whole cache directory, after asking
// (__main__.remove).
func TestRemoveWithoutABuildEmptiesTheCache(t *testing.T) {
	cache := scratchcache.Isolate(t)
	serveBuild(t, "beta.33")
	if out, code := execCLI(t, "", "fetch"); code != 0 {
		t.Fatalf("fetch: %d\n%s", code, out)
	}
	question := "Remove the camoufox data directory (" + cache + ")? [y/N]: "
	for _, stdin := range []string{"n\n", "\n"} {
		if out, code := execCLI(t, stdin, "remove"); code != 0 || out != question {
			t.Errorf("remove answered %q: %d\n%s", stdin, code, out)
		}
	}
	if out, code := execCLI(t, "", "remove"); code != 1 || out != question+"Aborted.\n" {
		t.Errorf("remove at the end of its input: %d\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(cache, "config.json")); err != nil {
		t.Fatalf("config.json went before the answer was yes: %v", err)
	}
	if out, code := execCLI(t, "y\n", "remove"); code != 0 || out != question+"Removed camoufox data directory.\n" {
		t.Errorf("remove answered y: %d\n%s", code, out)
	}
	if _, err := os.Stat(cache); err == nil {
		t.Error("the cache directory is still there")
	}
	if out, code := execCLI(t, "", "remove", "-y"); code != 0 || out != "Nothing to remove.\n" {
		t.Errorf("remove of nothing: %d\n%s", code, out)
	}
}

// A prerelease build asks first, and the answer decides (CamoufoxUpdate.update).
func TestFetchOfAPrereleaseAsks(t *testing.T) {
	cache := scratchcache.Isolate(t)
	sha := serveBuild(t, "alpha.1")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "config.json"), []byte(`{"channel": "lang315/prerelease"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(cache, "browsers", "lang315", "156.0.1-alpha.1-"+sha[:8])

	for _, stdin := range []string{"n\n", "\n", ""} {
		out, code := execCLI(t, stdin, "fetch")
		if code != 1 || !strings.Contains(out, "Warning: v156.0.1-alpha.1 is a prerelease version!\nContinue with prerelease installation? [y/N]: ") ||
			!strings.HasSuffix(out, "Installation cancelled.\n") {
			t.Errorf("fetch answered %q: %d\n%s", stdin, code, out)
		}
		if _, err := os.Stat(folder); err == nil {
			t.Fatalf("installed after %q", stdin)
		}
	}
	if out, code := execCLI(t, "y\n", "fetch"); code != 0 {
		t.Fatalf("fetch answered y: %d\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(folder, "version.json")); err != nil {
		t.Error(err)
	}
}

func TestUsageErrors(t *testing.T) {
	scratchcache.Isolate(t)
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "Usage: camoufox <command>"},
		{[]string{"frobnicate"}, `unknown command "frobnicate"`},
		{[]string{"set"}, "`camoufox list`"},
		{[]string{"set", "--geoip"}, "flag provided but not defined: -geoip"},
		{[]string{"list", "everything"}, `invalid value "everything" for --mode`},
		{[]string{"sync", "--spoof-os", "beos"}, `invalid value "beos" for --spoof-os`},
		{[]string{"path", "extra"}, "takes at most 0 argument(s)"},
	} {
		out, code := execCLI(t, "", c.args...)
		if code != 2 || !strings.Contains(out, c.want) {
			t.Errorf("%v: exit %d, want 2 with %q:\n%s", c.args, code, c.want, out)
		}
	}
	if out, code := execCLI(t, "", "--help"); code != 0 || !strings.HasPrefix(out, "Usage: camoufox") {
		t.Errorf("--help: %d\n%s", code, out)
	}
}

// A failure is on stderr, with status 1: a script sees it without parsing stdout.
func TestFailuresAreOnStderr(t *testing.T) {
	scratchcache.Isolate(t)
	var stdout, stderr bytes.Buffer
	code := run([]string{"fetch", "a/b/c/d"}, strings.NewReader(""), &stdout, &stderr)
	if code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "Format: version-build") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

// The GPU commands print the root package's output (gpu_display_vectors_test.go
// holds it to pythonlib's); a selector no host has is refused as the launch does.
func TestGPUCommandsRefuseAnUnknownGPU(t *testing.T) {
	scratchcache.Isolate(t)
	for _, name := range []string{"gpu-setup", "gpu-xorg-config"} {
		var stdout, stderr bytes.Buffer
		code := run([]string{name, "no-such-gpu-9f3a"}, strings.NewReader(""), &stdout, &stderr)
		if code != 1 || stdout.Len() != 0 || !strings.HasPrefix(stderr.String(), "Error: camoufox: virtual-gpu: ") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", name, code, stdout.String(), stderr.String())
		}
	}
}

// Written for ci/tests/test_goapi_cli_layout.py, which reads what this leaves
// in the home directory it names with pythonlib, after each set of commands it
// asks for. Not a test of its own.
func TestCommandsForPython(t *testing.T) {
	home := os.Getenv("CAMOUFOX_LAYOUT_HOME")
	if home == "" {
		t.Skip("run by ci/tests/test_goapi_cli_layout.py, which sets CAMOUFOX_LAYOUT_HOME")
	}
	if err := scratchcache.InTempDir(home); err != nil {
		t.Fatalf("CAMOUFOX_LAYOUT_HOME: %v", err)
	}
	if _, err := scratchcache.Point(home, t.Setenv); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CACHE_HOME", "") // blank is unset to platformdirs too: ~/.cache
	if _, err := scratchcache.Check(home); err != nil {
		t.Fatal(err)
	}
	var commands [][]string
	if err := json.Unmarshal([]byte(os.Getenv("CAMOUFOX_LAYOUT_COMMANDS")), &commands); err != nil {
		t.Fatalf("CAMOUFOX_LAYOUT_COMMANDS: %v", err)
	}
	serveBuild(t, "beta.33")
	var out bytes.Buffer
	env, err := browser.NewEnv(&out, confirmer(strings.NewReader(""), &out))
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("CAMOUFOX_LAYOUT_PIN") != "" { // a release of the library that pairs with this build
		env.Pin = &browser.Pin{Tag: "v156.0.1-beta.33", RepoName: "lang315", Version: "156.0.1", Build: "beta.33"}
	}
	for _, args := range commands {
		out.Reset()
		if code := runWith(env, args, &out, &out); code != 0 {
			t.Fatalf("%v: %d\n%s", args, code, out.String())
		}
	}
}
