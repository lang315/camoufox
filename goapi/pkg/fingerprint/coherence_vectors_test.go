package fingerprint

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// coherenceVectors are pythonlib's coherence results for fixed configs,
// generated and checked by ci/tests/test_goapi_coherence_vectors.py (#582).
type coherenceVectors struct {
	Rules []struct {
		OS       string          `json:"os"`
		Config   json.RawMessage `json:"config"`
		Keep     []string        `json:"keep"`
		Validate [][3]any        `json:"validate"`
		Apply    [][3]any        `json:"apply"`
		Applied  map[string]any  `json:"applied"`
		Drop     [][3]any        `json:"drop"`
		Dropped  map[string]any  `json:"dropped"`
	} `json:"rules"`
	Screens []struct {
		OS       string          `json:"os"`
		Config   json.RawMessage `json:"config"`
		Repaired map[string]any  `json:"repaired"`
	} `json:"screens"`
	Ratios []struct {
		OS       string          `json:"os"`
		Drawn    float64         `json:"drawn"`
		Scale    *float64        `json:"scale"`
		Config   json.RawMessage `json:"config"`
		Repaired map[string]any  `json:"repaired"`
	} `json:"ratios"`
	Windows []struct {
		Screen  map[string]any     `json:"screen"`
		Window  map[string]any     `json:"window"`
		Size    [2]uint32          `json:"size"`
		Sized   map[string]any     `json:"sized"`
		Clamped map[string]float64 `json:"clamped"`
	} `json:"windows"`
}

func loadCoherenceVectors(t *testing.T) coherenceVectors {
	t.Helper()
	raw, err := os.ReadFile("testdata/coherence-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v coherenceVectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func vectorConfig(t *testing.T, raw json.RawMessage) *config.Config {
	t.Helper()
	cfg := &config.Config{}
	if err := json.Unmarshal(raw, cfg); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func configMap(t *testing.T, cfg *config.Config) map[string]any {
	t.Helper()
	m, err := identityOf(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// pythonViolations is a list of Violation in the vectors' [rule, detail, kept] form.
func pythonViolations(found []Violation) [][3]any {
	out := [][3]any{}
	for _, v := range found {
		kept := []any{}
		for _, k := range v.Kept {
			kept = append(kept, k)
		}
		out = append(out, [3]any{v.Rule, v.Detail, kept})
	}
	return out
}

func TestCoherenceRulesMatchPythonlib(t *testing.T) {
	for i, c := range loadCoherenceVectors(t).Rules {
		keep := map[string]bool{}
		for _, k := range c.Keep {
			keep[k] = true
		}
		found, err := ValidateCoherence(vectorConfig(t, c.Config), c.OS)
		if err != nil {
			t.Fatal(err)
		}
		if got := pythonViolations(found); !reflect.DeepEqual(got, c.Validate) {
			t.Errorf("case %d %s %s validate:\n got %v\nwant %v", i, c.OS, c.Config, got, c.Validate)
		}

		cfg := vectorConfig(t, c.Config)
		if found, err = ApplyCoherence(cfg, c.OS, keep); err != nil {
			t.Fatal(err)
		}
		if got := pythonViolations(found); !reflect.DeepEqual(got, c.Apply) {
			t.Errorf("case %d %s %s apply:\n got %v\nwant %v", i, c.OS, c.Config, got, c.Apply)
		}
		if got := configMap(t, cfg); !reflect.DeepEqual(got, c.Applied) {
			t.Errorf("case %d %s %s applied:\n got %v\nwant %v", i, c.OS, c.Config, got, c.Applied)
		}

		cfg = vectorConfig(t, c.Config)
		if found, err = DropIncoherentSourceValues(cfg, c.OS, keep); err != nil {
			t.Fatal(err)
		}
		if got := pythonViolations(found); !reflect.DeepEqual(got, c.Drop) {
			t.Errorf("case %d %s %s drop:\n got %v\nwant %v", i, c.OS, c.Config, got, c.Drop)
		}
		if got := configMap(t, cfg); !reflect.DeepEqual(got, c.Dropped) {
			t.Errorf("case %d %s %s dropped:\n got %v\nwant %v", i, c.OS, c.Config, got, c.Dropped)
		}
	}
}

func TestScreenRepairsMatchPythonlib(t *testing.T) {
	for i, c := range loadCoherenceVectors(t).Screens {
		cfg := vectorConfig(t, c.Config)
		if err := repairSourceScreen(cfg, Options{}, c.OS); err != nil {
			t.Fatal(err)
		}
		if got := configMap(t, cfg); !reflect.DeepEqual(got, c.Repaired) {
			t.Errorf("case %d %s:\n got %v\nwant %v", i, c.Config, got, c.Repaired)
		}
	}
}

func TestZoomedRatioRepairMatchesPythonlib(t *testing.T) {
	for i, c := range loadCoherenceVectors(t).Ratios {
		cfg := vectorConfig(t, c.Config)
		opts := Options{Fingerprint: Fingerprint{"window": map[string]any{"devicePixelRatio": c.Drawn}}}
		if c.Scale != nil {
			opts.DevPixelsPerPx = *c.Scale
		}
		if err := repairSourceScreen(cfg, opts, c.OS); err != nil {
			t.Fatal(err)
		}
		if got := configMap(t, cfg); !reflect.DeepEqual(got, c.Repaired) {
			t.Errorf("case %d %s %v:\n got %v\nwant %v", i, c.OS, c.Drawn, got, c.Repaired)
		}
	}
}

// #618: handle_window_size, then clamp_window_position on what it placed.
func TestWindowSizeMatchesPythonlib(t *testing.T) {
	for _, c := range loadCoherenceVectors(t).Windows {
		fp := Fingerprint{"screen": c.Screen, "window": c.Window}
		setWindowSize(fp, c.Size[0], c.Size[1])
		if got := fp["window"]; !reflect.DeepEqual(got, c.Sized) {
			t.Errorf("%v %v: window %v, want %v", c.Screen, c.Size, got, c.Sized)
		}
		raw, err := json.Marshal(c.Clamped)
		if err != nil {
			t.Fatal(err)
		}
		cfg := &config.Config{}
		if err := json.Unmarshal(raw, cfg); err != nil {
			t.Fatal(err)
		}
		x, y := int32(c.Sized["screenX"].(float64)), int32(c.Sized["screenY"].(float64))
		cfg.WindowScreenX, cfg.WindowScreenY = &x, &y
		clampWindowPosition(cfg, nil)
		if float64(x) != c.Clamped["window.screenX"] || float64(y) != c.Clamped["window.screenY"] {
			t.Errorf("%v %v: clamped to %d,%d, want %v,%v", c.Screen, c.Size, x, y, c.Clamped["window.screenX"], c.Clamped["window.screenY"])
		}
	}
}

// ci/tests/test_goapi_core_count_vectors.py generates the rows from pythonlib.
func TestFitCoreCountMatchesPythonlib(t *testing.T) {
	data, err := os.ReadFile("../../testdata/fit-core-count-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows [][5]any
	if err := json.Unmarshal(data, &rows); err != nil || len(rows) == 0 {
		t.Fatalf("%d rows, %v", len(rows), err)
	}
	for _, r := range rows {
		cores, targetOS, renderer, arch := uint32(r[0].(float64)), r[1].(string), r[2].(string), r[3].(string)
		if got, want := FitCoreCount(cores, targetOS, renderer, arch), uint32(r[4].(float64)); got != want {
			t.Errorf("FitCoreCount(%d, %q, %q, %q) = %d, want %d", cores, targetOS, renderer, arch, got, want)
		}
	}
}
