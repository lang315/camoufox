package camoufox

import (
	"math/rand/v2"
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
		wantLang, wantScript, wantRegion, err := fingerprint.TerritoryLocale(country, rand.New(rand.NewPCG(1, 2)).Float64())
		if err != nil {
			t.Fatal(err)
		}
		cfg := &config.Config{}
		if err := applyGeo(cfg, &proxy.GeoInfo{CountryISO: country}, rand.New(rand.NewPCG(1, 2))); err != nil {
			t.Fatal(err)
		}
		if cfg.LocaleLanguage != wantLang || cfg.LocaleScript != wantScript || cfg.LocaleRegion != wantRegion {
			t.Errorf("%s: got %s-%s-%s, want %s-%s-%s", country, cfg.LocaleLanguage, cfg.LocaleScript, cfg.LocaleRegion, wantLang, wantScript, wantRegion)
		}
	}
}

// A locale the caller set in any field is kept whole: the drawn one is written
// as a unit or not at all, so a caller's region never pairs with a drawn
// language (the mix #557 describes in Python). Nothing is drawn, so a country
// with no locale data is no error then.
func TestGeoIPKeepsTheCallersLocale(t *testing.T) {
	for name, cfg := range map[string]*config.Config{
		"language": {LocaleLanguage: "fr"},
		"region":   {LocaleRegion: "AT"},
		"script":   {LocaleScript: "Latn"},
		"all":      {LocaleAll: "fr-FR, fr"},
	} {
		want := *cfg
		if err := applyGeo(cfg, &proxy.GeoInfo{CountryISO: "XK"}, nil); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if cfg.LocaleLanguage != want.LocaleLanguage || cfg.LocaleScript != want.LocaleScript || cfg.LocaleRegion != want.LocaleRegion || cfg.LocaleAll != want.LocaleAll {
			t.Errorf("%s: the caller's locale changed: %+v", name, cfg)
		}
	}
}

// Python's from_region fails for a country it cannot draw a locale for; so does
// the launch, naming the country and the way out.
func TestGeoIPRefusesACountryWithNoLocale(t *testing.T) {
	for _, country := range []string{"XK", ""} {
		err := applyGeo(&config.Config{}, &proxy.GeoInfo{CountryISO: country}, nil)
		if err == nil || !strings.Contains(err.Error(), `"`+country+`"`) || !strings.Contains(err.Error(), "locale:language") {
			t.Errorf("%q: got %v, want an error naming the country and locale:language", country, err)
		}
	}
}
