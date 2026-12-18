package browser

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// browser-pin.json and repos.yml are pythonlib's own files, which the Python
// and TypeScript launchers read; a drifted copy fetches a browser they would not.
func TestEmbeddedDataMatchesPythonlib(t *testing.T) {
	for name, got := range map[string][]byte{"browser-pin.json": rawPin, "repos.yml": rawRepos} {
		src := filepath.Join("..", "..", "..", "python", "src", "camoufox", name)
		want, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("data/%s differs from %s; refresh it: cp %s goapi/pkg/browser/data/%s", name, src, src, name)
		}
	}
}

// The interface range is the one pythonlib's __version__.py declares: a browser
// that Python accepts and goapi refuses, or the reverse, is a drifted constant.
func TestInterfaceRangeMatchesPythonlib(t *testing.T) {
	src := filepath.Join("..", "..", "..", "python", "src", "camoufox", "__version__.py")
	text, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]int{"INTERFACE": maxInterface, "MIN_INTERFACE": minInterface} {
		m := regexp.MustCompile(`(?m)^\s*` + name + ` = (\d+)$`).FindSubmatch(text)
		if m == nil {
			t.Fatalf("%s has no %s", src, name)
		}
		if want, _ := strconv.Atoi(string(m[1])); got != want {
			t.Errorf("%s is %d, %s says %d", name, got, src, want)
		}
	}
}
