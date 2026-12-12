package camoufox

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestTogglePrefAsPythonlib replays pythonlib's set_toggle_pref on the profiles
// in testdata/toggle-pref-vectors.json, generated and checked by
// ci/tests/test_goapi_toggle_pref_vectors.py (#616).
func TestTogglePrefAsPythonlib(t *testing.T) {
	raw, err := os.ReadFile("testdata/toggle-pref-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct {
		Pref    string         `json:"pref"`
		Stock   any            `json:"stock"`
		Toggled any            `json:"toggled"`
		On      bool           `json:"on"`
		PrefsJS *string        `json:"prefs_js"` // nil: no persistent profile
		Caller  map[string]any `json:"caller"`
		Want    map[string]any `json:"want"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors) == 0 {
		t.Fatal("no vectors")
	}
	for i, v := range vectors {
		dir := ""
		if v.PrefsJS != nil {
			dir = t.TempDir()
			if *v.PrefsJS != "" {
				writeFile(t, filepath.Join(dir, "prefs.js"), *v.PrefsJS)
			}
		}
		prefs := map[string]any{}
		for k, val := range v.Caller {
			prefs[k] = val
		}
		setTogglePref(prefs, v.Pref, v.On, v.Stock, v.Toggled, dir)
		if got, want := fmt.Sprint(prefs), fmt.Sprint(v.Want); got != want {
			t.Errorf("vector %d, %s on=%v: %s, pythonlib %s", i, v.Pref, v.On, got, want)
		}
	}
}
