package camoufox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

const bundledFontsPref = "gfx.bundled-fonts.activate"

// #684: Python's fonts= adds the caller's families to the identity's list (the
// draw, or the config's fonts), after it and without repeats, and changes
// nothing else of the identity (the drawn list already settles the scrollbars).
func TestPlanLaunchFonts(t *testing.T) {
	build := WithExecutablePath(plannedBuild(t)) // one build, so its addon paths match
	plain, _ := planWith(t, build)
	if len(plain.cfg.Fonts) < 2 {
		t.Fatalf("drawn fonts = %v, want a list", plain.cfg.Fonts)
	}
	fonts := []string{"My Font", plain.cfg.Fonts[0], "My Font"} // one the draw holds, one repeated
	want := append(slices.Clone(plain.cfg.Fonts), "My Font")
	plan, warned := planWith(t, build, WithFonts(fonts...))
	if !slices.Equal(plan.cfg.Fonts, want) {
		t.Errorf("fonts = %v, want the drawn list then My Font", plan.cfg.Fonts)
	}
	identity := func(cfg *config.Config) map[string]any {
		raw, err := cfg.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		delete(m, "fonts")
		return m
	}
	if got, want := identity(plan.cfg), identity(plain.cfg); !reflect.DeepEqual(got, want) {
		for k := range maps.Keys(want) {
			if !reflect.DeepEqual(got[k], want[k]) {
				t.Errorf("WithFonts changed %s to %v, want %v", k, got[k], want[k])
			}
		}
		if len(got) != len(want) {
			t.Errorf("WithFonts changed the config keys to %v, want %v", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
		}
	}
	if !reflect.DeepEqual(plan.prefs, plain.prefs) {
		t.Errorf("prefs = %v, want %v", plan.prefs, plain.prefs)
	}
	if strings.Contains(warned, leakWarning("custom_fonts_only").text()) {
		t.Errorf("warned of custom_fonts_only without it:\n%s", warned)
	}

	// The config's fonts are a manual identity key: they skip the draw, and fonts= adds to them.
	manual, _ := planWith(t, WithConfig(&config.Config{Fonts: []string{"Menlo"}}))
	if !slices.Equal(manual.cfg.Fonts, []string{"Menlo"}) {
		t.Errorf("config fonts = %v, want Menlo alone", manual.cfg.Fonts)
	}
	over, _ := planWith(t, WithFonts("My Font"), WithConfig(&config.Config{Fonts: []string{"Menlo"}}))
	if !slices.Equal(over.cfg.Fonts, []string{"Menlo", "My Font"}) {
		t.Errorf("over WithConfig fonts = %v, want Menlo then My Font", over.cfg.Fonts)
	}
	none, _ := planWith(t, WithFonts())
	if !slices.Equal(none.cfg.Fonts, plain.cfg.Fonts) {
		t.Errorf("WithFonts() fonts = %v, want the drawn list", none.cfg.Fonts)
	}
}

// #617: custom_fonts_only turns the bundled fonts off, over the caller's pref,
// warns, and needs fonts=.
func TestPlanLaunchCustomFontsOnly(t *testing.T) {
	opts := []Option{WithFonts("Arial"), WithCustomFontsOnly(), WithFirefoxUserPref(bundledFontsPref, 1)}
	warning := leakWarning("custom_fonts_only").text()
	plan, warned := planWith(t, opts...)
	if got := plan.prefs[bundledFontsPref]; got != 0 {
		t.Errorf("%s = %v, want 0", bundledFontsPref, got)
	}
	if !slices.Equal(plan.cfg.Fonts, []string{"Arial"}) {
		t.Errorf("fonts = %v, want Arial alone", plan.cfg.Fonts)
	}
	if !strings.Contains(warned, warning) {
		t.Errorf("no custom_fonts_only warning in:\n%s", warned)
	}
	if _, silenced := planWith(t, append(opts, WithIKnowWhatImDoing())...); silenced != "" {
		t.Errorf("WithIKnowWhatImDoing left:\n%s", silenced)
	}
	plain, _ := planWith(t, WithFonts("Arial"))
	if v, set := plain.prefs[bundledFontsPref]; set {
		t.Errorf("without the option %s = %v, want unset", bundledFontsPref, v)
	}

	// The config's fonts are not fonts=.
	for name, extra := range map[string]Option{"nothing": WithFonts(), "config fonts": WithConfig(&config.Config{Fonts: []string{"Arial"}})} {
		var warn bytes.Buffer
		lc := newLaunchConfig(WithExecutablePath(plannedBuild(t)), WithHeadless(true), WithOS("windows"),
			WithEnv("PATH=/usr/bin"), WithCustomFontsOnly(), extra)
		_, err := planLaunch(context.Background(), lc, "macos", &warn)
		if err == nil || !strings.Contains(err.Error(), "WithCustomFontsOnly") {
			t.Errorf("%s: err = %v, want WithCustomFontsOnly to need WithFonts", name, err)
		}
	}

	// Python checks a caller's fingerprint first, and names that exception.
	chrome := fingerprint.Fingerprint{"navigator": map[string]any{"userAgent": "Mozilla/5.0 Chrome/140.0"}}
	lc := newLaunchConfig(WithExecutablePath(plannedBuild(t)), WithHeadless(true), WithEnv("PATH=/usr/bin"),
		WithFingerprint(chrome), WithCustomFontsOnly())
	if _, err := planLaunch(context.Background(), lc, "macos", io.Discard); !errors.Is(err, ErrNonFirefoxFingerprint) {
		t.Errorf("a Chrome fingerprint: err = %v, want ErrNonFirefoxFingerprint", err)
	}
}

// launch_options raises for the missing fonts before any geoip work.
func TestPlanLaunchCustomFontsOnlyMakesNoLookup(t *testing.T) {
	looked := 0
	t.Cleanup(SetLocate(func(context.Context, string, string, io.Writer) (*proxy.GeoInfo, error) {
		looked++
		return nil, errors.New("looked up")
	}))
	lc := newLaunchConfig(WithExecutablePath(plannedBuild(t)), WithHeadless(true), WithEnv("PATH=/usr/bin"),
		WithGeoIPAddress("203.0.113.7"), WithCustomFontsOnly())
	_, err := planLaunch(context.Background(), lc, "macos", io.Discard)
	if err == nil || !strings.Contains(err.Error(), "WithCustomFontsOnly") || looked != 0 {
		t.Errorf("err = %v after %d lookups, want the missing fonts and none", err, looked)
	}
}

// The plan keeps its own list, and WithNoFingerprint takes it too.
func TestPlanLaunchFontsWithoutAFingerprint(t *testing.T) {
	fonts := []string{"Arial"}
	plan, _ := planWith(t, WithNoFingerprint(), WithFonts(fonts...))
	fonts[0] = "Menlo"
	if !slices.Equal(plan.cfg.Fonts, []string{"Arial"}) {
		t.Errorf("fonts = %v, want Arial", plan.cfg.Fonts)
	}
	// No draw runs, so the list is the Config's fonts plus the caller's.
	plan, _ = planWith(t, WithNoFingerprint(), WithConfig(&config.Config{Fonts: []string{"Menlo"}}), WithFonts("Arial"))
	if !slices.Equal(plan.cfg.Fonts, []string{"Menlo", "Arial"}) {
		t.Errorf("fonts = %v, want Menlo then Arial", plan.cfg.Fonts)
	}
}
