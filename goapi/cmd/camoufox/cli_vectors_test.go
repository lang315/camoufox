package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/internal/fakegithub"
	"github.com/lang315/camoufox/goapi/pkg/browser"
)

// #594: every command prints and writes what pythonlib's `camoufox` does
// (ci/tests/test_goapi_browser_cli_vectors.py), over the same cache and the
// same GitHub.
type github struct {
	Releases  map[string]json.RawMessage `json:"releases"`
	Tags      map[string]json.RawMessage `json:"tags"`
	Manifests map[string]json.RawMessage `json:"manifests"`
}

type cliState struct {
	Installs  []string `json:"installs"`
	Config    string   `json:"config"`
	RepoCache bool     `json:"repo_cache"`
	Geoip     string   `json:"geoip"`
	CacheDir  string   `json:"cache_dir"` // "empty" has no compatibility flag, "missing" no directory at all
	Pin       *struct {
		Tag      string `json:"tag"`
		RepoName string `json:"repo_name"`
		Version  string `json:"version"`
		Build    string `json:"build"`
	} `json:"pin"`
	Github *github `json:"github"`
}

type cliVectors struct {
	States    []cliState            `json:"states"`
	Installs  map[string][3]*string `json:"installs"`
	Configs   map[string]*string    `json:"configs"`
	RepoCache json.RawMessage       `json:"repo_cache"`
	Github    github                `json:"github"`
	Cases     []struct {
		State int      `json:"state"`
		Argv  []string `json:"argv"`
		Stdin *string  `json:"stdin"`
		Want  struct {
			Stdout    string          `json:"stdout"`
			Exit      int             `json:"exit"`
			Aborted   bool            `json:"aborted"` // click raised Abort: an unanswered question
			Config    json.RawMessage `json:"config"`
			RepoCache json.RawMessage `json:"repo_cache"`
			Installs  []string        `json:"installs"`
			Entries   *[]string       `json:"entries"` // what is left in the cache directory, nil when it is gone
		} `json:"want"`
	} `json:"cases"`
}

// serve is GitHub as the vectors have it: release listings, releases by tag and
// manifests. A listing of "error" is a repository that cannot be reached.
func (g github) serve(w http.ResponseWriter, r *http.Request) {
	host := r.Header.Get("X-Original-Host")
	write := func(raw json.RawMessage, ok bool) {
		switch {
		case !ok:
			http.NotFound(w, r)
		case string(raw) == `"error"`:
			http.Error(w, "unreachable", http.StatusServiceUnavailable)
		default:
			w.Write(raw)
		}
	}
	if m := regexp.MustCompile(`^/repos/(.+?/.+?)/releases/tags/(.+)$`).FindStringSubmatch(r.URL.Path); host == "api.github.com" && m != nil {
		raw, ok := g.Tags[m[1]+"|"+m[2]]
		write(raw, ok)
		return
	}
	if m := regexp.MustCompile(`^/repos/(.+?/.+?)/releases$`).FindStringSubmatch(r.URL.Path); host == "api.github.com" && m != nil {
		raw, ok := g.Releases[m[1]]
		if !ok {
			raw, ok = json.RawMessage("[]"), true
		}
		write(raw, ok)
		return
	}
	raw, ok := g.Manifests["https://"+host+r.URL.Path]
	write(raw, ok)
}

