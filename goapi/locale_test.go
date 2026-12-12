package camoufox

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// #615: Python's locale= writes its keys over geoip's, key by key, so a locale
// with no script of its own (zh-CN) keeps the one geoip drew.
func TestPlanLaunchLocaleOverGeoIP(t *testing.T) {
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
		{[]string{"zh-CN"}, "zh", "Latn", "CN", "", "zh-Latn-CN"},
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
