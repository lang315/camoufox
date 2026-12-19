package fingerprint_test

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"strconv"
	"testing"

	"github.com/lang315/camoufox/goapi/internal/errs"
	"github.com/lang315/camoufox/goapi/pkg/config"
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
		Seed     uint64            `json:"seed"`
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
		got, err := fingerprint.HandleLocales(locales, c.Seed)
		if c.Config == nil {
			// Python's plain ValueError, for a territory with no data, is InvalidLocale here.
			if !errors.Is(err, errs.InvalidLocale) {
				t.Errorf("%q: error %v, want InvalidLocale", locales, err)
			} else if c.Error != nil && err.Error() != "camoufox: "+*c.Error {
				t.Errorf("%q: error %q, want %q", locales, err, *c.Error)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q at seed %v: %v, want %v", locales, c.Seed, err, c.Config)
			continue
		}
		config := localeConfig(got)
		if !maps.Equal(config, c.Config) || got.NoRegion != c.Warnings {
			t.Errorf("%q at seed %v: %v with %d warnings, want %v with %d",
				locales, c.Seed, config, got.NoRegion, c.Config, c.Warnings)
		}
	}
}

// testdata/locale-seed-vectors.json is the seed pythonlib's launch_options draws
// the locale with for an identity, and what it draws (#628);
// ci/tests/test_goapi_locale_vectors.py regenerates it and fails on drift.
func TestLocaleSeedMatchesPythonlib(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/locale-seed-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		UserAgent string            `json:"userAgent"`
		Platform  string            `json:"platform"`
		Width     uint32            `json:"width"`
		Height    uint32            `json:"height"`
		Cores     uint32            `json:"cores"`
		Salt      string            `json:"salt"`
		Seed      uint64            `json:"seed"`
		Input     string            `json:"input"`
		Config    map[string]string `json:"config"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		salt, err := strconv.ParseUint(c.Salt, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		cfg := &config.Config{
			NavigatorUserAgent: c.UserAgent, NavigatorPlatform: c.Platform,
			ScreenWidth: config.Uint32(c.Width), ScreenHeight: config.Uint32(c.Height),
			NavigatorHardwareConcurrency: config.Uint32(c.Cores),
		}
		seed := fingerprint.LocaleSeed(cfg, salt)
		if seed != c.Seed {
			t.Errorf("%s %dx%d salt %s: seed %d, want %d", c.Platform, c.Width, c.Height, c.Salt, seed, c.Seed)
			continue
		}
		got, err := fingerprint.HandleLocales([]string{c.Input}, seed)
		if err != nil {
			t.Errorf("%q at seed %d: %v", c.Input, seed, err)
			continue
		}
		want := localeConfig(got)
		if !maps.Equal(want, c.Config) {
			t.Errorf("%q at seed %d: %v, want %v", c.Input, seed, want, c.Config)
		}
	}
}

// localeConfig is what pythonlib's handle_locales writes into an empty config: each key a locale
// has a value for, and navigator.language for one with no region (#562).
func localeConfig(got fingerprint.Locales) map[string]string {
	config := map[string]string{}
	for k, v := range map[string]string{
		"locale:language": got.Language, "locale:script": got.Script,
		"locale:region": got.Region, "locale:all": got.All,
		"navigator.language": got.NavigatorLanguage(),
	} {
		if v != "" {
			config[k] = v
		}
	}
	return config
}
