package camoufox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// #551: geoip draws the locale from the exit IP's country, as Python's
// geoip=True does through locales.SELECTOR.from_region.
func TestGeoIPDrawsTheLocaleFromTheCountry(t *testing.T) {
	for _, country := range []string{"DE", "CH", "TW"} {
		want, err := fingerprint.TerritoryLocale(country, 7)
		if err != nil {
			t.Fatal(err)
		}
		cfg := &config.Config{}
		if err := applyGeo(cfg, &proxy.GeoInfo{CountryISO: country}, 7, false, false); err != nil {
			t.Fatal(err)
		}
		if got := (fingerprint.Locale{Language: cfg.LocaleLanguage, Script: cfg.LocaleScript, Region: cfg.LocaleRegion}); got != want {
			t.Errorf("%s: got %+v, want %+v", country, got, want)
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
		if err := applyGeo(cfg, &proxy.GeoInfo{CountryISO: "ZZ"}, 0, false, false); err != nil {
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
	for _, country := range []string{"ZZ", "", "FO", "AQ"} {
		err := applyGeo(&config.Config{}, &proxy.GeoInfo{CountryISO: country}, 0, false, false)
		if err == nil || !strings.Contains(err.Error(), country) {
			t.Errorf("%q: got %v, want an error naming the country", country, err)
			continue
		}
		// Every way out that works: a locale, the position with WithGeoIP unset, or no geoip.
		for _, way := range []string{"WithLocale", "locale:language", "geolocation:latitude", "WithGeoIP(false)"} {
			if !strings.Contains(err.Error(), way) {
				t.Errorf("%q: %v does not name %s", country, err, way)
			}
		}
	}
}

// #784: a caller's locale is read before the draw, so an exit in a country with no locale data
// fails nothing when the caller chose one. WithLocale was the case that still drew, to fail as
// Python did; the config keys already skipped it, and stay as the control.
func TestPlanLaunchCallersLocaleGetsPastAnExitWithNoShippedLanguage(t *testing.T) {
	stubExit(t, proxy.GeoInfo{IP: "203.0.113.7", CountryISO: "FO", Timezone: "Atlantic/Faroe", Latitude: 62.01, Longitude: -6.77})
	exit := WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"})
	for name, opt := range map[string]Option{
		"WithLocale":              WithLocale("fr-FR"),
		"locale:language":         WithConfig(&config.Config{LocaleLanguage: "fr"}),
		"navigator.language":      WithConfig(&config.Config{NavigatorLanguage: "fr-FR"}),
		"headers.Accept-Language": WithConfig(&config.Config{HeadersAcceptLanguage: "fr-FR"}),
	} {
		plan, _ := planWith(t, exit, opt)
		c := plan.cfg
		if c.Timezone != "Atlantic/Faroe" || c.GeolocationLatitude == nil || *c.GeolocationLatitude != 62.01 || c.WebRTCIPv4 != "203.0.113.7" {
			t.Errorf("%s: the exit's place was not applied: %+v", name, c)
		}
		if name == "WithLocale" && (c.LocaleLanguage != "fr" || c.LocaleRegion != "FR") {
			t.Errorf("%s: locale %q-%q", name, c.LocaleLanguage, c.LocaleRegion)
		}
	}

	// A bare territory with no shipped language is still an error, as the caller's own locale.
	lc := newLaunchConfig(WithExecutablePath(plannedBuild(t)), WithHeadless(true), WithEnv("PATH=/usr/bin"),
		WithRand(rand.New(rand.NewPCG(1, 2))), exit, WithLocale("FO"))
	if _, err := planLaunch(context.Background(), lc, "linux", &bytes.Buffer{}); !errors.Is(err, ErrUnknownTerritory) ||
		!strings.Contains(err.Error(), "No language of FO has a Firefox build") {
		t.Errorf("WithLocale(FO): %v", err)
	}
}

// Skipping the draw moves no other draw: the draw has its own seed stream (LocaleSeed), so the
// launch behind the exit is the launch without one plus the exit's place, key for key.
func TestPlanLaunchSkippingTheLocaleDrawMovesNoOtherDraw(t *testing.T) {
	stubExit(t, proxy.GeoInfo{IP: "203.0.113.7", CountryISO: "FO", Timezone: "Atlantic/Faroe", Latitude: 62.01, Longitude: -6.77})
	exe := plannedBuild(t)
	keys := func(opts ...Option) map[string]any {
		plan, _ := planWith(t, append([]Option{WithExecutablePath(exe), WithCanvasPlaceholder(false), WithLocale("fr-FR")}, opts...)...)
		raw, err := plan.cfg.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		maps.DeleteFunc(out, func(k string, _ any) bool {
			return k == "timezone" || strings.HasPrefix(k, "geolocation:") || strings.HasPrefix(k, "webrtc:ip")
		})
		return out
	}
	placed := keys(WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}))
	if plain := keys(); !reflect.DeepEqual(placed, plain) {
		t.Errorf("the exit moved a draw: %v against %v", placed, plain)
	}
}

// #783: a geoip launch claims only a language Firefox ships a build for. German CLDR lists bar
// and nds for Germany, and Firefox has no build for either.
func TestPlanLaunchGeoIPGermanyClaimsAShippedLanguage(t *testing.T) {
	stubExit(t, proxy.GeoInfo{IP: "203.0.113.7", CountryISO: "DE", Timezone: "Europe/Berlin", Latitude: 52.52, Longitude: 13.4})
	exe := plannedBuild(t)
	seen := map[string]bool{}
	for seed := uint64(0); seed < 80; seed++ {
		plan, _ := planWith(t, WithExecutablePath(exe), WithRand(rand.New(rand.NewPCG(seed, 2))),
			WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}))
		seen[plan.cfg.LocaleLanguage] = true
	}
	if seen["bar"] || seen["nds"] || !seen["de"] {
		t.Errorf("languages claimed from a German exit: %v", seen)
	}
}

