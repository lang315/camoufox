package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/lang315/camoufox/goapi/internal/scratchcache"
)

// writeInstall lays out a build under browsers/ as install does, with a
// launchable executable, and returns its executable.
func writeInstall(t *testing.T, cache, repo, folder, version, build string) string {
	t.Helper()
	dir := filepath.Join(cache, "browsers", repo, folder)
	exe := filepath.Join(dir, ExecutableRel(host(t)))
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("browser"), 0o755); err != nil {
		t.Fatal(err)
	}
	meta := `{"version":"` + version + `","build":"` + build + `","prerelease":true}`
	if err := os.WriteFile(filepath.Join(dir, "version.json"), []byte(meta), 0o644); err != nil {
		t.Fatal(err)
	}
	return exe
}

// #594: `camoufox set lang315/prerelease/156.0.1-beta.30` wrote this config.json
// (python's _set_pinned) while a newer build was installed. A launch runs the
// pinned build, not the newest.
func TestEnsureRunsTheBuildConfigJSONPins(t *testing.T) {
	cache := scratchcache.Isolate(t)
	serveBuild(t) // a regression installs this one; it must not reach GitHub
	pinned := writeInstall(t, cache, "lang315", "156.0.1-beta.30-aaaaaaaa", "156.0.1", "beta.30")
	writeInstall(t, cache, "lang315", "156.0.1-beta.33-bbbbbbbb", "156.0.1", "beta.33")
	config := `{
  "channel": "lang315/prerelease",
  "pinned": "156.0.1-beta.30",
  "active_version": "browsers/lang315/156.0.1-beta.30-aaaaaaaa"
}`
	if err := os.WriteFile(filepath.Join(cache, "config.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ensure(t, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if got != pinned {
		t.Errorf("Ensure ran %s, want the pinned build %s", got, pinned)
	}
}

// #594: activePath chooses, and writes back, what multiversion.get_active_path
// does (ci/tests/test_goapi_browser_active_vectors.py).
func TestActivePathMatchesPythonlib(t *testing.T) {
	old := halfWrittenWait
	halfWrittenWait = 0 // the broken files here stay broken
	t.Cleanup(func() { halfWrittenWait = old })
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "browser-active-vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Cases []struct {
			Installs [][3]*string
			Pin      *struct {
				RepoName string `json:"repo_name"`
				Version  string
				Build    string
			}
			Config *string
			Want   struct {
				Active *string
				Config json.RawMessage
			}
		}
	}
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Cases) == 0 {
		t.Fatal("no vectors")
	}
	for i, c := range v.Cases {
		cache := scratchcache.Isolate(t)
		for _, in := range c.Installs {
			dir := filepath.Join(cache, "browsers", *in[0], *in[1])
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if in[2] != nil {
				if err := os.WriteFile(filepath.Join(dir, "version.json"), []byte(*in[2]), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
		if c.Config != nil {
			if err := os.MkdirAll(cache, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(cache, "config.json"), []byte(*c.Config), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		var pin *Pin
		if c.Pin != nil {
			pin = &Pin{RepoName: c.Pin.RepoName, Version: c.Pin.Version, Build: c.Pin.Build}
		}
		what := fmt.Sprintf("case %d (installs %d, pin %+v, config %q)", i, len(c.Installs), c.Pin, orNil(c.Config))
		dir, err := activePath(context.Background(), cache, pin, io.Discard)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		active := ""
		if dir != "" {
			rel, _ := filepath.Rel(cache, dir)
			active = filepath.ToSlash(rel)
		}
		if want := orNil(c.Want.Active); active != want {
			t.Errorf("%s: active %q, want %q", what, active, want)
		}
		var got any
		after, err := os.ReadFile(filepath.Join(cache, "config.json"))
		if err == nil && (c.Config == nil || string(after) != *c.Config) {
			dec := json.NewDecoder(bytes.NewReader(after))
			dec.UseNumber()
			if err := dec.Decode(&got); err != nil {
				t.Fatalf("%s: config.json is not JSON: %v", what, err)
			}
		}
		if want := normalize(t, c.Want.Config); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: config.json %v, want %v", what, got, want)
		}
	}
}

func orNil(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// normalize reads a vector's config through the decoder the code under test uses,
// so a number is compared as written.
func normalize(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}
