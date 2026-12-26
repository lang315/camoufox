package camoufox

import (
	"context"
	"encoding/json"
	"errors"
	"io"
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

// stubExit places every geoip exit at info until the test ends.
func stubExit(t *testing.T, info proxy.GeoInfo) {
	t.Cleanup(SetGeoLookup(func(context.Context, *proxy.Proxy, string, time.Duration, io.Writer) (*proxy.GeoInfo, error) {
		g := info
		return &g, nil
	}))
}

// #686: Python takes the identity salt and draws the fingerprint before geoip,
// and draws geoip's locale from the identity's seed (#628). Neither geoip nor the
// exit IP's country therefore moves a draw of the identity, seeded or pinned.
// Voices follow the locale on purpose (the Windows display pack).
func TestPlanLaunchGeoIPMovesNothingElse(t *testing.T) {
	exe := plannedBuild(t) // one build, so the addon paths match
	identity := func(country string, cfg *config.Config) map[string]any {
		stubExit(t, proxy.GeoInfo{IP: "203.0.113.7", CountryISO: country, Timezone: "Europe/Berlin", Latitude: 52.5, Longitude: 13.4})
		plan, _ := planWith(t, WithExecutablePath(exe), WithCanvasPlaceholder(false), WithConfig(cfg),
			WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}))
		c := plan.cfg
		if c.CanvasSeed == nil || c.LocaleRegion != country {
			t.Fatalf("%s: canvas seed %v, region %q", country, c.CanvasSeed, c.LocaleRegion)
		}
		raw, err := c.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		var keys map[string]any
		if err := json.Unmarshal(raw, &keys); err != nil {
			t.Fatal(err)
		}
		maps.DeleteFunc(keys, func(k string, _ any) bool { // what geoip owns
			return k == "timezone" || k == "voices" || strings.HasPrefix(k, "locale:") ||
				strings.HasPrefix(k, "geolocation:") || strings.HasPrefix(k, "webrtc:ip")
		})
		return keys
	}
	same := func(name string, a, b map[string]any) {
		var moved []string
		all := maps.Clone(a)
		maps.Copy(all, b)
		for k := range all {
			if !reflect.DeepEqual(a[k], b[k]) {
				moved = append(moved, k)
			}
		}
		if slices.Sort(moved); len(moved) > 0 {
			t.Errorf("%s: moved %v", name, moved)
		}
	}

	// A caller's locale leaves nothing for geoip to draw, so any difference is
	// the draw's: it moves the salt and every draw after it.
	drawn := identity("DE", &config.Config{})
	same("seeded identity, geoip's locale draw", drawn, identity("DE", &config.Config{LocaleLanguage: "de", LocaleRegion: "DE"}))
	same("seeded identity, DE and CH exits", drawn, identity("CH", &config.Config{}))
	// A caller's user agent pins the salt, taken before geoip writes anything.
	plan, _ := planWith(t)
	ua := plan.cfg.NavigatorUserAgent
	pinned := func(country string) map[string]any { return identity(country, &config.Config{NavigatorUserAgent: ua}) }
	same("pinned identity, DE and CH exits", pinned("DE"), pinned("CH"))
}

// Under WithRand geoip's locale draw is seeded too. IN has many locales, none
// dominant, so an unseeded draw would differ between two launches.
func TestPlanLaunchGeoIPLocaleFollowsTheSeed(t *testing.T) {
	stubExit(t, proxy.GeoInfo{CountryISO: "IN", Timezone: "Asia/Kolkata"})
	for seed := range uint64(8) {
		drawn := func() string {
			plan, _ := planWith(t, WithRand(rand.New(rand.NewPCG(seed, 686))),
				WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}))
			return plan.cfg.LocaleLanguage + "-" + plan.cfg.LocaleRegion
		}
		if a, b := drawn(), drawn(); a != b {
			t.Errorf("seed %d: %s, then %s", seed, a, b)
		}
	}
}

// The launch fills in a copy, as launch_options does: a Config the caller reuses,
// after a failed lookup or for another launch, is not pinned to what this one drew.
func TestPlanLaunchLeavesTheCallersConfig(t *testing.T) {
	for name, lookupErr := range map[string]error{"failed lookup": errors.New("no route"), "successful launch": nil} {
		t.Cleanup(SetGeoLookup(func(context.Context, *proxy.Proxy, string, time.Duration, io.Writer) (*proxy.GeoInfo, error) {
			return &proxy.GeoInfo{CountryISO: "DE", Timezone: "Europe/Berlin"}, lookupErr
		}))
		addons := []string{"", "kept"} // spare capacity, as a caller's append leaves
		cfg := &config.Config{Extra: map[string]any{"audio:seed": 1.0}, Addons: addons[:0]}
		before, err := cfg.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		lc := newLaunchConfig(WithExecutablePath(plannedBuild(t)), WithHeadless(true), WithOS("windows"),
			WithEnv("PATH=/usr/bin"), WithConfig(cfg), WithUBlock(), WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}))
		if _, err := planLaunch(context.Background(), lc, "macos", io.Discard); !errors.Is(err, lookupErr) {
			t.Fatalf("%s: error %v", name, err)
		}
		after, err := cfg.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != string(before) {
			t.Errorf("%s: the caller's config %s became %.200s", name, before, after)
		}
		if !slices.Equal(addons, []string{"", "kept"}) {
			t.Errorf("%s: the launch wrote into the caller's addons: %q", name, addons)
		}
	}
}

// Python merges a preset before geoip's setdefault, so a preset's timezone
// stays over the exit's.
func TestPlanLaunchGeoIPKeepsThePresetsTimezone(t *testing.T) {
	stubExit(t, proxy.GeoInfo{CountryISO: "DE", Timezone: "Europe/Berlin"})
	preset := fingerprint.Preset{
		Navigator: fingerprint.PresetNavigator{
			UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:135.0) Gecko/20100101 Firefox/135.0",
			Platform:  "Win32", HardwareConcurrency: 8,
		},
		Timezone: "Asia/Tokyo",
	}
	plan, _ := planWith(t, WithPreset(preset), WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}))
	if plan.cfg.Timezone != "Asia/Tokyo" {
		t.Errorf("timezone %q, want the preset's Asia/Tokyo", plan.cfg.Timezone)
	}
}

// The voices are drawn for geoip's locale, though geoip now runs after the
// fingerprint: the Windows list is the display language's pack.
func TestPlanLaunchGeoIPVoices(t *testing.T) {
	stubExit(t, proxy.GeoInfo{CountryISO: "KR", Timezone: "Asia/Seoul"})
	plan, _ := planWith(t, WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}))
	if !speaks(plan.cfg, "ko") {
		t.Errorf("%s: no Korean voice in %v", plan.cfg.LocaleLanguage, plan.cfg.Voices)
	}
}

// geoip does not depend on a drawn fingerprint: without one the config still
// gets the exit's place.
func TestPlanLaunchGeoIPWithoutAFingerprint(t *testing.T) {
	stubExit(t, proxy.GeoInfo{IP: "203.0.113.7", CountryISO: "KR", Timezone: "Asia/Seoul", Latitude: 37.57, Longitude: 126.98})
	plan, _ := planWith(t, WithNoFingerprint(), WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}))
	c := plan.cfg
	if c.Timezone != "Asia/Seoul" || c.LocaleRegion != "KR" || c.WebRTCIPv4 != "203.0.113.7" || c.GeolocationLatitude == nil {
		t.Errorf("timezone %q, region %q, webrtc %q, latitude %v", c.Timezone, c.LocaleRegion, c.WebRTCIPv4, c.GeolocationLatitude)
	}
}
