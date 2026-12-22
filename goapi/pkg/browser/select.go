package browser

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/lang315/camoufox/goapi/internal/errs"
)

// githubRelease and Asset are the fields of GitHub's releases API that the fetch reads.
type githubRelease struct {
	TagName    string        `json:"tag_name"`
	Prerelease bool          `json:"prerelease"`
	Assets     []githubAsset `json:"assets"`
}

type githubAsset struct {
	ID                 int64  `json:"id"`
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	Digest             string `json:"digest"`
	CreatedAt          string `json:"created_at"`
	UpdatedAt          string `json:"updated_at"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

// Platform names a build's OS and CPU as the asset names do: mac, win or lin;
// x86_64, arm64 or i686.
type Platform struct{ OS, Arch string }

var osNames = map[string]string{"darwin": "mac", "linux": "lin", "windows": "win"}

var archNames = map[string]string{"amd64": "x86_64", "arm64": "arm64", "386": "i686"}

// osArchMatrix is pkgman.OS_ARCH_MATRIX.
var osArchMatrix = map[string][]string{
	"win": {"x86_64", "i686"},
	"mac": {"x86_64", "arm64"},
	"lin": {"x86_64", "arm64", "i686"},
}

// HostPlatform is the platform this process runs on, for GOOS and GOARCH.
func HostPlatform(goos, goarch string) (Platform, error) {
	name, ok := osNames[goos]
	if !ok {
		return Platform{}, errs.Tag(errs.UnsupportedOS, fmt.Errorf("browser: OS %s is not supported", goos))
	}
	arch, ok := archNames[goarch]
	if !ok {
		return Platform{}, errs.Tag(errs.UnsupportedArchitecture, fmt.Errorf("browser: architecture %s is not supported", goarch))
	}
	for _, a := range osArchMatrix[name] {
		if a == arch {
			return Platform{name, arch}, nil
		}
	}
	return Platform{}, errs.Tag(errs.UnsupportedArchitecture, fmt.Errorf("browser: architecture %s is not supported for %s", arch, name))
}

// Build is a release asset chosen for download.
type Build struct {
	Repo       string // the GitHub repository whose release holds it
	RepoName   string // the repos.yml entry's name, lowercased: its cache directory
	Version    string
	Build      string
	URL        string
	SHA256     string // "" when the asset carries no digest
	Prerelease bool
	Asset      githubAsset
	Interface  int // what the release's manifest.json declares, 1 without one
}

// pattern is RepoConfig.build_pattern: the asset name's template as a regexp
// for the whole name, since a release may ship <package>.zip.sha256 beside it.
func (r Repo) pattern(p Platform) *regexp.Regexp {
	subs := map[string]string{
		"name":    `(?P<name>\w+)`,
		"version": `(?P<version>[^-]+)`,
		"build":   `(?P<build>[^-]+)`,
		"os":      regexp.QuoteMeta(p.OS),
		"arch":    regexp.QuoteMeta(p.Arch),
	}
	tmpl := strings.ReplaceAll(r.Pattern, ".", `\.`)
	expr := regexp.MustCompile(`\{(\w+)\}`).ReplaceAllStringFunc(tmpl, func(m string) string {
		if s, ok := subs[m[1:len(m)-1]]; ok {
			return s
		}
		return m
	})
	return regexp.MustCompile("^" + expr + "$")
}

// selectBuild is CamoufoxFetcher.get_asset: the first asset, in repository and
// release order, that names a build for p, is in the entry's version range and,
// for a pinned copy of the library, is the pinned build. A repository that
// cannot be listed is skipped for the next, and its error is returned when
// none holds a match.
//
// The entry's `python_library` range, which pkgman uses to pick the browser
// range of a Python release, is read as "newest" (parseRepos), not matched
// against a version.
func selectBuild(r Repo, pin *Pin, p Platform, list func(repo string) ([]githubRelease, error), interfaceOf func(manifest string) (int, error)) (Build, error) {
	re := r.pattern(p)
	var last error
	for _, repo := range r.Repos {
		b, found, err := r.selectIn(repo, re, pin, list, interfaceOf)
		if err != nil {
			last = err
			continue
		}
		if found {
			return b, nil
		}
	}
	if last != nil {
		return Build{}, last
	}
	return Build{}, errs.Tag(errs.MissingRelease, fmt.Errorf(
		"browser: no matching release found for %s %s in %s in the supported range",
		p.OS, p.Arch, strings.Join(r.Repos, ", ")))
}

// selectIn is the body of get_asset's loop for one repository: an error from
// listing its releases or from check ends the repository, not the search.
func (r Repo) selectIn(repo string, re *regexp.Regexp, pin *Pin, list func(repo string) ([]githubRelease, error), interfaceOf func(manifest string) (int, error)) (Build, bool, error) {
	releases, err := list(repo)
	if err != nil {
		return Build{}, false, err
	}
	for _, rel := range releases {
		for _, a := range rel.Assets {
			b, ok, err := r.check(re, a, rel, pin, interfaceOf)
			if err != nil {
				return Build{}, false, err
			}
			if ok {
				b.Repo = repo
				return b, true, nil
			}
		}
	}
	return Build{}, false, nil
}

// check is CamoufoxFetcher.check_asset. It reads the release's interface, as
// Python does while it selects, to record it; it does not refuse a build for it.
func (r Repo) check(re *regexp.Regexp, a githubAsset, rel githubRelease, pin *Pin, interfaceOf func(manifest string) (int, error)) (Build, bool, error) {
	m := re.FindStringSubmatch(a.Name)
	if m == nil {
		return Build{}, false, nil
	}
	ver, build := m[re.SubexpIndex("version")], m[re.SubexpIndex("build")]
	v := newVersion(build)
	if pin != nil && !pin.matches(r.Name, ver, build) {
		return Build{}, false, nil
	}
	prerelease := rel.Prerelease || v.alpha()
	if pin == nil && !r.supported(v, prerelease) {
		return Build{}, false, nil
	}
	iface := 1
	for _, m := range rel.Assets {
		if m.Name == "manifest.json" {
			var err error
			if iface, err = interfaceOf(m.BrowserDownloadURL); err != nil {
				return Build{}, false, err
			}
		}
	}
	b := Build{RepoName: strings.ToLower(r.Name), Version: ver, Build: build, URL: a.BrowserDownloadURL, Prerelease: rel.Prerelease, Asset: a, Interface: iface}
	if sum, ok := strings.CutPrefix(a.Digest, "sha256:"); ok {
		b.SHA256 = sum
	}
	return b, true, nil
}

var errNoDefault = errors.New("browser: repos.yml has no browsers")
