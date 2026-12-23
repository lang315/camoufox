package config

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestEmbeddedTimezonesMatchPythonlib(t *testing.T) {
	src := filepath.Join("..", "..", "..", "python", "src", "camoufox", "timezones.json")
	want, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(rawTimezones, want) {
		t.Fatalf("data/timezones.json differs from python/src/camoufox/timezones.json; refresh it: cp %s goapi/pkg/config/data/timezones.json", src)
	}
}
