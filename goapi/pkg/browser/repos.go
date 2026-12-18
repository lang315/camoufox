package browser

import (
	_ "embed"
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// python/src/camoufox/repos.yml, byte for byte.
//
//go:embed data/repos.yml
var rawRepos []byte

// Repo is one `browsers:` entry of repos.yml (pkgman.RepoConfig).
type Repo struct {
	Repos   []string // the primary GitHub repository, then its fallbacks
	Name    string
	Pattern string

	stableMin, stableMax         string
	prereleaseMin, prereleaseMax string
}

type bounds struct {
	Min string `yaml:"min"`
	Max string `yaml:"max"`
}

type browserRange struct {
	Stable     *bounds `yaml:"stable"`
	Prerelease *bounds `yaml:"prerelease"`
	Min        string  `yaml:"min"`
	Max        string  `yaml:"max"`
}

type reposFile struct {
	Default struct {
		Browser string `yaml:"browser"`
	} `yaml:"default"`
	Browsers []struct {
		Repo     yaml.Node `yaml:"repo"`
		Name     string    `yaml:"name"`
		Pattern  string    `yaml:"pattern"`
		Versions []struct {
			PythonLibrary bounds        `yaml:"python_library"`
			Browser       *browserRange `yaml:"browser"`
		} `yaml:"versions"`
	} `yaml:"browsers"`
}

// parseRepos reads repos.yml: the entries, and the name of the default one.
//
// Python picks each entry's browser bounds by the library's own version
// (_find_version_constraints). A Go module has no such version, so this takes
// the entry for the newest library range, which is what Python takes for a
// library newer than every range.
func parseRepos(data []byte) (defaultName string, repos []Repo, err error) {
	var f reposFile
	if err := yaml.Unmarshal(data, &f); err != nil {
		return "", nil, fmt.Errorf("browser: read repos.yml: %w", err)
	}
	for _, b := range f.Browsers {
		if b.Pattern == "" {
			return "", nil, fmt.Errorf("browser: repo %q in repos.yml has no pattern", b.Name)
		}
		r := Repo{Name: b.Name, Pattern: b.Pattern}
		switch b.Repo.Kind {
		case yaml.ScalarNode:
			for _, s := range strings.Split(b.Repo.Value, ",") {
				r.Repos = append(r.Repos, strings.TrimSpace(s))
			}
		case yaml.SequenceNode:
			if err := b.Repo.Decode(&r.Repos); err != nil {
				return "", nil, fmt.Errorf("browser: repo %q in repos.yml: %w", b.Name, err)
			}
		default:
			return "", nil, fmt.Errorf("browser: repo %q in repos.yml names no GitHub repository", b.Name)
		}
		var newest []int
		for _, v := range b.Versions {
			min, err := parseSemver(v.PythonLibrary.Min)
			if err != nil {
				return "", nil, fmt.Errorf("browser: repo %q in repos.yml: %w", b.Name, err)
			}
			if newest == nil || compareInts(min, newest) > 0 {
				newest = min
				r.stableMin, r.stableMax, r.prereleaseMin, r.prereleaseMax = "", "", "", ""
				if v.Browser != nil {
					r.setBounds(v.Browser)
				}
			}
		}
		repos = append(repos, r)
	}
	if f.Default.Browser == "" {
		f.Default.Browser = "Official" // RepoConfig.get_default_name
	}
	return f.Default.Browser, repos, nil
}

// setBounds is _channel_bounds: a range with a `stable` or `prerelease` key
// bounds that channel, and one without bounds both.
func (r *Repo) setBounds(b *browserRange) {
	if b.Stable != nil || b.Prerelease != nil {
		r.stableMin, r.stableMax = bound(b.Stable)
		r.prereleaseMin, r.prereleaseMax = bound(b.Prerelease)
		return
	}
	r.stableMin, r.stableMax = b.Min, b.Max
	r.prereleaseMin, r.prereleaseMax = b.Min, b.Max
}

func bound(b *bounds) (string, string) {
	if b == nil {
		return "", ""
	}
	return b.Min, b.Max
}

// supported is RepoConfig.is_version_supported: a channel with either bound
// missing has none.
func (r Repo) supported(v version, prerelease bool) bool {
	min, max := r.stableMin, r.stableMax
	if prerelease {
		min, max = r.prereleaseMin, r.prereleaseMax
	}
	if min == "" || max == "" {
		return true
	}
	return compareBuilds(newVersion(min), v) <= 0 && compareBuilds(v, newVersion(max)) <= 0
}

// parseSemver is pkgman._parse_semver for the plain numeric ranges repos.yml
// holds: up to three numbers, a missing one being 0. Python reads a part it
// cannot parse as 0 and strips a prerelease suffix first; no range here has
// either, so one that does is refused instead of read as another number.
func parseSemver(s string) ([]int, error) {
	parts := strings.Split(strings.TrimLeft(s, "^~"), ".")
	out := make([]int, 0, 3)
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil, fmt.Errorf("version %q is not numeric", s)
		}
		out = append(out, n)
	}
	for len(out) < 3 {
		out = append(out, 0)
	}
	return out, nil
}

func compareInts(a, b []int) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return len(a) - len(b)
}
