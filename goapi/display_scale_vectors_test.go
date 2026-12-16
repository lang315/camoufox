package camoufox

import (
	"encoding/json"
	"os"
	"testing"
)

// TestDisplayScaleVectorsAsPythonlib replays pythonlib's pref for a claimed ratio and
// the scale and screen the clamp derives from it, from
// testdata/display-scale-vectors.json, generated and checked by
// ci/tests/test_goapi_display_scale_vectors.py (#724).
func TestDisplayScaleVectorsAsPythonlib(t *testing.T) {
	raw, err := os.ReadFile("testdata/display-scale-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct {
		Ratio  float64 `json:"ratio"`
		Pref   string  `json:"pref"`
		Scale  float64 `json:"scale"`
		Bound  [2]int  `json:"bound"`
		Screen [2]int  `json:"screen"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors) == 0 {
		t.Fatal("no vectors")
	}
	for i, v := range vectors {
		prefs := map[string]any{}
		setDisplayScale(prefs, &v.Ratio)
		if got := prefs["layout.css.devPixelsPerPx"]; got != v.Pref {
			t.Errorf("vector %d, ratio %v: pref %v, pythonlib %q", i, v.Ratio, got, v.Pref)
		}
		scale := physicalScale("linux", nil, &v.Ratio)
		if scale != v.Scale {
			t.Errorf("vector %d, ratio %v: scale %v, pythonlib %v", i, v.Ratio, scale, v.Scale)
		}
		d := displayBound(Display{Width: uint32(v.Bound[0]), Height: uint32(v.Bound[1])}, scale, true)
		if got := [2]int{int(d.MaxWidth), int(d.MaxHeight)}; got != v.Screen {
			t.Errorf("vector %d, ratio %v on %v: screen %v, pythonlib %v", i, v.Ratio, v.Bound, got, v.Screen)
		}
	}
}
