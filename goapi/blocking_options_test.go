package camoufox

import (
	"bytes"
	"context"
	"io"
	"math/rand/v2"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// planWith plans a headless Windows identity on a macOS host, so no GPU is
// probed, and returns the plan and what it warned.
func planWith(t *testing.T, opts ...Option) (*launchPlan, string) {
	t.Helper()
	base := []Option{
		WithExecutablePath(plannedBuild(t)), WithHeadless(true), WithOS("windows"),
		WithEnv("PATH=/usr/bin"), WithRand(rand.New(rand.NewPCG(1, 2))),
	}
	var warn bytes.Buffer
	plan, err := planLaunch(context.Background(), newLaunchConfig(append(base, opts...)...), "macos", &warn)
	if err != nil {
		t.Fatal(err)
	}
	return plan, warn.String()
}

// #616: Python's block_images, block_webrtc, block_webgl, disable_coop and
// enable_cache set these prefs, and three of them warn.
func TestPlanLaunchBlockingAndCachingOptions(t *testing.T) {
	warnings := []string{"Blocking image requests", "Disabling Cross-Origin-Opener-Policy", "Disabling WebGL"}
	all := []Option{WithBlockImages(), WithBlockWebRTC(), WithBlockWebGL(), WithDisableCOOP(), WithEnableCache()}
	want := map[string]any{
		"permissions.default.image":                      2,
		"media.peerconnection.enabled":                   false,
		"browser.tabs.remote.useCrossOriginOpenerPolicy": false,
		"webgl.disabled":                                 true,
		"browser.cache.memory.enable":                    true,
		"browser.cache.disk_cache_ssl":                   true,
		"browser.cache.disk.smart_size.enabled":          true,
	}

	plan, warned := planWith(t, all...)
	for pref, v := range want {
		if got := plan.prefs[pref]; got != v {
			t.Errorf("%s = %v, want %v", pref, got, v)
		}
	}
	for _, pref := range []string{"webgl.force-enabled", "webgl.enable-webgl2"} {
		if v, set := plan.prefs[pref]; set {
			t.Errorf("%s = %v with WebGL blocked, want unset", pref, v)
		}
	}
	if plan.cfg.WebGLRenderer != "" {
		t.Errorf("drew the GPU %q with WebGL blocked", plan.cfg.WebGLRenderer)
	}
	for _, w := range warnings {
		if !strings.Contains(warned, w) {
			t.Errorf("no %q warning in:\n%s", w, warned)
		}
	}

	_, silenced := planWith(t, append(all, WithIKnowWhatImDoing())...)
	if silenced != "" {
		t.Errorf("WithIKnowWhatImDoing left:\n%s", silenced)
	}

	plain, warned := planWith(t)
	for pref := range want {
		if v, set := plain.prefs[pref]; set {
			t.Errorf("without the options %s = %v, want unset", pref, v)
		}
	}
	for _, w := range warnings {
		if strings.Contains(warned, w) {
			t.Errorf("%q warned without its option", w)
		}
	}

	// The caller's pref wins over a toggle and the cache, but not over WithBlockWebGL,
	// which Python assigns.
	over, _ := planWith(t, append(all, WithFirefoxUserPref("permissions.default.image", 3),
		WithFirefoxUserPref("browser.cache.memory.enable", false), WithFirefoxUserPref("webgl.disabled", false))...)
	for pref, v := range map[string]any{"permissions.default.image": 3, "browser.cache.memory.enable": false, "webgl.disabled": true} {
		if got := over.prefs[pref]; got != v {
			t.Errorf("caller pref: %s = %v, want %v", pref, got, v)
		}
	}
}

// #616: a GPU the caller named does not force WebGL back on.
func TestPlanLaunchBlockWebGLWithANamedGPU(t *testing.T) {
	plan, _ := planWith(t, WithBlockWebGL(), WithConfig(&config.Config{
		WebGLVendor: "Google Inc. (NVIDIA)", WebGLRenderer: "ANGLE (NVIDIA, NVIDIA GeForce GTX 980 Direct3D11 vs_5_0 ps_5_0)",
	}))
	if v, set := plan.prefs["webgl.force-enabled"]; set {
		t.Errorf("webgl.force-enabled = %v with WebGL blocked, want unset", v)
	}
}

// #616: on the host's OS with no GPU named, WebGL off probes no GPU, so the
// canvas stays uncovered even on a host whose GPU fpgen never recorded.
func TestPlanLaunchBlockWebGLProbesNoHostGPU(t *testing.T) {
	t.Cleanup(SetHostGPU("Nope", "Nope GPU"))
	plan, warned := planWith(t, WithOS("macos"), WithBlockWebGL())
	if v, set := plan.prefs[baselineOverridesPref]; set {
		t.Errorf("%s = %v, want the canvas uncovered", baselineOverridesPref, v)
	}
	if canvas := leakWarning("canvas_noise").text(); strings.Contains(warned, canvas) {
		t.Errorf("warned of the canvas placeholder:\n%s", warned)
	}
	// Without the option the probe runs, and the unrecorded GPU covers the canvas.
	probed, _ := planWith(t, WithOS("macos"))
	if _, set := probed.prefs[baselineOverridesPref]; !set {
		t.Errorf("control: %s unset, so the host GPU was not probed", baselineOverridesPref)
	}
}

// #616: allow_addon_new_tab is a config key, whatever WithConfig comes after.
func TestPlanLaunchAllowsAddonNewTab(t *testing.T) {
	plan, _ := planWith(t, WithAllowAddonNewTab(), WithConfig(&config.Config{}))
	if v := plan.cfg.AllowAddonNewtab; v == nil || !*v {
		t.Errorf("allowAddonNewtab = %v, want true", v)
	}
	if plain, _ := planWith(t); plain.cfg.AllowAddonNewtab != nil {
		t.Errorf("without the option allowAddonNewtab = %v, want unset", *plain.cfg.AllowAddonNewtab)
	}
	kept, _ := planWith(t, WithAllowAddonNewTab(), WithConfig(&config.Config{AllowAddonNewtab: config.Bool(false)}))
	if v := kept.cfg.AllowAddonNewtab; v == nil || *v {
		t.Errorf("allowAddonNewtab = %v, want the caller's false", v)
	}
}

// #616: with WebRTC blocked, geoip writes no WebRTC IP, as Python's does not.
func TestPlanLaunchBlockWebRTCKeepsTheExitIPOut(t *testing.T) {
	t.Cleanup(SetLocate(func(_ context.Context, ip, _ string, _ io.Writer) (*proxy.GeoInfo, error) {
		return &proxy.GeoInfo{IP: ip, Timezone: "America/Chicago", CountryISO: "US", Latitude: 41.9, Longitude: -87.6}, nil
	}))
	t.Cleanup(SetHostIPv6Location(func(context.Context, string, time.Duration) (*proxy.GeoInfo, error) { return nil, nil }))
	for _, ip := range []string{"203.0.113.7", "2001:db8::7"} {
		plain, _ := planWith(t, WithGeoIPAddress(ip))
		if plain.cfg.WebRTCIPv4+plain.cfg.WebRTCIPv6 != ip {
			t.Errorf("without the option the WebRTC IP is %q%q, want %s", plain.cfg.WebRTCIPv4, plain.cfg.WebRTCIPv6, ip)
		}
		blocked, _ := planWith(t, WithGeoIPAddress(ip), WithBlockWebRTC())
		if got := blocked.cfg.WebRTCIPv4 + blocked.cfg.WebRTCIPv6; got != "" {
			t.Errorf("with WebRTC blocked the config has the IP %s", got)
		}
		if blocked.cfg.Timezone != "America/Chicago" {
			t.Errorf("with WebRTC blocked geoip set no timezone: %q", blocked.cfg.Timezone)
		}
	}
}

// #616: a persistent profile that holds an earlier toggle's value gets the stock
// value back, as utils.py set_toggle_pref does.
func TestPlanLaunchClearsAProfilesToggles(t *testing.T) {
	prefs := []string{"permissions.default.image", "media.peerconnection.enabled", "browser.tabs.remote.useCrossOriginOpenerPolicy"}
	profile := func(values ...string) string {
		dir := t.TempDir()
		var js strings.Builder
		for i, v := range values {
			js.WriteString(`user_pref("` + prefs[i] + `", ` + v + ");\n")
		}
		writeFile(t, filepath.Join(dir, "prefs.js"), js.String())
		return dir
	}

	toggled, _ := planWith(t, WithUserDataDir(profile("2", "false", "false")))
	for i, v := range []any{1, true, true} {
		if got := toggled.prefs[prefs[i]]; got != v {
			t.Errorf("toggled profile: %s = %v, want %v", prefs[i], got, v)
		}
	}
	for name, dir := range map[string]string{"stock": profile("1", "true", "true"), "empty": profile(), "new": t.TempDir()} {
		plan, _ := planWith(t, WithUserDataDir(dir))
		for _, pref := range prefs {
			if v, set := plan.prefs[pref]; set {
				t.Errorf("%s profile: %s = %v, want unset", name, pref, v)
			}
		}
	}
	// The option still wins over what the profile holds.
	again, _ := planWith(t, WithBlockImages(), WithUserDataDir(profile("1")))
	if got := again.prefs["permissions.default.image"]; got != 2 {
		t.Errorf("WithBlockImages on a stock profile: permissions.default.image = %v, want 2", got)
	}
}
