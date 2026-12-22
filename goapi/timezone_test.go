package camoufox

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/juggler"
)

// A zone ICU cannot load crashes the browser without naming the value, so the
// launch and NewContext refuse it. Port of python/tests/test_timezone.py.
func TestLaunchChecksTheTimezone(t *testing.T) {
	for zone, ok := range map[string]bool{
		"Mars/Olympus_Mons": false, "europe/paris": false, "GMT+24": false,
		"Europe/Paris": true, "UTC": true, "GMT+5:30": true, "gmt-03": true,
	} {
		for name, cfg := range map[string]*config.Config{
			"Timezone": {Timezone: zone},
			"Extra":    {Extra: map[string]any{"timezone": zone}},
		} {
			_, err := planExtra(t, cfg)
			checkTimezoneError(t, name, zone, ok, err)
		}
	}
	// A preset's zone is drawn into the config after the caller's keys are checked.
	for zone, ok := range map[string]bool{"Mars/Olympus_Mons": false, "Europe/Paris": true} {
		_, err := planExtra(t, nil, WithPreset(presetIn(zone)))
		checkTimezoneError(t, "launch preset", zone, ok, err)
	}
	// A caller's empty value is a value, as in Python; an unset field is not one.
	_, err := planExtra(t, &config.Config{Extra: map[string]any{"timezone": ""}})
	checkTimezoneError(t, "Extra", "", false, err)
}

func TestAContextPresetsTimezoneIsChecked(t *testing.T) {
	b := &Browser{info: juggler.BrowserGetInfoResult{Version: "Firefox/152.0"}, window: launchWindow{outer: [2]uint32{1280, 1040}}}
	for zone, ok := range map[string]bool{"Mars/Olympus_Mons": false, "europe/paris": false, "Europe/Paris": true, "UTC": true} {
		preset := presetIn(zone)
		_, err := b.planContext(context.Background(), contextConfig{preset: &preset})
		checkTimezoneError(t, "preset", zone, ok, err)
	}
}

// An empty zone in a preset claims none, as in Python: the browser would crash on
// it, so it must not reach the browser.
func TestAnEmptyPresetTimezoneClaimsNone(t *testing.T) {
	launch, err := planExtra(t, nil, WithPreset(presetIn("")))
	if err != nil {
		t.Fatal(err)
	}
	if env := strings.Join(launch.env, "\n"); strings.Contains(env, "timezone") {
		t.Errorf("the launch config names a timezone: %s", env)
	}
	b := &Browser{info: juggler.BrowserGetInfoResult{Version: "Firefox/152.0"}, window: launchWindow{outer: [2]uint32{1280, 1040}}}
	preset := presetIn("")
	plan, err := b.planContext(context.Background(), contextConfig{preset: &preset})
	if err != nil {
		t.Fatal(err)
	}
	if plan.timezone != "" || strings.Contains(plan.initScript, "w.setTimezone(") {
		t.Errorf("the context claims the zone %q; init script %s", plan.timezone, plan.initScript)
	}
}

func presetIn(zone string) fingerprint.Preset {
	return fingerprint.Preset{
		Navigator: fingerprint.PresetNavigator{Platform: "Win32", UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:152.0) Gecko/20100101 Firefox/152.0"},
		Screen:    fingerprint.PresetScreen{Width: 1920, Height: 1080, ColorDepth: 24, DevicePixelRatio: 1},
		WebGL:     fingerprint.PresetWebGL{UnmaskedVendor: "Google Inc. (Intel)", UnmaskedRenderer: "ANGLE (Intel, Intel(R) HD Graphics Direct3D11 vs_5_0 ps_5_0), or similar"},
		Timezone:  zone,
	}
}

func checkTimezoneError(t *testing.T, from, zone string, ok bool, err error) {
	t.Helper()
	want := "invalid timezone '" + zone + "': expected an IANA name, spelled exactly, such as 'Europe/Paris' or 'UTC'"
	switch {
	case ok && err != nil:
		t.Errorf("%s timezone %q: %v", from, zone, err)
	case !ok && (!errors.Is(err, ErrInvalidPropertyType) || !strings.Contains(err.Error(), want)):
		t.Errorf("%s timezone %q: error %v, want ErrInvalidPropertyType with %q", from, zone, err, want)
	}
}
