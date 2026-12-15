package camoufox

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// TestManualConfigWarnsAsPythonlib replays pythonlib's warn_manual_config on
// the configs in testdata/warning-vectors.json, generated and checked by
// ci/tests/test_goapi_warning_vectors.py (#584).
func TestManualConfigWarnsAsPythonlib(t *testing.T) {
	raw, err := os.ReadFile("testdata/warning-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct {
		Config map[string]any `json:"config"`
		Warns  []string       `json:"warns"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	for _, v := range vectors {
		cfg := configOf(t, v.Config)
		warns, err := manualConfigWarnings(cfg)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, w := range warns {
			got = append(got, string(w))
		}
		if strings.Join(got, ",") != strings.Join(v.Warns, ",") {
			t.Errorf("config %v: warns %q, pythonlib %q", v.Config, got, v.Warns)
		}
	}
}

// configOf is m as a goapi Config: the keys it names in fields, the rest in Extra.
func configOf(t *testing.T, m map[string]any) *config.Config {
	t.Helper()
	raw, _ := json.Marshal(m)
	cfg := &config.Config{}
	if err := json.Unmarshal(raw, cfg); err != nil {
		t.Fatal(err)
	}
	named, err := fingerprint.CallerKeys(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for k, val := range m {
		if !named[k] {
			if cfg.Extra == nil {
				cfg.Extra = map[string]any{}
			}
			cfg.Extra[k] = val
		}
	}
	return cfg
}

// TestWarningsNameGoapiOptions: every warning goapi raises reads with goapi's
// option names, not the Python keyword arguments warnings.yml was written for,
// and ends with how to silence it where WithIKnowWhatImDoing does.
func TestWarningsNameGoapiOptions(t *testing.T) {
	keys := []leakWarning{"navigator", "locale", "geolocation", "header-ua", "viewport", "custom_fingerprint",
		"proxy_without_geoip", "ipv6_elsewhere", "ff_version", "instant_animations", "max_touch_points",
		"canvas_noise", "caller_value_incoherent",
		"block_images", "block_webgl", "disable_coop", "apple_silicon_cores"}
	for _, key := range keys {
		text := key.text()
		for _, python := range []string{"`os`", "`screen`", "`locale`", "geoip=", "`geoip`", "canvas_noise", "i_know_what_im_doing"} {
			if strings.Contains(text, python) {
				t.Errorf("%s: %q names Python's %s", key, text, python)
			}
		}
		hinted := strings.HasSuffix(text, "\nIf this is intentional, pass `WithIKnowWhatImDoing()`.")
		if want := key != "proxy_without_geoip" && key != "caller_value_incoherent"; hinted != want {
			t.Errorf("%s: ends with the WithIKnowWhatImDoing hint %v, want %v", key, hinted, want)
		}
	}
	for key := range goapiTexts {
		if _, ok := warningTexts[string(key)]; !ok {
			t.Errorf("goapi's own text for %q, a key warnings.yml no longer has", key)
		}
	}
}
