package cachedir

import (
	"path/filepath"
	"testing"
)

func TestUserIsPlatformdirs(t *testing.T) {
	t.Setenv("HOME", "/h")
	t.Setenv("XDG_CACHE_HOME", " ")
	t.Setenv("LOCALAPPDATA", `C:\L`)
	got, err := User()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"darwin": "/h/Library/Caches/camoufox", "windows": `C:\L\camoufox\Cache`}
	if w, ok := want[goos]; ok && filepath.ToSlash(got) != filepath.ToSlash(w) {
		t.Errorf("%s: %q, want %q", goos, got, w)
	}
	if goos == "linux" {
		if got != "/h/.cache/camoufox" {
			t.Errorf("blank XDG_CACHE_HOME: %q, want /h/.cache/camoufox", got)
		}
		t.Setenv("XDG_CACHE_HOME", "/x")
		if got, _ := User(); got != "/x/camoufox" {
			t.Errorf("XDG_CACHE_HOME=/x: %q", got)
		}
	}
}
