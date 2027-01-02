package fingerprint

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/lang315/camoufox/goapi/internal/pyrandom"
	"github.com/lang315/camoufox/goapi/pkg/config"
)

// identityDrawVectors are ci/tests/test_goapi_identity_draw_vectors.py's: what
// pythonlib's generate_fingerprint + from_fpgen and sample_webgl_for_screen
// draw for each seed.
type identityDrawVectors struct {
	Generate []struct {
		Seed uint64 `json:"seed"`
		// OS is one OS, or a list of those the identity may claim; Machine names
		// the conditions it is drawn under.
		OS       any    `json:"os"`
		Machine  string `json:"machine"`
		Unscaled bool   `json:"unscaled"`
		Screen   *struct {
			MinWidth  uint32 `json:"min_width"`
			MaxWidth  uint32 `json:"max_width"`
			MinHeight uint32 `json:"min_height"`
			MaxHeight uint32 `json:"max_height"`
		} `json:"screen"`
		Config map[string]any `json:"config"`
	} `json:"generate"`
	GPU []struct {
		OS     string            `json:"os"`
		Width  any               `json:"width"`
		Height any               `json:"height"`
		Cores  any               `json:"cores"`
		CPU    map[string]string `json:"cpu"`
		Seed   uint64            `json:"seed"`
		GPU    []string          `json:"gpu"`
		Error  string            `json:"error"`
	} `json:"gpu"`
	Fonts []struct {
		OS   string `json:"os"`
		Seed uint64 `json:"seed"`
		List int    `json:"list"`
	} `json:"fonts"`
}

func readIdentityDrawVectors(t *testing.T) identityDrawVectors {
	t.Helper()
	raw, err := os.ReadFile("../../testdata/identity-draw-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v identityDrawVectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// TestGenerateMatchesPythonlib checks the fingerprint goapi draws with no source,
// converted as a caller's fingerprint is, against from_fpgen(generate_fingerprint()).
func TestGenerateMatchesPythonlib(t *testing.T) {
	for _, c := range readIdentityDrawVectors(t).Generate {
		var bound Screen
		if s := c.Screen; s != nil {
			bound = Screen(*s)
		}
		var drawn []string
		switch os := c.OS.(type) {
		case string:
			drawn = []string{os}
		case []any:
			for _, name := range os {
				drawn = append(drawn, name.(string))
			}
		}
		fp, err := generateFingerprint(pyrandom.New(c.Seed), drawn, bound, c.Machine == "intel_mac", c.Unscaled)
		if err != nil {
			t.Fatalf("seed %d: %v", c.Seed, err)
		}
		cfg := &config.Config{}
		if err := applyFingerprint(cfg, fp, "150", nil); err != nil {
			t.Fatalf("seed %d: %v", c.Seed, err)
		}
		setAppVersion(cfg, cfg.NavigatorUserAgent)
		got, err := identityOf(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if _, drawn := c.Config["window.screenY"]; !drawn {
			delete(got, "window.screenY")
		}
		for k, want := range c.Config {
			if !reflect.DeepEqual(got[k], want) {
				t.Errorf("seed %d (%s): %s = %v, want %v", c.Seed, c.OS, k, got[k], want)
			}
		}
		for k := range got {
			if _, ok := c.Config[k]; !ok {
				t.Errorf("seed %d (%s): %s = %v, which from_fpgen does not set", c.Seed, c.OS, k, got[k])
			}
		}
	}
}

func TestDrawGPUMatchesPythonlib(t *testing.T) {
	for _, c := range readIdentityDrawVectors(t).GPU {
		gpu, err := drawGPU(pyrandom.New(c.Seed), c.OS, c.Width, c.Height, c.Cores,
			c.CPU["cpu:arch"], c.CPU["cpu:manufacturer"])
		vendor, renderer := gpu.vendor, gpu.renderer
		switch {
		case c.Error != "":
			if err == nil || err.Error() != c.Error {
				t.Errorf("seed %d: error %v, want %q", c.Seed, err, c.Error)
			}
		case err != nil:
			t.Errorf("seed %d: %v", c.Seed, err)
		case vendor != c.GPU[0] || renderer != c.GPU[1]:
			t.Errorf("seed %d (%s %vx%v cores %v cpu %v): %q / %q, want %q", c.Seed, c.OS, c.Width, c.Height, c.Cores, c.CPU, vendor, renderer, c.GPU)
		}
	}
}

// One seed draws the same recorded font list in Python and here (#790).
func TestFontDrawMatchesPythonlib(t *testing.T) {
	cases := readIdentityDrawVectors(t).Fonts
	if len(cases) == 0 {
		t.Fatal("no font vectors")
	}
	for _, c := range cases {
		got, err := RandomFontSubset(c.OS, false, c.Seed)
		if err != nil {
			t.Fatal(err)
		}
		if want := fontLists[osKey(c.OS)][c.List].Fonts; !slices.Equal(got, want) {
			t.Errorf("%s seed %d: drew %d fonts, Python draws list %d with %d", c.OS, c.Seed, len(got), c.List, len(want))
		}
	}
}
