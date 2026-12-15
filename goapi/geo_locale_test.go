package camoufox

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// #551: geoip draws the locale from the exit IP's country, as Python's
// geoip=True does through locales.SELECTOR.from_region.
func TestGeoIPDrawsTheLocaleFromTheCountry(t *testing.T) {
	for _, country := range []string{"DE", "CH", "TW"} {
		wantLang, wantScript, wantRegion, err := fingerprint.TerritoryLocale(country, 7)
		if err != nil {
			t.Fatal(err)
		}
		cfg := &config.Config{}
		if err := applyGeo(cfg, &proxy.GeoInfo{CountryISO: country}, 7, false); err != nil {
			t.Fatal(err)
		}
		if cfg.LocaleLanguage != wantLang || cfg.LocaleScript != wantScript || cfg.LocaleRegion != wantRegion {
			t.Errorf("%s: got %s-%s-%s, want %s-%s-%s", country, cfg.LocaleLanguage, cfg.LocaleScript, cfg.LocaleRegion, wantLang, wantScript, wantRegion)
		}
	}
}

// A locale the caller set in any field is kept whole: the drawn one is written
// as a unit or not at all, so a caller's region never pairs with a drawn
// language (#557; Python and TypeScript follow the same rule). Nothing is
// drawn, so a country with no locale data is no error then.
func TestGeoIPKeepsTheCallersLocale(t *testing.T) {
	for name, cfg := range map[string]*config.Config{
		"language": {LocaleLanguage: "fr"},
		"region":   {LocaleRegion: "AT"},
		"script":   {LocaleScript: "Latn"},
		"all":      {LocaleAll: "fr-FR, fr"},
		// The browser answers navigator.language and Accept-Language from these first.
		"navigator.language":      {NavigatorLanguage: "fr-FR"},
		"headers.Accept-Language": {HeadersAcceptLanguage: "fr-FR,fr;q=0.5"},
	} {
		want := *cfg
		if err := applyGeo(cfg, &proxy.GeoInfo{CountryISO: "XK"}, 0, false); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		locale := func(c *config.Config) [6]string {
			return [6]string{c.LocaleLanguage, c.LocaleScript, c.LocaleRegion, c.LocaleAll, c.NavigatorLanguage, c.HeadersAcceptLanguage}
		}
		if locale(cfg) != locale(&want) {
			t.Errorf("%s: the caller's locale changed: %+v", name, cfg)
		}
	}
}

// Python's from_region fails for a country it cannot draw a locale for; so does
// the launch, naming the country and the way out.
func TestGeoIPRefusesACountryWithNoLocale(t *testing.T) {
	for _, country := range []string{"XK", ""} {
		err := applyGeo(&config.Config{}, &proxy.GeoInfo{CountryISO: country}, 0, false)
		if err == nil || !strings.Contains(err.Error(), `"`+country+`"`) || !strings.Contains(err.Error(), "locale:language") {
			t.Errorf("%q: got %v, want an error naming the country and locale:language", country, err)
		}
	}
}

// ip-api sends upper case; Python upper-cases the code before from_region all the same.
func TestGeoIPReadsTheCountryInAnyCase(t *testing.T) {
	cfg := &config.Config{}
	if err := applyGeo(cfg, &proxy.GeoInfo{CountryISO: "de"}, 0, false); err != nil || cfg.LocaleRegion != "DE" {
		t.Errorf("de: got region %q, %v", cfg.LocaleRegion, err)
	}
}

// #628: the locale geoip draws belongs to the identity, as its fonts and voices
// do. A pinned identity behind one Swiss exit claims one language whatever the
// launch's generator draws, and its fonts and voices do not move with it.
func TestPlanLaunchGeoIPLocaleBelongsToThePinnedIdentity(t *testing.T) {
	stubExit(t, proxy.GeoInfo{IP: "203.0.113.7", CountryISO: "CH", Timezone: "Europe/Zurich", Latitude: 47.37, Longitude: 8.54})
	exe := plannedBuild(t)
	preset := func(cores int) fingerprint.Preset {
		return fingerprint.Preset{Navigator: fingerprint.PresetNavigator{
			UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:135.0) Gecko/20100101 Firefox/135.0",
			Platform:  "Win32", HardwareConcurrency: cores,
		}}
	}
	launch := func(p fingerprint.Preset, seed uint64) *config.Config {
		plan, _ := planWith(t, WithExecutablePath(exe), WithPreset(p), WithRand(rand.New(rand.NewPCG(seed, 2))),
			WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}))
		return plan.cfg
	}
	first := launch(preset(8), 0)
	languages := map[string]bool{first.LocaleLanguage: true}
	for seed := uint64(1); seed <= 40; seed++ {
		c := launch(preset(8), seed)
		languages[c.LocaleLanguage] = true
		if !slices.Equal(c.Fonts, first.Fonts) {
			t.Fatalf("seed %d: the fonts of one identity moved", seed)
		}
	}
	if len(languages) != 1 {
		t.Errorf("one identity behind one country claimed %d languages: %v", len(languages), languages)
	}
	// Control: the seed is what decides, so identities that differ claim several.
	others := map[string]bool{}
	for cores := 2; cores <= 64; cores += 2 {
		others[launch(preset(cores), 1).LocaleLanguage] = true
	}
	if len(others) < 2 {
		t.Errorf("32 identities behind CH all claimed %v", others)
	}
}

// #628: with no fingerprint drawn, a config that names a user agent still pins
// the identity, and utils.py hashes it before the launch writes anything into
// it. goapi hashed it after the canvas seed, so every launch claimed a language
// of its own.
func TestPlanLaunchNoFingerprintLocaleBelongsToTheCallersConfig(t *testing.T) {
	stubExit(t, proxy.GeoInfo{IP: "203.0.113.7", CountryISO: "CH", Timezone: "Europe/Zurich", Latitude: 47.37, Longitude: 8.54})
	exe := plannedBuild(t)
	launch := func(seed uint64, opt Option) string {
		cfg := &config.Config{NavigatorUserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:135.0) Gecko/20100101 Firefox/135.0"}
		plan, _ := planWith(t, WithExecutablePath(exe), WithNoFingerprint(), WithCanvasPlaceholder(false), WithConfig(cfg), opt,
			WithRand(rand.New(rand.NewPCG(seed, 2))))
		if plan.cfg.CanvasSeed == nil {
			t.Fatal("the canvas was covered, so no seed was written into the config before the salt")
		}
		return plan.cfg.LocaleLanguage
	}
	for name, opt := range map[string]Option{
		"locale": WithLocale("CH"),
		"geoip":  WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}),
	} {
		languages := map[string]bool{}
		for seed := uint64(0); seed < 40; seed++ {
			languages[launch(seed, opt)] = true
		}
		if len(languages) != 1 {
			t.Errorf("%s: one config behind one country claimed %d languages: %v", name, len(languages), languages)
		}
	}
}
