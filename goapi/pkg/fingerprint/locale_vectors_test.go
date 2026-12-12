package fingerprint_test

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"testing"

	"github.com/lang315/camoufox/goapi/internal/errs"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// testdata/locale-vectors.json is what pythonlib's handle_locales answers;
// ci/tests/test_goapi_locale_vectors.py regenerates it and fails on drift.
func TestHandleLocalesMatchesPythonlib(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/locale-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Input    any               `json:"input"`
		Uniform  float64           `json:"uniform"`
		Config   map[string]string `json:"config"`
		Error    *string           `json:"error"`
		Warnings int               `json:"warnings"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		var locales []string
		switch v := c.Input.(type) {
		case string:
			locales = []string{v}
		case []any:
			for _, l := range v {
				locales = append(locales, l.(string))
			}
		}
		got, err := fingerprint.HandleLocales(locales, func() float64 { return c.Uniform })
		if c.Config == nil {
			// Python's plain ValueError, for a territory with no data, is InvalidLocale here.
			if !errors.Is(err, errs.InvalidLocale) {
				t.Errorf("%q: error %v, want InvalidLocale", locales, err)
			} else if c.Error != nil && err.Error() != "camoufox: "+*c.Error &&
				// Kosovo is not in the territory table (nothing of it normalizes), so
				// the error names the input where Python names the drawn tag.
				!slices.Equal(locales, []string{"XK"}) {
				t.Errorf("%q: error %q, want %q", locales, err, *c.Error)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q at %v: %v, want %v", locales, c.Uniform, err, c.Config)
			continue
		}
		config := map[string]string{}
		for k, v := range map[string]string{
			"locale:language": got.Language, "locale:script": got.Script,
			"locale:region": got.Region, "locale:all": got.All,
		} {
			if v != "" {
				config[k] = v
			}
		}
		if !maps.Equal(config, c.Config) || got.NoRegion != c.Warnings {
			t.Errorf("%q at %v: %v with %d warnings, want %v with %d",
				locales, c.Uniform, config, got.NoRegion, c.Config, c.Warnings)
		}
	}
}
