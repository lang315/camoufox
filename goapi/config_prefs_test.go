package camoufox

import (
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// #552: the DNT and GPC getters and headers each read one pref, which utils.py
// sets from the config key, over a caller's pref; with the key unset it is off.
func TestPrivacySignalPrefsFollowTheConfig(t *testing.T) {
	for _, c := range []struct {
		name    string
		dnt     string
		gpc     *bool
		callers map[string]any
		dntPref bool
		gpcPref bool
	}{
		{name: "unset", dntPref: false, gpcPref: false},
		{name: "on", dnt: "1", gpc: config.Bool(true), dntPref: true, gpcPref: true},
		{name: "dnt 0", dnt: "0", gpc: config.Bool(false), dntPref: false, gpcPref: false},
		{name: "unspecified", dnt: "unspecified", dntPref: false, gpcPref: false},
		{name: "caller pref loses", callers: map[string]any{"privacy.donottrackheader.enabled": true, "privacy.globalprivacycontrol.enabled": true}, dntPref: false, gpcPref: false},
	} {
		prefs := map[string]any{}
		for k, v := range c.callers {
			prefs[k] = v
		}
		setPrivacySignals(prefs, &config.Config{NavigatorDoNotTrack: c.dnt, NavigatorGlobalPrivacyControl: c.gpc})
		if prefs["privacy.donottrackheader.enabled"] != c.dntPref || prefs["privacy.globalprivacycontrol.enabled"] != c.gpcPref {
			t.Errorf("%s: got DNT %v, GPC %v; want %v, %v", c.name, prefs["privacy.donottrackheader.enabled"], prefs["privacy.globalprivacycontrol.enabled"], c.dntPref, c.gpcPref)
		}
	}
}

// #552: with a position spoofed, utils.py allows geolocation by default, so
// permissions.query says "granted" as it does for a site the user allowed
// (daijro/camoufox#769). A caller's value is kept.
func TestGeoPermissionFollowsASpoofedPosition(t *testing.T) {
	lat, lon := config.Float64(52.5), config.Float64(13.4)
	for _, c := range []struct {
		name    string
		cfg     config.Config
		callers map[string]any
		want    any
	}{
		{name: "position", cfg: config.Config{GeolocationLatitude: lat, GeolocationLongitude: lon}, want: 1},
		{name: "no position", want: nil},
		{name: "latitude only", cfg: config.Config{GeolocationLatitude: lat}, want: nil},
		{name: "caller's value", cfg: config.Config{GeolocationLatitude: lat, GeolocationLongitude: lon}, callers: map[string]any{"permissions.default.geo": 2}, want: 2},
	} {
		prefs := map[string]any{}
		for k, v := range c.callers {
			prefs[k] = v
		}
		setGeoPermission(prefs, &c.cfg)
		if prefs["permissions.default.geo"] != c.want {
			t.Errorf("%s: permissions.default.geo = %v, want %v", c.name, prefs["permissions.default.geo"], c.want)
		}
	}
}

// #552: launchPrefs calls both setters, after the caller's prefs are copied.
func TestLaunchPrefsCarryTheConfigPrefs(t *testing.T) {
	cfg := generatedConfig(t, "windows")
	cfg.GeolocationLatitude, cfg.GeolocationLongitude = config.Float64(52.5), config.Float64(13.4)
	cfg.NavigatorDoNotTrack, cfg.NavigatorGlobalPrivacyControl = "1", config.Bool(true)
	lc := &launchConfig{firefoxUserPrefs: map[string]any{"privacy.donottrackheader.enabled": false}}
	prefs := launchPrefs(lc, cfg, config.HostOS())
	if prefs["permissions.default.geo"] != 1 || prefs["privacy.donottrackheader.enabled"] != true || prefs["privacy.globalprivacycontrol.enabled"] != true {
		t.Errorf("geo %v, DNT %v, GPC %v; want 1, true, true", prefs["permissions.default.geo"], prefs["privacy.donottrackheader.enabled"], prefs["privacy.globalprivacycontrol.enabled"])
	}
}
