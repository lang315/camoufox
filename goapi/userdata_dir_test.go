package camoufox

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Firefox on Linux refuses a -profile directory that does not exist, so Launch
// creates a caller's new one, as Playwright does. The executable here is no
// program, so no browser creates it instead.
func TestLaunchCreatesANewUserDataDir(t *testing.T) {
	exe, _ := fakeBundle(t) // a Linux host's launch reads the bundle's fonts
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if err := os.WriteFile(exe, []byte("not a program"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(filepath.Dir(exe), "addons", "UBO", "manifest.json"), "{}")
	t.Cleanup(SetHostGPU("", ""))
	dir := filepath.Join(t.TempDir(), "new", "profile")
	_, err := Launch(context.Background(), WithExecutablePath(exe), WithFirefoxVersion("159"),
		WithHeadless(true), WithNoFingerprint(), WithUserDataDir(dir))
	if err == nil {
		t.Fatal("launched a file that is no program")
	}
	if info, statErr := os.Stat(dir); statErr != nil || !info.IsDir() {
		t.Errorf("the user data dir was not made: %v (launch: %v)", statErr, err)
	}
}