// #562: the language-tags registry has no region for Kosovo, so a browser built for it
// reports its language alone. The identity claims one of territoryInfo.xml's languages for XK
// with no region, and says it through navigator.language, which the browser reads when the
// language and region pair is not complete (locale-spoofing.patch, CamoufoxWindow.sys.mjs).
func TestPlanLaunchGeoIPKosovoClaimsItsLanguageWithNoRegion(t *testing.T) {
	stubExit(t, proxy.GeoInfo{IP: "203.0.113.7", CountryISO: "XK", Timezone: "Europe/Belgrade", Latitude: 42.66, Longitude: 21.17})
	exe := plannedBuild(t)
	for seed := uint64(0); seed < 40; seed++ {
		plan, _ := planWith(t, WithExecutablePath(exe), WithRand(rand.New(rand.NewPCG(seed, 2))),
			WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}))
		c := plan.cfg
		if !slices.Contains([]string{"sq", "sr"}, c.LocaleLanguage) || c.LocaleRegion != "" || c.NavigatorLanguage != c.LocaleLanguage {
			t.Fatalf("seed %d: language %q, region %q, navigator.language %q", seed, c.LocaleLanguage, c.LocaleRegion, c.NavigatorLanguage)
		}
		if _, set := plan.prefs["browser.search.region"]; set {
			t.Errorf("seed %d: a region-less locale set browser.search.region", seed)
		}
	}
}

// A caller's navigator.language keeps the whole locale theirs: geoip's region-less one is not
// written over it.
func TestPlanLaunchGeoIPKosovoKeepsTheCallersNavigatorLanguage(t *testing.T) {
	stubExit(t, proxy.GeoInfo{IP: "203.0.113.7", CountryISO: "XK", Timezone: "Europe/Belgrade", Latitude: 42.66, Longitude: 21.17})
	plan, _ := planWith(t, WithConfig(&config.Config{NavigatorLanguage: "de-DE"}),
		WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}))
	if c := plan.cfg; c.NavigatorLanguage != "de-DE" || c.LocaleLanguage != "" {
		t.Errorf("navigator.language %q, locale:language %q", c.NavigatorLanguage, c.LocaleLanguage)
	}
}

