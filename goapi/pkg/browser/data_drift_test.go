package browser

import (
	"bytes"
	"os"
	"path/filepath"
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
