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
	want := map[string]string{"darwin": "/h/Library/Caches/camoufox", "windows": `C:\L\camoufox\camoufox\Cache`}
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

// #646: on Windows the directory is platformdirs' and the TypeScript launcher's,
// <LocalAppData>\camoufox\camoufox\Cache (the app author, which defaults to the
// app name, then the app name), with the TypeScript launcher's home fallback
// when LOCALAPPDATA is unset or not absolute. Checked on any host through goos,
// in the host's path syntax.
func TestUserOnWindowsIsTheOtherLaunchers(t *testing.T) {
	old := goos
	goos = "windows"
	t.Cleanup(func() { goos = old })
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	local := filepath.Join(t.TempDir(), "Local")
	for env, want := range map[string]string{
		local:      filepath.Join(local, "camoufox", "camoufox", "Cache"),
		"":         filepath.Join(home, "AppData", "Local", "camoufox", "camoufox", "Cache"),
		"relative": filepath.Join(home, "AppData", "Local", "camoufox", "camoufox", "Cache"),
	} {
		t.Setenv("LOCALAPPDATA", env)
		if got, err := User(); err != nil || got != want {
			t.Errorf("LOCALAPPDATA=%q: %q (%v), want %q", env, got, err, want)
		}
	}
}
