package browser

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/internal/scratchcache"
)

// #886: the cache is shared with upstream's package, which launches whatever
// active_version names, so a library under its pin leaves that alone.

const (
	pairedDir   = "156.0.1-beta.33-aaaaaaaa"
	otherActive = `{"active_version":"browsers/lang315/157.0-beta.34-bbbbbbbb"}`
)

// pinLibrary stamps the library as released with lang315 156.0.1-beta.33.
func pinLibrary(t *testing.T) *Pin {
	t.Helper()
	old := rawPin
	t.Cleanup(func() { rawPin = old })
	rawPin = []byte(`{"tag":"v1","repo":"lang315/camoufox","repo_name":"lang315","version":"156.0.1","build":"beta.33"}`)
	pin, err := loadPin(rawPin)
	if err != nil {
		t.Fatal(err)
	}
	return pin
}

func writeConfig(t *testing.T, cache, config string) {
	t.Helper()
	if config == "" {
		return
	}
	if err := os.WriteFile(filepath.Join(cache, "config.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
}

func checkConfig(t *testing.T, cache, want string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(cache, "config.json"))
	if err != nil && !(os.IsNotExist(err) && want == "") {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("config.json is %q, want it left as %q", got, want)
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, e := range entries {
		found = append(found, e.Name())
	}
	sort.Strings(found)
	return found
}

func TestLaunchUnderThePinWritesNothing(t *testing.T) {
	for name, config := range map[string]string{"another is active": otherActive, "none is": "{}", "no config.json": ""} {
		t.Run(name, func(t *testing.T) {
			cache := scratchcache.Isolate(t)
			serveBuild(t) // a regression installs this one; it must not reach GitHub
			pinLibrary(t)
			paired := writeInstall(t, cache, "lang315", pairedDir, "156.0.1", "beta.33")
			writeInstall(t, cache, "lang315", "157.0-beta.34-bbbbbbbb", "157.0", "beta.34")
			writeConfig(t, cache, config)
			files := names(t, cache)

			got, err := ensure(t, &bytes.Buffer{})
			if err != nil || got != paired {
				t.Fatalf("Ensure: %s (%v), want the paired build %s", got, err, paired)
			}
			checkConfig(t, cache, config)
			if after := names(t, cache); !reflect.DeepEqual(after, files) { // no lock file either
				t.Errorf("the cache holds %v, want %v", after, files)
			}
		})
	}
}

func TestEnsureInstallsThePairedBuildAndLeavesConfigJSON(t *testing.T) {
	for name, config := range map[string]string{"another is active": otherActive, "none is": "{}", "no config.json": ""} {
		t.Run(name, func(t *testing.T) {
			cache := scratchcache.Isolate(t)
			gh, p := serveBuild(t)
			pinLibrary(t)
			writeInstall(t, cache, "lang315", "157.0-beta.34-bbbbbbbb", "157.0", "beta.34")
			writeConfig(t, cache, config)

			got, err := ensure(t, &bytes.Buffer{})
			want := filepath.Join(cache, "browsers", "lang315", "156.0.1-beta.33-"+gh.Digest[:8], ExecutableRel(p))
			if err != nil || got != want {
				t.Fatalf("Ensure: %s (%v), want %s", got, err, want)
			}
			checkConfig(t, cache, config)
		})
	}
}

// `fetch <version>` of a build that is not the paired one, both when it has to
// be downloaded and when install finds it already there.
func TestFetchUnderThePinLeavesConfigJSON(t *testing.T) {
	for name, installed := range map[string]bool{"a new build": false, "already installed": true} {
		for _, config := range []string{otherActive, "{}"} {
			t.Run(name+" "+config, func(t *testing.T) {
				cache := scratchcache.Isolate(t)
				gh, p := serveBuild(t)
				pin := pinLibrary(t)
				pin.Build = "beta.30" // so that the served beta.33 is not the paired build
				writeInstall(t, cache, "lang315", "156.0.1-beta.30-cccccccc", "156.0.1", "beta.30")
				writeInstall(t, cache, "lang315", "157.0-beta.34-bbbbbbbb", "157.0", "beta.34")
				dir := "156.0.1-beta.33-" + gh.Digest[:8]
				if installed {
					writeInstall(t, cache, "lang315", dir, "156.0.1", "beta.33")
				}
				writeConfig(t, cache, config)
				env := &Env{Cache: cache, Pin: pin, Platform: p, Out: io.Discard, Now: time.Now(),
					Confirm: func(string) (bool, error) { return true, nil }}

				if err := env.Fetch(context.Background(), "156.0.1-beta.33"); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Join(cache, "browsers", "lang315", dir, "version.json")); err != nil {
					t.Fatal(err)
				}
				checkConfig(t, cache, config)
			})
		}
	}
}

func TestCommandsShowThePairedBuildAsActive(t *testing.T) {
	cache := scratchcache.Isolate(t)
	pin := pinLibrary(t)
	writeInstall(t, cache, "lang315", pairedDir, "156.0.1", "beta.33")
	writeInstall(t, cache, "lang315", "157.0-beta.34-bbbbbbbb", "157.0", "beta.34")
	writeConfig(t, cache, otherActive)
	out := &bytes.Buffer{}
	env := &Env{Cache: cache, Pin: pin, Platform: host(t), Out: out, Now: time.Now()}
	run := func(command func() error) string {
		t.Helper()
		out.Reset()
		if err := command(); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}

	for _, line := range strings.Split(run(func() error { return env.List("installed", false) }), "\n") {
		if strings.Contains(line, "(active)") != strings.Contains(line, "beta.33") {
			t.Errorf("list marks the wrong build: %q", line)
		}
	}
	if got := run(env.Active); !strings.Contains(got, "beta.33 (paired with this release)") {
		t.Errorf("active: %q", got)
	}
	if got := run(func() error { return env.Version("test") }); !strings.Contains(got, "v156.0.1-beta.33") || strings.Contains(got, "v157.0-beta.34") {
		t.Errorf("version: %q", got)
	}
}

func TestSetUnderThePinStillWritesActiveVersion(t *testing.T) {
	for _, spec := range []string{"lang315/prerelease", "lang315/prerelease/157.0-beta.34"} {
		t.Run(spec, func(t *testing.T) {
			cache := scratchcache.Isolate(t)
			serveBuild(t)
			pin := pinLibrary(t)
			writeInstall(t, cache, "lang315", pairedDir, "156.0.1", "beta.33")
			other := writeInstall(t, cache, "lang315", "157.0-beta.34", "157.0", "beta.34")
			repoCache := `{"repos":[{"name":"lang315","repo":"lang315/camoufox","versions":[{"version":"157.0","build":"beta.34","url":"x","is_prerelease":true}]}]}`
			if err := os.WriteFile(filepath.Join(cache, "repo_cache.json"), []byte(repoCache), 0o644); err != nil {
				t.Fatal(err)
			}
			env := &Env{Cache: cache, Pin: pin, Platform: host(t), Out: io.Discard, Now: time.Now()}

			if err := env.Set(spec); err != nil {
				t.Fatal(err)
			}
			cfg, err := loadConfig(context.Background(), cache)
			if err != nil || cfg.str("active_version") != "browsers/lang315/157.0-beta.34" {
				t.Fatalf("active_version %q (%v)", cfg.str("active_version"), err)
			}
			if got, err := ensure(t, &bytes.Buffer{}); err != nil || got != other {
				t.Errorf("Ensure: %s (%v), want the chosen build %s", got, err, other)
			}
		})
	}
}
