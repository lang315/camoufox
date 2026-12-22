package browser

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/internal/errs"
)

type selectVectors struct {
	Yamls    []string `json:"yamls"`
	Defaults []struct {
		Yaml int    `json:"yaml"`
		Name string `json:"name"`
	} `json:"defaults"`
	Releases map[string][]githubRelease `json:"releases"`
	Cases    []struct {
		Yaml     int               `json:"yaml"`
		Entry    int               `json:"entry"`
		OS       string            `json:"os"`
		Arch     string            `json:"arch"`
		Listings map[string]string `json:"listings"`
		Pin      *struct {
			Tag      string `json:"tag"`
			Repo     string `json:"repo"`
			RepoName string `json:"repo_name"`
			Version  string `json:"version"`
			Build    string `json:"build"`
		} `json:"pin"`
		Want struct {
			Error      string `json:"error"`
			Repo       string `json:"repo"`
			RepoName   string `json:"repo_name"`
			Version    string `json:"version"`
			Build      string `json:"build"`
			URL        string `json:"url"`
			SHA256     string `json:"sha256"`
			Prerelease bool   `json:"prerelease"`
		} `json:"want"`
	} `json:"cases"`
}

func readVectors(t *testing.T) selectVectors {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "browser-select-vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var v selectVectors
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// Select chooses the repository, asset and version pkgman.get_asset does, for
// every platform, repos.yml entry, release listing and pin of the vectors.
func TestSelectMatchesPythonlib(t *testing.T) {
	v := readVectors(t)
	for i, c := range v.Cases {
		_, repos, err := parseRepos([]byte(v.Yamls[c.Yaml]))
		if err != nil {
			t.Fatal(err)
		}
		var pin *Pin
		if c.Pin != nil {
			pin = &Pin{RepoName: strings.ToLower(c.Pin.RepoName), Version: c.Pin.Version, Build: c.Pin.Build}
		}
		errList := errors.New("listing failed")
		got, err := selectBuild(repos[c.Entry], pin, Platform{c.OS, c.Arch}, func(repo string) ([]githubRelease, error) {
			switch key := c.Listings[repo]; key {
			case "error":
				return nil, errList
			case "empty":
				return nil, nil
			default:
				return v.Releases[key], nil
			}
		}, func(manifest string) (int, error) { return 0, errors.New("the vectors have no manifest: " + manifest) })
		name := func() string { return strings.Join([]string{c.OS, c.Arch, repos[c.Entry].Name}, "/") }
		switch c.Want.Error {
		case "":
			if err != nil {
				t.Errorf("case %d (%s): %v, want %s %s-%s", i, name(), err, c.Want.Repo, c.Want.Version, c.Want.Build)
				continue
			}
			if got.Repo != c.Want.Repo || got.RepoName != c.Want.RepoName || got.Version != c.Want.Version ||
				got.Build != c.Want.Build || got.URL != c.Want.URL || got.SHA256 != c.Want.SHA256 || got.Prerelease != c.Want.Prerelease {
				t.Errorf("case %d (%s): %+v, want %+v", i, name(), got, c.Want)
			}
		case "MissingRelease":
			if !errors.Is(err, errs.MissingRelease) {
				t.Errorf("case %d (%s): %v, want MissingRelease", i, name(), err)
			}
		case "list":
			if !errors.Is(err, errList) {
				t.Errorf("case %d (%s): %v, want the listing's error", i, name(), err)
			}
		}
	}
}

// The default entry is the one repos.yml names, as RepoConfig.get_default finds it.
func TestDefaultRepoMatchesPythonlib(t *testing.T) {
	v := readVectors(t)
	for _, d := range v.Defaults {
		name, repos, err := parseRepos([]byte(v.Yamls[d.Yaml]))
		if err != nil {
			t.Fatal(err)
		}
		got, err := defaultRepo(name, repos)
		if err != nil || got.Name != d.Name {
			t.Errorf("yaml %d: default %q (%v), want %q", d.Yaml, got.Name, err, d.Name)
		}
	}
}

// check_asset reads the manifest inside get_asset's per-repository try: a
// repository whose manifest cannot be read is passed over for the next, and its
// error is the answer only when no repository matches.
func TestSelectMovesOnWhenAManifestCannotBeRead(t *testing.T) {
	_, repos, err := parseRepos(rawRepos)
	if err != nil {
		t.Fatal(err)
	}
	r := repos[0]
	r.Repos = []string{"first/x", "second/x"}
	p := Platform{"mac", "arm64"}
	list := func(repo string) ([]githubRelease, error) {
		return []githubRelease{{Assets: []githubAsset{
			{Name: "camoufox-156.0.1-beta.33-mac.arm64.zip", BrowserDownloadURL: "https://example.test/" + repo + "/zip"},
			{Name: "manifest.json", BrowserDownloadURL: "https://example.test/" + repo + "/manifest"},
		}}}, nil
	}
	unreadable := errors.New("manifest unreadable")
	interfaceOf := func(manifest string) (int, error) {
		if strings.Contains(manifest, "first/") {
			return 0, unreadable
		}
		return 2, nil
	}

	got, err := selectBuild(r, nil, p, list, interfaceOf)
	if err != nil || got.Repo != "second/x" || got.Interface != 2 {
		t.Errorf("Select = %+v (%v), want second/x at interface 2", got, err)
	}
	r.Repos = r.Repos[:1]
	if _, err := selectBuild(r, nil, p, list, interfaceOf); !errors.Is(err, unreadable) {
		t.Errorf("Select with one unreadable repository = %v, want its error", err)
	}
}

func TestParseSemverRefusesWhatItCannotRead(t *testing.T) {
	if got, err := parseSemver("^0.5"); err != nil || len(got) != 3 || got[1] != 5 {
		t.Errorf("parseSemver(^0.5) = %v, %v", got, err)
	}
	if got, err := parseSemver("0.5.8b1"); err == nil {
		t.Errorf("parseSemver(0.5.8b1) = %v, want an error", got)
	}
}

// A release may ship <package>.zip.sha256 beside a package; only the whole name is one.
func TestPatternDoesNotTakeAChecksumForThePackage(t *testing.T) {
	re := Repo{Pattern: "{name}-{version}-{build}-{os}.{arch}.zip"}.pattern(Platform{"lin", "x86_64"})
	const pkg = "camoufox-150.0.2-beta.25-lin.x86_64.zip"
	if !re.MatchString(pkg) || re.MatchString(pkg+".sha256") {
		t.Errorf("%s matches the package %v, its checksum %v", re, re.MatchString(pkg), re.MatchString(pkg+".sha256"))
	}
}
