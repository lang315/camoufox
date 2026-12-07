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
		Config   json.RawMessage `json:"config"`
		Repaired map[string]any  `json:"repaired"`
	} `json:"screens"`
	Ratios []struct {
		OS       string         `json:"os"`
		Drawn    float64        `json:"drawn"`
		Scale    *float64       `json:"scale"`
		Zoomed   bool           `json:"zoomed"`
		Repaired map[string]any `json:"repaired"`
	} `json:"ratios"`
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
		if err := repairImplausibleScreen(cfg); err != nil {
			t.Fatal(err)
		}
		if got := configMap(t, cfg); !reflect.DeepEqual(got, c.Repaired) {
			t.Errorf("case %d %s:\n got %v\nwant %v", i, c.Config, got, c.Repaired)
		}
	}
}

func TestZoomedRatioRepairMatchesPythonlib(t *testing.T) {
	for i, c := range loadCoherenceVectors(t).Ratios {
		cfg := vectorConfig(t, json.RawMessage(`{"screen.width": 1760, "screen.height": 990,
			"screen.availWidth": 1760, "screen.availHeight": 946, "screen.availLeft": 0, "screen.availTop": 0,
			"window.outerWidth": 1760, "window.outerHeight": 953, "window.innerWidth": 1760,
			"window.innerHeight": 807, "window.screenX": -7, "window.screenY": -7}`))
		scale := 0.0
		if c.Scale != nil {
			scale = *c.Scale
		}
		fp := Fingerprint{"window": map[string]any{"devicePixelRatio": c.Drawn}}
		zoomed, err := repairZoomedRatio(cfg, fp, c.OS, scale)
		if err != nil {
			t.Fatal(err)
		}
		if zoomed != c.Zoomed {
			t.Errorf("case %d: zoomed %v, want %v", i, zoomed, c.Zoomed)
		}
		if !zoomed {
			// Python's vector keeps the drawn ratio in config; the launch sets none.
			cfg.WindowDevicePixelRatio = config.Float64(c.Drawn)
		}
		if got := configMap(t, cfg); !reflect.DeepEqual(got, c.Repaired) {
			t.Errorf("case %d %s %v:\n got %v\nwant %v", i, c.OS, c.Drawn, got, c.Repaired)
		}
	}
}
