// Package browser finds the Camoufox build a launch runs and, when the cache
// holds none, downloads it: pkgman.py's fetch and multiversion.py's cache
// layout, which the Python and TypeScript launchers share. It reads and writes
// config.json and repo_cache.json as multiversion.py does, and the commands of
// `camoufox` (fetch, set, list, remove, sync) are methods of Env.
package browser

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

// The pin is python/src/camoufox/browser-pin.json, byte for byte: a Go module
// cannot embed a file outside its tree, and `ci.release stamp` writes both.
//
//go:embed data/browser-pin.json
var rawPin []byte

// Pin is the browser release this copy of the library was released with.
type Pin struct {
	Tag      string // the release's tag, as a message names it
	RepoName string // lowercased, as browser_pin.py loads it
	Version  string
	Build    string
}

// Spec is BrowserPin.spec: <version>-<build>, the form the cache and `camoufox set` use.
func (p Pin) Spec() string { return p.Version + "-" + p.Build }

func (p Pin) matches(repoName, version, build string) bool {
	return strings.EqualFold(repoName, p.RepoName) && version == p.Version && build == p.Build
}

// loadPin is browser_pin.load_pin: nil for `{}`, a development checkout that
// pins nothing. A file with a tag and no other field is an error here, where
// Python's loader raises KeyError.
func loadPin(data []byte) (*Pin, error) {
	var raw struct {
		Tag      string `json:"tag"`
		Repo     string `json:"repo"`
		RepoName string `json:"repo_name"`
		Version  string `json:"version"`
		Build    string `json:"build"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("browser: read browser-pin.json: %w", err)
	}
	if raw.Tag == "" {
		return nil, nil
	}
	if raw.Repo == "" || raw.RepoName == "" || raw.Version == "" || raw.Build == "" {
		return nil, fmt.Errorf("browser: browser-pin.json names tag %s but not its repo, repo_name, version and build", raw.Tag)
	}
	return &Pin{Tag: raw.Tag, RepoName: strings.ToLower(raw.RepoName), Version: raw.Version, Build: raw.Build}, nil
}