// A navigator.language the caller set is theirs whatever it equals: WithLocale and geoip never
// clear it, and a region-less locale does not replace it.
func TestNavigatorLanguageTheCallerSetSurvivesALocale(t *testing.T) {
	stubExit(t, proxy.GeoInfo{IP: "203.0.113.7", CountryISO: "XK", Timezone: "Europe/Belgrade", Latitude: 42.6629, Longitude: 21.1655})
	for name, opts := range map[string][]Option{
		"locale fr-FR": {WithLocale("fr-FR")},
		"locale XK":    {WithLocale("XK")},
		"geoip":        {WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"})},
	} {
		own := &config.Config{NavigatorLanguage: "sq", LocaleLanguage: "sq"}
		plan, _ := planWith(t, append([]Option{WithConfig(own)}, opts...)...)
		if got := plan.cfg.NavigatorLanguage; got != "sq" {
			t.Errorf("%s: the caller's navigator.language became %q", name, got)
		}
	}
	// Over the carrier of the drawn locale, too: the caller's value is not replaced by the language.
	plan, _ := planWith(t, WithConfig(&config.Config{NavigatorLanguage: "de-DE"}), WithLocale("XK"))
	if got := plan.cfg.NavigatorLanguage; got != "de-DE" {
		t.Errorf("WithLocale(XK) replaced the caller's navigator.language with %q", got)
	}
}

// A WithLocale after a Kosovo geoip draw leaves nothing of the draw: geoip writes no locale of its
// own, so there is no carrier to clear.
func TestPlanLaunchLocaleAfterAKosovoExitLeavesNothingOfIt(t *testing.T) {
	stubExit(t, proxy.GeoInfo{IP: "203.0.113.7", CountryISO: "XK", Timezone: "Europe/Belgrade", Latitude: 42.6629, Longitude: 21.1655})
	plan, _ := planWith(t, WithLocale("fr-FR"), WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}))
	if c := plan.cfg; c.LocaleLanguage != "fr" || c.LocaleRegion != "FR" || c.NavigatorLanguage != "" {
		t.Errorf("language %q, region %q, navigator.language %q", c.LocaleLanguage, c.LocaleRegion, c.NavigatorLanguage)
	}
}

// A WithLocale("XK") replaces a region the caller's config set, as handle_locales does.
func TestPlanLaunchLocaleKosovoReplacesARegionTheCallerSet(t *testing.T) {
	plan, _ := planWith(t, WithConfig(&config.Config{LocaleRegion: "FR"}), WithLocale("XK"))
	if c := plan.cfg; c.LocaleRegion != "" || c.NavigatorLanguage != c.LocaleLanguage || c.LocaleLanguage == "" {
		t.Errorf("language %q, region %q, navigator.language %q", c.LocaleLanguage, c.LocaleRegion, c.NavigatorLanguage)
	}
}

// ip-api sends upper case; Python upper-cases the code before from_region all the same.
func TestGeoIPReadsTheCountryInAnyCase(t *testing.T) {
	cfg := &config.Config{}
	if err := applyGeo(cfg, &proxy.GeoInfo{CountryISO: "de"}, 0, false, false); err != nil || cfg.LocaleRegion != "DE" {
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

// #562: a context behind a proxy that exits in Kosovo is placed at its exit with the language alone,
// where it used to fail the context because the registry has no region for it.
func TestPlanContextAtAKosovoExitClaimsItsLanguageWithNoRegion(t *testing.T) {
	seedContexts(t)
	exit := proxyExitGeo
	t.Cleanup(func() { proxyExitGeo = exit })
	proxyExitGeo = func(context.Context, *proxy.Proxy, time.Duration) (*proxy.GeoInfo, error) {
		return &proxy.GeoInfo{IP: "203.0.113.7", CountryISO: "XK", Timezone: "Europe/Belgrade", Latitude: 42.6629, Longitude: 21.1655}, nil
	}
	plan, err := cpuBrowser("").planContext(context.Background(), contextConfig{os: "linux", proxy: &proxy.Proxy{Server: "http://proxy.example:8080"}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains([]string{"sq", "sr"}, plan.locale) {
		t.Errorf("the context claims locale %q", plan.locale)
	}
}
