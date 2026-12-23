package main

import (
	"regexp"
	"strings"
	"testing"
)

// cachePath is <cache> and the path a vector recorded under it.
var cachePath = regexp.MustCompile(`<cache>\S*`)

// expandCache puts cache where a vector recorded <cache>, with sep in the path under it.
func expandCache(want, cache, sep string) string {
	return cachePath.ReplaceAllStringFunc(want, func(path string) string {
		return cache + strings.ReplaceAll(strings.TrimPrefix(path, "<cache>"), "/", sep)
	})
}

// The vectors are recorded on Linux. On Windows the path under <cache> takes its
// separator; a build's name (official/152.0-beta.30) keeps its slashes.
func TestExpandCacheUsesTheHostsSeparatorInCachePathsOnly(t *testing.T) {
	got := expandCache("official/stable/152.0-beta.30 -> <cache>/browsers/official\nRemove (<cache>)? [y/N]: ", `C:\c`, `\`)
	want := "official/stable/152.0-beta.30 -> C:\\c\\browsers\\official\nRemove (C:\\c)? [y/N]: "
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
