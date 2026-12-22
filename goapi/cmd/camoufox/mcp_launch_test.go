package main

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeBrowserEnv makes this test binary a browser that never answers: it writes
// the file the variable names and waits to be killed.
const fakeBrowserEnv = "CAMOUFOX_TEST_FAKE_BROWSER"

// fakeBrowser lays out a build whose executable is that, and returns its path.
func fakeBrowser(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, data []byte, mode os.FileMode) string {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	read := func(path string) []byte {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	write("properties.json", read("../../../browser/settings/properties.json"), 0o644)
	write("application.ini", []byte("[App]\nVersion=159.0\n"), 0o644)
	write("addons/UBO/manifest.json", []byte("{}"), 0o644)
	for _, osName := range []string{"linux", "macos", "windows"} {
		write("fontconfig/"+osName+"/fonts.conf", []byte("<fontconfig>\n</fontconfig>\n"), 0o644)
		// A Linux launch also wants the fonts of the OS it claims.
		write("fonts/"+osName+"/none", nil, 0o644)
	}
	return write("camoufox-bin.exe", read(self), 0o755)
}

// Closing stdin while the browser is still starting ends the launch: the server
// exits and leaves no profile.
func TestMCPStdinClosedDuringALaunch(t *testing.T) {
	exe := fakeBrowser(t)
	scratch := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, scratch)
	}
	started := filepath.Join(t.TempDir(), "started")
	t.Setenv(fakeBrowserEnv, started)

	inR, inW := io.Pipe()
	exit := make(chan int, 1)
	var errs strings.Builder
	// Another OS than the host's, so no launch probes the host's GPU first.
	other := "windows"
	if runtime.GOOS == "windows" {
		other = "macos"
	}
	go func() {
		exit <- run([]string{"mcp", "--executable-path", exe, "--os", other}, inR, io.Discard, &errs)
	}()
	_, _ = io.WriteString(inW, initLine+`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"cookies"}}`+"\n")
	for end := time.Now().Add(time.Minute); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(started); err == nil {
			break
		}
		select {
		case code := <-exit:
			t.Fatalf("exit %d before the launch: %s", code, errs.String())
		default:
		}
		if time.Now().After(end) {
			t.Fatal("the browser was not started")
		}
	}
	inW.Close()
	select {
	case code := <-exit:
		if code != 0 {
			t.Errorf("exit %d: %s", code, errs.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the server did not exit during the launch")
	}
	if left, err := filepath.Glob(filepath.Join(scratch, "camoufox-profile-*")); err != nil || len(left) != 0 {
		t.Errorf("temporary profile left: %v %v", left, err)
	}
}
