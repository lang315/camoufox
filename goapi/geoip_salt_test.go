package camoufox

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// #686: Python takes the identity salt and draws the fingerprint before geoip,
// and draws geoip's locale with numpy's own generator. The exit IP's country
// therefore moves no draw of the identity, seeded or pinned. Voices follow the
// locale on purpose (the Windows display pack), so they are not compared.
func TestPlanLaunchGeoIPMovesNothingElse(t *testing.T) {
	identity := func(country string, cfg *config.Config) string {
		old := geoLookup
		geoLookup = func(context.Context, *proxy.Proxy, string, time.Duration, io.Writer) (*proxy.GeoInfo, error) {
			return &proxy.GeoInfo{IP: "203.0.113.7", CountryISO: country, Timezone: "Europe/Berlin", Latitude: 52.5, Longitude: 13.4}, nil
		}
		t.Cleanup(func() { geoLookup = old })
		plan, _ := planWith(t, WithCanvasPlaceholder(false), WithConfig(cfg),
			WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}))
		c := plan.cfg
		if c.CanvasSeed == nil || c.LocaleRegion != country {
			t.Fatalf("%s: canvas seed %v, region %q", country, c.CanvasSeed, c.LocaleRegion)
		}
		raw, err := json.Marshal([]any{c.Fonts, c.WebGLVendor, c.WebGLRenderer, *c.CanvasSeed})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}

	// A caller's locale leaves nothing for geoip to draw, so any difference is
	// the draw's: it moves the salt and every draw after it.
	drawn := identity("DE", &config.Config{})
	if kept := identity("DE", &config.Config{LocaleLanguage: "de", LocaleRegion: "DE"}); drawn != kept {
		t.Errorf("seeded identity: geoip's locale draw moved it:\n%s\n%s", drawn, kept)
	}
	if ch := identity("CH", &config.Config{}); drawn != ch {
		t.Errorf("seeded identity: DE and CH exits differ:\n%s\n%s", drawn, ch)
	}
	// A caller's user agent pins the salt, taken before geoip writes anything.
	plan, _ := planWith(t)
	ua := plan.cfg.NavigatorUserAgent
	pinned := func(country string) string { return identity(country, &config.Config{NavigatorUserAgent: ua}) }
	if de, ch := pinned("DE"), pinned("CH"); de != ch {
		t.Errorf("pinned identity: DE and CH exits differ:\n%s\n%s", de, ch)
	}
}

// Python merges a preset before geoip's setdefault, so a preset's timezone
// stays over the exit's.
func TestPlanLaunchGeoIPKeepsThePresetsTimezone(t *testing.T) {
	old := geoLookup
	geoLookup = func(context.Context, *proxy.Proxy, string, time.Duration, io.Writer) (*proxy.GeoInfo, error) {
		return &proxy.GeoInfo{CountryISO: "DE", Timezone: "Europe/Berlin"}, nil
	}
	t.Cleanup(func() { geoLookup = old })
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
	old := geoLookup
	geoLookup = func(context.Context, *proxy.Proxy, string, time.Duration, io.Writer) (*proxy.GeoInfo, error) {
		return &proxy.GeoInfo{CountryISO: "JP", Timezone: "Asia/Tokyo"}, nil
	}
	t.Cleanup(func() { geoLookup = old })
	plan, _ := planWith(t, WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}))
	for _, v := range plan.cfg.Voices {
		if strings.HasPrefix(v.Lang, "ja") {
			return
		}
	}
	t.Errorf("%s: no Japanese voice in %v", plan.cfg.LocaleLanguage, plan.cfg.Voices)
}

// geoip does not depend on a drawn fingerprint: without one the config still
// gets the exit's place.
func TestPlanLaunchGeoIPWithoutAFingerprint(t *testing.T) {
	old := geoLookup
	geoLookup = func(context.Context, *proxy.Proxy, string, time.Duration, io.Writer) (*proxy.GeoInfo, error) {
		return &proxy.GeoInfo{IP: "203.0.113.7", CountryISO: "KR", Timezone: "Asia/Seoul", Latitude: 37.57, Longitude: 126.98}, nil
	}
	t.Cleanup(func() { geoLookup = old })
	plan, _ := planWith(t, WithNoFingerprint(), WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}))
	c := plan.cfg
	if c.Timezone != "Asia/Seoul" || c.LocaleRegion != "KR" || c.WebRTCIPv4 != "203.0.113.7" || c.GeolocationLatitude == nil {
		t.Errorf("timezone %q, region %q, webrtc %q, latitude %v", c.Timezone, c.LocaleRegion, c.WebRTCIPv4, c.GeolocationLatitude)
	}
}
