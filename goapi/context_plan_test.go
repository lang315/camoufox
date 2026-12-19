package camoufox

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/juggler"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

func planOf(t *testing.T, b *Browser, opts ...ContextOption) *contextPlan {
	t.Helper()
	var co contextConfig
	for _, o := range opts {
		o(&co)
	}
	plan, err := b.planContext(context.Background(), co)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

// A context's init script claims the OS it asked for, with the user agent the
// browser sends for it.
func TestAContextIdentityClaimsItsOS(t *testing.T) {
	b := &Browser{info: juggler.BrowserGetInfoResult{Version: "Firefox/152.0"}, window: launchWindow{outer: [2]uint32{1280, 1040}}}
	for os, platform := range map[string]string{"windows": `"Win32"`, "macos": `"MacIntel"`, "linux": `"Linux x86_64"`} {
		plan := planOf(t, b, WithContextOS(os))
		if !strings.Contains(plan.initScript, "w.setNavigatorPlatform("+platform+")") {
			t.Errorf("a %s context's init script:\n%s\nwant navigator.platform %s", os, plan.initScript, platform)
		}
		if !strings.Contains(plan.userAgent, "Firefox/152.0") {
			t.Errorf("a %s context's user agent %q, want the browser's Firefox 152", os, plan.userAgent)
		}
	}
}

// A proxied context is placed where the proxy exits, as place_at_exit: the
// exit's timezone, a locale of its country, its IP for WebRTC and its position.
func TestAProxiedContextIsPlacedAtTheExit(t *testing.T) {
	t.Cleanup(SetProxyExitGeo(func(context.Context, *proxy.Proxy, time.Duration) (*proxy.GeoInfo, error) {
		return &proxy.GeoInfo{IP: "203.0.113.9", Timezone: "Europe/Berlin", CountryISO: "DE", Latitude: 52.5, Longitude: 13.4}, nil
	}))
	b := &Browser{info: juggler.BrowserGetInfoResult{Version: "Firefox/152.0"}, window: launchWindow{outer: [2]uint32{1280, 1040}}}
	plan := planOf(t, b, WithContextProxy(proxy.Proxy{Server: "http://127.0.0.1:1"}))
	if plan.timezone != "Europe/Berlin" || !strings.HasSuffix(plan.locale, "-DE") {
		t.Errorf("timezone %q locale %q, want the exit's Europe/Berlin and a German locale", plan.timezone, plan.locale)
	}
	if !strings.Contains(plan.initScript, `w.setWebRTCIPv4("203.0.113.9")`) {
		t.Errorf("init script:\n%s\nwant the exit IP for WebRTC", plan.initScript)
	}
	if g := plan.geolocation; g == nil || g.Latitude != 52.5 || g.Longitude != 13.4 {
		t.Errorf("geolocation %v, want the exit's 52.5, 13.4", g)
	}

	// A WebRTC IP and a position the caller set are kept.
	plan = planOf(t, b, WithContextProxy(proxy.Proxy{Server: "http://127.0.0.1:1"}), WithContextWebRTCIP("2001:db8::2"), WithContextGeolocation(1, 2))
	if !strings.Contains(plan.initScript, `w.setWebRTCIPv6("2001:db8::2")`) || plan.geolocation.Latitude != 1 {
		t.Errorf("init script:\n%s\ngeolocation %v: want the caller's WebRTC IP and position", plan.initScript, plan.geolocation)
	}
}

// #783: no language of the exit's country has a Firefox build, so the placement fails, and the
// error names what works: NewContext takes no locale, but a launch's proxy can be placed by its config.
func TestAContextAtAnExitWithNoShippedLanguageNamesTheWayOut(t *testing.T) {
	t.Cleanup(SetProxyExitGeo(func(context.Context, *proxy.Proxy, time.Duration) (*proxy.GeoInfo, error) {
		return &proxy.GeoInfo{IP: "203.0.113.9", Timezone: "Atlantic/Faroe", CountryISO: "FO", Latitude: 62, Longitude: -6.8}, nil
	}))
	b := &Browser{info: juggler.BrowserGetInfoResult{Version: "Firefox/152.0"}, window: launchWindow{outer: [2]uint32{1280, 1040}}}
	_, err := b.planContext(context.Background(), contextConfig{proxy: &proxy.Proxy{Server: "http://127.0.0.1:1"}})
	if !errors.Is(err, ErrUnknownTerritory) || !strings.Contains(err.Error(), "No language of FO has a Firefox build") || !strings.Contains(err.Error(), "WithProxy") {
		t.Errorf("got %v, want an ErrUnknownTerritory naming FO and the way out through WithProxy", err)
	}
}

// #732: a context's preset does not pin its identity, as Python's NewContext:
// from_preset draws a fresh salt, so two contexts of one preset draw their own
// fonts (the voices share that seed, but most Windows draws are the stock list).
func TestTwoContextsOfOnePresetDrawTheirOwnIdentity(t *testing.T) {
	seedContexts(t)
	b := &Browser{info: juggler.BrowserGetInfoResult{Version: "Firefox/152.0"}, window: launchWindow{outer: [2]uint32{1280, 1040}}}
	preset := fingerprint.Preset{
		Navigator: fingerprint.PresetNavigator{Platform: "Win32", UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:152.0) Gecko/20100101 Firefox/152.0"},
		Screen:    fingerprint.PresetScreen{Width: 1920, Height: 1080, ColorDepth: 24, DevicePixelRatio: 1},
	}
	draw := func(seed uint64) *contextPlan {
		contextRand = func() *rand.Rand { return rand.New(rand.NewPCG(seed, 732)) }
		return planOf(t, b, WithContextPreset(preset))
	}
	first, second := draw(1), draw(2)
	if slices.Equal(first.fonts, second.fonts) {
		t.Errorf("two contexts of one preset drew the same %d fonts", len(first.fonts))
	}
}
