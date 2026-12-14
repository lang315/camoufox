package camoufox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// #557: a caller's locale replaces geoip's language, region and script as one
// unit, so a language with no default script (zh) is asked for without one.
func TestPlanLaunchLocaleOverGeoIP(t *testing.T) {
	// Not the OS the gate pins (CAMOUFOX_TEST_OS, #345): the host's own would probe its GPU.
	t.Cleanup(SetDefaultOS(""))
	old := geoLookup
	geoLookup = func(context.Context, *proxy.Proxy, string, time.Duration, io.Writer) (*proxy.GeoInfo, error) {
		return &proxy.GeoInfo{CountryISO: "DE", Timezone: "Europe/Berlin", Latitude: 52.52, Longitude: 13.4}, nil
	}
	t.Cleanup(func() { geoLookup = old })

	for _, c := range []struct {
		locales                           []string
		language, script, region, all, ui string
	}{
		{[]string{"es-MX"}, "es", "Latn", "MX", "", "es-Latn-MX"},
		{[]string{"zh-TW"}, "zh", "", "TW", "", "zh-TW"},
		{[]string{"ja-JP, en"}, "ja", "Jpan", "JP", "ja-JP, en", "ja-Jpan-JP"},
		{[]string{"en-US", "fr-FR", "de", "en-US"}, "en", "Latn", "US", "en-US, fr-FR, de", "en-Latn-US"},
	} {
		plan, _ := planWith(t, WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}), WithLocale(c.locales...))
		cfg := plan.cfg
		got := []string{cfg.LocaleLanguage, cfg.LocaleScript, cfg.LocaleRegion, cfg.LocaleAll}
		if want := []string{c.language, c.script, c.region, c.all}; strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("%q: locale keys %q, want %q", c.locales, got, want)
		}
		if got := plan.prefs["intl.locale.requested"]; got != c.ui {
			t.Errorf("%q: intl.locale.requested %v, want %s", c.locales, got, c.ui)
		}
		if got := plan.prefs["browser.search.region"]; got != c.region {
			t.Errorf("%q: browser.search.region %v, want %s", c.locales, got, c.region)
		}
		if cfg.Timezone != "Europe/Berlin" {
			t.Errorf("%q: timezone %q, want geoip's", c.locales, cfg.Timezone)
		}
	}

	// The same for a locale given in the config: geoip adds no script to it.
	plan, _ := planWith(t, WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}),
		WithConfig(&config.Config{LocaleLanguage: "fr", LocaleRegion: "FR"}))
	if got := plan.prefs["intl.locale.requested"]; plan.cfg.LocaleScript != "" || got != "fr-FR" {
		t.Errorf("config fr-FR: script %q, intl.locale.requested %v", plan.cfg.LocaleScript, got)
	}

	// A bare language draws a region and warns, whatever WithIKnowWhatImDoing says.
	plan, warned := planWith(t, WithLocale("de"), WithIKnowWhatImDoing())
	if plan.cfg.LocaleLanguage != "de" || plan.cfg.LocaleRegion == "" {
		t.Errorf("de: %q-%q", plan.cfg.LocaleLanguage, plan.cfg.LocaleRegion)
	}
	if !strings.Contains(warned, "did not pass in a locale region") || strings.Contains(warned, "intentional") {
		t.Errorf("de: warnings %q, want no_region without the i_know suffix", warned)
	}

	lc := newLaunchConfig(WithExecutablePath(plannedBuild(t)), WithHeadless(true), WithEnv("PATH=/usr/bin"),
		WithRand(rand.New(rand.NewPCG(1, 2))), WithLocale("xx-invalid-tag-!!"))
	_, err := planLaunch(context.Background(), lc, "linux", &bytes.Buffer{})
	if !errors.Is(err, ErrInvalidLocale) || !strings.Contains(err.Error(), "Invalid locale: 'xx-invalid-tag-!!'") {
		t.Errorf("invalid tag: %v", err)
	}
}

// Python draws the locale with numpy's own generator, after the salt and the
// fingerprint's draws: under WithRand, a region drawn for a bare "de" moves
// nothing else of the identity.
func TestPlanLaunchLocaleDrawMovesNothingElse(t *testing.T) {
	identity := func(locale string, cfg *config.Config) string {
		plan, _ := planWith(t, WithCanvasPlaceholder(false), WithConfig(cfg), WithLocale(locale))
		c := plan.cfg
		if c.CanvasSeed == nil {
			t.Fatal("no canvas seed to compare")
		}
		raw, err := json.Marshal([]any{c.Fonts, c.Voices, c.WebGLVendor, c.WebGLRenderer, *c.CanvasSeed})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	if bare, full := identity("de", &config.Config{}), identity("de-DE", &config.Config{}); bare != full {
		t.Errorf("fresh identity: de and de-DE differ:\n%s\n%s", bare, full)
	}
	// A caller's user agent pins the salt, taken before the locale is written.
	plan, _ := planWith(t)
	ua := plan.cfg.NavigatorUserAgent
	pinned := func(l string) string { return identity(l, &config.Config{NavigatorUserAgent: ua}) }
	if de, at := pinned("de-DE"), pinned("de-AT"); de != at {
		t.Errorf("pinned identity: de-DE and de-AT differ:\n%s\n%s", de, at)
	}
}

// The Windows voices are the locale's display pack, drawn once it is known.
func TestPlanLaunchLocaleVoices(t *testing.T) {
	plan, _ := planWith(t, WithLocale("fr-FR"))
	if !speaks(plan.cfg, "fr") {
		t.Errorf("fr-FR: no French voice in %v", plan.cfg.Voices)
	}
}

// speaks reports whether the identity has a voice of the language.
func speaks(c *config.Config, language string) bool {
	return slices.ContainsFunc(c.Voices, func(v config.Voice) bool { return strings.HasPrefix(v.Lang, language) })
}

// no_region follows the warnings launch_options raises before handle_locales.
func TestPlanLaunchLocaleWarningOrder(t *testing.T) {
	_, warned := planWith(t, WithFirefoxVersion("159"), WithGeoIP(false),
		WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}), WithLocale("de"))
	last := -1
	for _, text := range []string{"ff_version", "proxy_without_geoip", "no_region"} {
		first, _, _ := strings.Cut(leakWarning(text).text(), "\n")
		at := strings.Index(warned, first)
		if at <= last {
			t.Errorf("%s at %d, after %d, in:\n%s", text, at, last, warned)
		}
		last = at
	}
}