func readCLIVectors(t *testing.T) cliVectors {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "browser-cli-vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v cliVectors
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// numbered reads JSON the way config.json is read, so a number is compared as written.
func numbered(t *testing.T, raw []byte) any {
	t.Helper()
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return v
}

var (
	// Python's text for a source it cannot list is its own exception's.
	syncError = regexp.MustCompile(`(?m)(\.\.\. Error: ).*$`)
	// The way to a newer library is each language's own.
	upgradeHint = strings.NewReplacer("Upgrade with `pip install -U camoufox`.", "Upgrade with `go install github.com/lang315/camoufox/goapi/cmd/camoufox@latest` (the command) or `go get -u github.com/lang315/camoufox/goapi` (a library).")
)

// abortLine is what goapi prints to stderr when a question is left unanswered.
const abortLine = "Aborted.\n"

func normalize(out string) string { return syncError.ReplaceAllString(out, "${1}<error>") }

func TestCommandsMatchPythonlib(t *testing.T) {
	v := readCLIVectors(t)
	if len(v.Cases) == 0 {
		t.Fatal("no vectors")
	}
	root := t.TempDir()
	var current github
	fakegithub.Route(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { current.serve(w, r) }))
	for i, c := range v.Cases {
		st := v.States[c.State]
		cache := filepath.Join(root, "cache")
		if err := os.RemoveAll(cache); err != nil {
			t.Fatal(err)
		}
		must := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		if st.CacheDir != "missing" {
			must(os.MkdirAll(cache, 0o755))
		}
		for _, name := range st.Installs {
			in := v.Installs[name]
			dir := filepath.Join(cache, "browsers", *in[0], *in[1])
			must(os.MkdirAll(dir, 0o755))
			must(os.WriteFile(filepath.Join(dir, "version.json"), []byte(*in[2]), 0o644))
		}
		if st.CacheDir == "" {
			must(os.WriteFile(filepath.Join(cache, ".0.5_FLAG"), nil, 0o644))
		}
		if st.Geoip != "" {
			must(os.MkdirAll(filepath.Join(cache, "geoip", "mmdb"), 0o755))
			if st.Geoip == "downloaded" {
				must(os.WriteFile(filepath.Join(cache, "geoip", "mmdb", "geoip aio by daijro-combined.mmdb"), nil, 0o644))
			}
		}
		files := map[string]string{}
		if cfg := v.Configs[st.Config]; cfg != nil {
			files["config.json"] = *cfg
		}
		if st.RepoCache {
			var buf bytes.Buffer
			must(json.Indent(&buf, v.RepoCache, "", "  "))
			files["repo_cache.json"] = buf.String()
		}
		for name, text := range files {
			must(os.WriteFile(filepath.Join(cache, name), []byte(text), 0o644))
		}
		current = v.Github
		if st.Github != nil {
			current = *st.Github
		}

		var out bytes.Buffer
		stdin := ""
		if c.Stdin != nil {
			stdin = *c.Stdin
		}
		confirm := confirmer(strings.NewReader(stdin), &out)
		aborted := false
		env := &browser.Env{Cache: cache, Platform: browser.Platform{OS: "mac", Arch: "arm64"}, Out: &out,
			Confirm: func(question string) (bool, error) {
				yes, err := confirm(question)
				aborted = aborted || errors.Is(err, browser.ErrAborted)
				return yes, err
			}, Now: time.Now()}
		if st.Pin != nil {
			env.Pin = &browser.Pin{Tag: st.Pin.Tag, RepoName: st.Pin.RepoName, Version: st.Pin.Version, Build: st.Pin.Build}
		}
		what := fmt.Sprintf("case %d %v (state %d: installs %v, config %s, cache %v, pin %v)", i, c.Argv, c.State, st.Installs, st.Config, st.RepoCache, st.Pin != nil)

		var exit int
		if c.Argv[0] == "fetch" {
			exit = fetchChoice(&out, env, c.Argv[1:])
		} else {
			exit = runWith(env, c.Argv, &out, &out)
		}

		want := c.Want.Stdout
		if c.Stdin != nil { // click echoes each answer it reads, and a terminal does the same for this
			for _, line := range strings.SplitAfter(*c.Stdin, "\n") {
				if line != "" {
					want = strings.Replace(want, "[y/N]: "+strings.TrimSuffix(line, "\n")+"\n", "[y/N]: ", 1)
				}
			}
		}
		want = normalize(upgradeHint.Replace(expandCache(want, cache, string(filepath.Separator))))
		// The vectors record an abort as a fact; the line that says so is each implementation's own
		// (cli_test.go pins goapi's).
		got := out.String()
		if aborted {
			got = strings.TrimSuffix(got, abortLine)
		}
		if aborted != c.Want.Aborted {
			t.Errorf("%s: aborted %v, want %v", what, aborted, c.Want.Aborted)
		}
		if got := normalize(got); got != want {
			t.Errorf("%s: output\n%s\nwant\n%s", what, got, want)
		}
		if exit != c.Want.Exit {
			t.Errorf("%s: exit %d, want %d", what, exit, c.Want.Exit)
		}
		for name, wantJSON := range map[string]json.RawMessage{"config.json": c.Want.Config, "repo_cache.json": c.Want.RepoCache} {
			var got any
			if after, err := os.ReadFile(filepath.Join(cache, name)); err == nil {
				got = numbered(t, after)
				if before, had := files[name]; had && reflect.DeepEqual(got, numbered(t, []byte(before))) {
					got = nil
				}
			}
			if wantV := numbered(t, wantJSON); !reflect.DeepEqual(got, wantV) {
				t.Errorf("%s: %s is %v, want %v", what, name, got, wantV)
			}
		}
		if got := installsOf(t, cache); !reflect.DeepEqual(got, orEmpty(c.Want.Installs)) {
			t.Errorf("%s: installs %v, want %v", what, got, c.Want.Installs)
		}
		if got := entriesOf(cache); !reflect.DeepEqual(got, c.Want.Entries) {
			t.Errorf("%s: the cache directory holds %v, want %v", what, got, c.Want.Entries)
		}
	}
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// entriesOf is what the cache directory holds, nil when it is gone, without
// the lock file: the vectors list what a command writes for its user (#840).
func entriesOf(cache string) *[]string {
	dirs, err := os.ReadDir(cache)
	if err != nil {
		return nil
	}
	names := []string{}
	for _, d := range dirs {
		if d.Name() != ".config.lock" {
			names = append(names, d.Name())
		}
	}
	return &names
}

func installsOf(t *testing.T, cache string) []string {
	t.Helper()
	found := []string{}
	_ = filepath.WalkDir(filepath.Join(cache, "browsers"), func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Name() == "version.json" {
			rel, _ := filepath.Rel(cache, filepath.Dir(path))
			found = append(found, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(found)
	return found
}

// fetchChoice stops `camoufox fetch` where Python's vectors do: at the build it
// would install, which it names in the line they print.
func fetchChoice(out *bytes.Buffer, env *browser.Env, args []string) int {
	version := ""
	if len(args) > 0 {
		version = args[0]
	}
	r, b, paired, err := env.ResolveFetch(context.Background(), version)
	if err != nil {
		var failure *browser.Failure
		if errors.As(err, &failure) {
			fmt.Fprintln(out, failure.Message)
		} else {
			fmt.Fprintf(out, "Error: %v\n", err)
		}
		return 1
	}
	py := func(b bool) string {
		if b {
			return "True"
		}
		return "False"
	}
	fmt.Fprintf(out, "UPDATE %s %s-%s sha=%s url=%s prerelease=%s interface=%d ikwid=%s\n", r.Name, b.Version, b.Build,
		b.SHA256[:min(8, len(b.SHA256))], b.URL, py(b.Prerelease), b.Interface, py(paired))
	return 0
}
