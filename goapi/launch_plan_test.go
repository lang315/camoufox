package camoufox

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// #579: a launch plan takes the host OS as an argument, so a pinned one gives
// that host's plan whatever machine runs the test.
func TestPlanLaunchReadsPinnedHostFacts(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("", ""))
	var looked []string
	t.Cleanup(SetGeoLookup(func(_ context.Context, p *proxy.Proxy, _ string, _ time.Duration, _ io.Writer) (*proxy.GeoInfo, error) {
		looked = append(looked, p.Server)
		return &proxy.GeoInfo{IP: "203.0.113.7", Timezone: "America/Chicago", CountryISO: "US", Latitude: 41.9, Longitude: -87.6}, nil
	}))
	plan := func(hostOS string) *launchPlan {
		lc := &launchConfig{geoIPTimeout: time.Second}
		for _, o := range []Option{
			WithExecutablePath(exe), WithHeadless(true), WithOS("windows"), WithEnv("PATH=/usr/bin"),
			WithRand(rand.New(rand.NewPCG(1, 2))),
			WithProxy(proxy.Proxy{Server: "http://proxy.test:8080"}), WithGeoIP(true),
		} {
			o(lc)
		}
		p, err := planLaunch(context.Background(), lc, hostOS, io.Discard)
		if err != nil {
			t.Fatalf("host %s: %v", hostOS, err)
		}
		return p
	}

	onMac, onWindows := plan("macos"), plan("windows")
	if k := onMac.cfg.InputWindowsKeyboard; k == nil || !*k {
		t.Errorf("Windows identity on a pinned macOS host: input:windowsKeyboard %v, want true", k)
	}
	if k := onWindows.cfg.InputWindowsKeyboard; k != nil {
		t.Errorf("Windows identity on a pinned Windows host: input:windowsKeyboard %v, want unset", *k)
	}
	if onMac.prefs["javascript.options.use_ucrt_math"] != true {
		t.Error("Windows identity on a pinned macOS host lacks the CRT math pref")
	}
	if _, set := onWindows.prefs["javascript.options.use_ucrt_math"]; set {
		t.Error("Windows identity on a pinned Windows host got the CRT math pref")
	}
	if !slices.Equal(looked, []string{"http://proxy.test:8080", "http://proxy.test:8080"}) {
		t.Errorf("geo lookups %v, want one per plan through the replaced lookup", looked)
	}
	if onMac.cfg.Timezone != "America/Chicago" {
		t.Errorf("timezone %q, want the injected lookup's", onMac.cfg.Timezone)
	}
	if !slices.Equal(onMac.args, []string{"--headless", "-silent"}) {
		t.Errorf("args %v, want the arguments after the profile only", onMac.args)
	}
}

// #579: WithFingerprint refuses an identity from another browser, and warns
// for any other, unless WithIKnowWhatImDoing, as check_custom_fingerprint.
func TestPlanLaunchChecksAFingerprint(t *testing.T) {
	exe := plannedBuild(t)
	fp := func(ua string) fingerprint.Fingerprint {
		return fingerprint.Fingerprint{"navigator": map[string]any{"userAgent": ua, "platform": "Linux x86_64"}}
	}
	chrome := fp("Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	firefox := fp("Mozilla/5.0 (X11; Linux x86_64; rv:135.0) Gecko/20100101 Firefox/135.0")
	plan := func(opts ...Option) (*launchPlan, string, error) {
		lc := &launchConfig{}
		for _, o := range append([]Option{WithExecutablePath(exe), WithHeadless(true), WithEnv("PATH=/usr/bin")}, opts...) {
			o(lc)
		}
		var warn bytes.Buffer
		p, err := planLaunch(context.Background(), lc, "macos", &warn)
		return p, warn.String(), err
	}

	if _, _, err := plan(WithFingerprint(chrome)); err == nil || !strings.Contains(err.Error(), "not desktop Firefox") {
		t.Errorf("Chrome fingerprint: error %v, want the refusal", err)
	}
	if _, warned, err := plan(WithFingerprint(chrome), WithIKnowWhatImDoing()); err != nil || warned != "" {
		t.Errorf("Chrome fingerprint, I know what I'm doing: error %v, warnings %q; want neither", err, warned)
	}
	p, warned, err := plan(WithFingerprint(firefox))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(warned, leakWarning("custom_fingerprint").text()) {
		t.Errorf("warnings %q, want the custom fingerprint warning", warned)
	}
	if p.cfg.NavigatorUserAgent != "Mozilla/5.0 (X11; Linux x86_64; rv:159.0) Gecko/20100101 Firefox/159.0" {
		t.Errorf("UA %q, want the fingerprint's at the build's version", p.cfg.NavigatorUserAgent)
	}
}

// plannedBuild is an executable that is never run, beside the application.ini
// planLaunch reads the Firefox version from.
func plannedBuild(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	exe := filepath.Join(dir, "camoufox")
	if runtime.GOOS == "windows" {
		exe += ".exe" // LookPath finds only a file with an executable extension there
	}
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "application.ini"), []byte("[App]\nVersion=159.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "addons", "UBO", "manifest.json"), "{}") // a current build bundles it
	copyProperties(t, dir)
	return exe
}

// #582: every identity passes coherence.py's rules, whatever built it: a
// repair where the right value is determined, a GPU the identity cannot have
// replaced by one it can, and a value the caller set kept and reported.
func TestPlanLaunchKeepsTheIdentityCoherent(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("", ""))
	t.Cleanup(SetHostCPUCount(func() int { return 20 }))
	mac := func(vendor, renderer string) fingerprint.Preset {
		return fingerprint.Preset{
			Navigator: fingerprint.PresetNavigator{
				UserAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:135.0) Gecko/20100101 Firefox/135.0",
				Platform:  "MacIntel", HardwareConcurrency: 8,
			},
			Screen: fingerprint.PresetScreen{Width: 1920, Height: 1080, ColorDepth: 24},
			WebGL:  fingerprint.PresetWebGL{UnmaskedVendor: vendor, UnmaskedRenderer: renderer},
		}
	}
	plan := func(opts ...Option) (*launchPlan, string) {
		t.Helper()
		lc := &launchConfig{}
		for _, o := range append([]Option{
			WithExecutablePath(exe), WithHeadless(true), WithEnv("PATH=/usr/bin"), WithRand(rand.New(rand.NewPCG(1, 2))),
		}, opts...) {
			o(lc)
		}
		var warn bytes.Buffer
		p, err := planLaunch(context.Background(), lc, "windows", &warn)
		if err != nil {
			t.Fatal(err)
		}
		return p, warn.String()
	}

	depth := func(p *launchPlan) any {
		if d := p.cfg.ScreenColorDepth; d != nil {
			return *d
		}
		return nil
	}
	p, _ := plan(WithPreset(mac("Apple", "Apple M1, or similar")))
	if d := depth(p); d != uint32(30) {
		t.Errorf("Apple Silicon identity: screen.colorDepth %v, want the 30 a Mac reports", d)
	}

	igp := "Intel(R) HD Graphics 400, or similar"
	p, _ = plan(WithPreset(mac("Intel Inc.", igp)))
	if r := p.cfg.WebGLRenderer; r == "" || r == igp {
		t.Errorf("Intel Mac GPU beside the host's 20 cores: renderer %q, want another Mac GPU", r)
	}
	if found, err := fingerprint.ValidateCoherence(p.cfg, "macos"); err != nil || len(found) > 0 {
		t.Errorf("Intel Mac preset on a 20-core host: %v %v, want a coherent identity", found, err)
	}

	p, warn := plan(WithOS("linux"), WithConfig(&config.Config{ScreenColorDepth: config.Uint32(32)}), WithIKnowWhatImDoing())
	if d := depth(p); d != uint32(32) {
		t.Errorf("caller's screen.colorDepth became %v, want the 32 passed", d)
	}
	if !strings.Contains(warn, "config sets screen.colorDepth") {
		t.Errorf("caller's incoherent screen.colorDepth: warnings %q, want one naming it", warn)
	}

	// Windows at 175% reports 60/34, never 1.75 (#762): a caller's 1.75 is kept and the warning names 60/34
	nominal := 1.75
	p, warn = plan(WithOS("windows"), WithConfig(&config.Config{WindowDevicePixelRatio: &nominal}), WithIKnowWhatImDoing())
	if r := p.cfg.WindowDevicePixelRatio; r == nil || *r != nominal {
		t.Errorf("caller's window.devicePixelRatio became %v, want the 1.75 passed", r)
	}
	if !strings.Contains(warn, "config sets window.devicePixelRatio") || !strings.Contains(warn, "1.7647058823529411") {
		t.Errorf("caller's 1.75: warnings %q, want one naming window.devicePixelRatio and 1.7647058823529411", warn)
	}
	rendered := 60.0 / 34
	_, warn = plan(WithOS("windows"), WithConfig(&config.Config{WindowDevicePixelRatio: &rendered}), WithIKnowWhatImDoing())
	if strings.Contains(warn, "window.devicePixelRatio") {
		t.Errorf("caller's 60/34: warnings %q, want none about the ratio", warn)
	}

	// A config written by hand, with no fingerprint drawn, is checked too.
	_, warn = plan(WithNoFingerprint(), WithConfig(&config.Config{ScreenColorDepth: config.Uint32(32)}))
	if !strings.Contains(warn, "config sets screen.colorDepth") {
		t.Errorf("WithNoFingerprint, incoherent screen.colorDepth: warnings %q, want one naming it", warn)
	}
}

// #584: a caller's audio:seed is dropped with warnings.yml's audio_seed_removed,
// as fingerprints.py drop_audio_seed does, and WithIKnowWhatImDoing
// does not silence it.
func TestPlanLaunchDropsAnAudioSeed(t *testing.T) {
	exe := plannedBuild(t)
	lc := &launchConfig{}
	// Not the pinned host's OS, so the plan does not probe the host GPU with the stub binary.
	for _, o := range []Option{WithExecutablePath(exe), WithHeadless(true), WithOS("windows"), WithEnv("PATH=/usr/bin"),
		WithIKnowWhatImDoing(), WithConfig(&config.Config{Extra: map[string]any{"audio:seed": 42}})} {
		o(lc)
	}
	var warn bytes.Buffer
	p, err := planLaunch(context.Background(), lc, "macos", &warn)
	if err != nil {
		t.Fatal(err)
	}
	if _, kept := p.cfg.Extra["audio:seed"]; kept {
		t.Error("audio:seed reached the browser's config")
	}
	if want := "camoufox: FutureWarning: " + warningTexts["audio_seed_removed"] + "\n"; !strings.Contains(warn.String(), want) {
		t.Errorf("warnings %q, want %q", warn.String(), want)
	}
}

// #586: a proxied launch is placed at its exit unless WithGeoIP(false), a
// localhost proxy, or a position the caller set says otherwise, as Python's.
func TestPlanLaunchPlacesAProxyAtItsExit(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("", ""))
	var looked []string
	t.Cleanup(SetGeoLookup(func(_ context.Context, p *proxy.Proxy, _ string, _ time.Duration, _ io.Writer) (*proxy.GeoInfo, error) {
		looked = append(looked, p.Server)
		return &proxy.GeoInfo{IP: "203.0.113.7", Timezone: "America/Chicago", CountryISO: "US", Latitude: 41.9, Longitude: -87.6}, nil
	}))
	exit := proxy.Proxy{Server: "http://proxy.example:8080"}
	plan := func(opts ...Option) (*launchPlan, string) {
		t.Helper()
		looked = nil
		lc := &launchConfig{geoIPTimeout: time.Second}
		for _, o := range append([]Option{WithExecutablePath(exe), WithHeadless(true), WithOS("windows"), WithEnv("PATH=/usr/bin"),
			WithRand(rand.New(rand.NewPCG(1, 2)))}, opts...) {
			o(lc)
		}
		var warn bytes.Buffer
		p, err := planLaunch(context.Background(), lc, "macos", &warn)
		if err != nil {
			t.Fatal(err)
		}
		return p, warn.String()
	}

	p, warned := plan(WithProxy(exit))
	if len(looked) != 1 || p.cfg.Timezone != "America/Chicago" || p.cfg.WebRTCIPv4 != "203.0.113.7" {
		t.Errorf("a proxy: looked up %q, timezone %q, WebRTC %q; want the exit", looked, p.cfg.Timezone, p.cfg.WebRTCIPv4)
	}
	if p.cfg.GeolocationAccuracy != nil {
		t.Errorf("geolocation:accuracy %v; Python's get_geolocation sets none", *p.cfg.GeolocationAccuracy)
	}
	if strings.Contains(warned, leakWarning("proxy_without_geoip").text()) {
		t.Errorf("a placed proxy warned %q", warned)
	}

	p, warned = plan(WithProxy(exit), WithGeoIP(false))
	if len(looked) != 0 || p.cfg.Timezone == "America/Chicago" {
		t.Errorf("WithGeoIP(false): looked up %q, timezone %q; want neither", looked, p.cfg.Timezone)
	}
	if !strings.Contains(warned, leakWarning("proxy_without_geoip").text()) {
		t.Errorf("WithGeoIP(false): warnings %q, want proxy_without_geoip", warned)
	}

	t.Run("a failed lookup fails the launch", func(t *testing.T) {
		t.Cleanup(SetGeoLookup(func(context.Context, *proxy.Proxy, string, time.Duration, io.Writer) (*proxy.GeoInfo, error) {
			return nil, errors.New("no exit")
		}))
		lc := newLaunchConfig(WithExecutablePath(exe), WithHeadless(true), WithOS("windows"), WithEnv("PATH=/usr/bin"), WithProxy(exit))
		if _, err := planLaunch(context.Background(), lc, "macos", io.Discard); err == nil || !strings.Contains(err.Error(), "no exit") {
			t.Errorf("error %v, want the lookup's", err)
		}
	})

	if plan(WithProxy(proxy.Proxy{Server: "http://localhost:8080"})); len(looked) != 0 {
		t.Errorf("a localhost proxy was looked up: %q", looked)
	}

	lat, lon := 48.85, 2.35
	p, _ = plan(WithProxy(exit), WithIKnowWhatImDoing(),
		WithConfig(&config.Config{GeolocationLatitude: &lat, GeolocationLongitude: &lon}))
	if len(looked) != 0 || *p.cfg.GeolocationLatitude != lat {
		t.Errorf("a caller's position: looked up %q, latitude %v; want no lookup and theirs", looked, *p.cfg.GeolocationLatitude)
	}
}

// #624: a virtual display is X11, so the planned environment carries no
// WAYLAND_DISPLAY, whether the process or WithEnv supplied it, as pythonlib's
// env.pop does after it has merged the caller's env.
func TestPlanLaunchVirtualDisplayDropsWaylandDisplay(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("Mesa", "llvmpipe"))
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	plan := func(opts ...Option) []string {
		lc := &launchConfig{}
		for _, o := range append([]Option{WithExecutablePath(exe), WithHeadless(true), WithVirtualDisplay(":99")}, opts...) {
			o(lc)
		}
		p, err := planLaunch(context.Background(), lc, "macos", io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		return p.env
	}
	for name, env := range map[string][]string{
		"process env": plan(),
		"WithEnv":     plan(WithEnv("PATH=/usr/bin", "WAYLAND_DISPLAY=wayland-1")),
	} {
		if i := slices.IndexFunc(env, func(e string) bool { return strings.HasPrefix(e, "WAYLAND_DISPLAY=") }); i >= 0 {
			t.Errorf("%s: env keeps %q under a virtual display", name, env[i])
		}
		if !slices.Contains(env, "DISPLAY=:99") {
			t.Errorf("%s: env lost DISPLAY=:99", name)
		}
	}
}

// #588: WithManagedDisplay plans as WithVirtualDisplay does on the same display.
// launch sets lc.virtualDisplay from the display it started, so the plan must
// not read lc.managedDisplay itself.
func TestPlanLaunchWithManagedDisplayEqualsWithVirtualDisplay(t *testing.T) {
	exe, _ := fakeBundle(t) // a Linux plan reads the bundle's fontconfig
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(filepath.Dir(exe), "application.ini"), "[App]\nVersion=159.0\n")
	t.Cleanup(SetHostGPU("Mesa", "llvmpipe"))
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	plan := func(opts ...Option) *launchPlan {
		lc := newLaunchConfig(append([]Option{WithExecutablePath(exe), WithOS("linux"), WithRand(rand.New(rand.NewPCG(1, 2)))}, opts...)...)
		p, err := planLaunch(context.Background(), lc, "linux", io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	managed := plan(WithManagedDisplay(), func(lc *launchConfig) { lc.virtualDisplay = ":99" })
	given := plan(WithVirtualDisplay(":99"))
	if !reflect.DeepEqual(managed, given) {
		t.Errorf("the plans differ:\nmanaged %+v\ngiven   %+v", managed, given)
	}
	if !slices.Contains(given.env, "DISPLAY=:99") {
		t.Errorf("the plan has no DISPLAY=:99 to compare: %v", given.env)
	}
}

// #624: the host GPU probe launches the browser on the same virtual display, so
// its environment drops WAYLAND_DISPLAY too.
func TestProbeEnvVirtualDisplayDropsWaylandDisplay(t *testing.T) {
	env := probeEnv(&launchConfig{virtualDisplay: ":99", env: []string{"PATH=/usr/bin", "WAYLAND_DISPLAY=w"}})
	if i := slices.IndexFunc(env, func(e string) bool { return strings.HasPrefix(e, "WAYLAND_DISPLAY=") }); i >= 0 {
		t.Errorf("probe env keeps %q under a virtual display", env[i])
	}
	if !slices.Contains(env, "DISPLAY=:99") {
		t.Errorf("probe env lost DISPLAY=:99: %v", env)
	}
}

// #610: every identity claims the CPU its page computes as (cpu:arch,
// cpu:manufacturer), and the launch tells the browser through
// general.cpu_identity, as launch_options does. A CPU the caller names is
// checked against the OS, the GPU and the core count.
func TestPlanLaunchClaimsACPU(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("", ""))
	t.Cleanup(SetHostCPUCount(func() int { return 16 }))
	plan := func(opts ...Option) (*launchPlan, error) {
		lc := &launchConfig{}
		for _, o := range append([]Option{
			WithExecutablePath(exe), WithHeadless(true), WithEnv("PATH=/usr/bin"), WithRand(rand.New(rand.NewPCG(1, 2))),
		}, opts...) {
			o(lc)
		}
		return planLaunch(context.Background(), lc, "windows", io.Discard)
	}
	for _, c := range []struct {
		name         string
		opts         []Option
		arch, maker  string
		pref         int
		realtimeOnly bool
	}{
		{"AMD on Windows", []Option{WithOS("windows"), WithCPU(fingerprint.CPU{Manufacturer: "amd"})}, "x86", "amd", 2, false},
		{"Intel on Windows", []Option{WithOS("windows"), WithCPU(fingerprint.CPU{Arch: "x86", Manufacturer: "intel"})}, "x86", "intel", 1, false},
		{"Apple on macOS", []Option{WithOS("macos"), WithCPU(fingerprint.CPU{Manufacturer: "apple"})}, "arm", "apple", 3, false},
		{"Intel on macOS", []Option{WithOS("macos"), WithCPU(fingerprint.CPU{Arch: "x86"})}, "x86", "intel", 1, false},
		{"ARM on Linux", []Option{WithOS("linux"), WithCPU(fingerprint.CPU{Arch: "arm"})}, "arm", "", 3, true},
	} {
		p, err := plan(c.opts...)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if p.cfg.CPUArch != c.arch || p.cfg.CPUManufacturer != c.maker {
			t.Errorf("%s: cpu:arch %q cpu:manufacturer %q, want %q %q", c.name, p.cfg.CPUArch, p.cfg.CPUManufacturer, c.arch, c.maker)
		}
		if got := p.prefs["general.cpu_identity"]; got != c.pref {
			t.Errorf("%s: general.cpu_identity %v, want %d", c.name, got, c.pref)
		}
		if got, _ := p.prefs["media.libvpx.realtime_only"].(bool); got != c.realtimeOnly {
			t.Errorf("%s: media.libvpx.realtime_only %v, want %v", c.name, got, c.realtimeOnly)
		}
	}

	// A drawn identity claims a CPU too: the GPU decides where it can, and
	// Firefox's own x86 split draws the rest.
	for _, osName := range []string{"windows", "macos", "linux"} {
		p, err := plan(WithOS(osName))
		if err != nil {
			t.Fatalf("%s: %v", osName, err)
		}
		if p.cfg.CPUArch == "" {
			t.Errorf("drawn %s identity: no cpu:arch", osName)
		}
		if p.cfg.CPUArch == "x86" && p.cfg.CPUManufacturer == "" {
			t.Errorf("drawn x86 %s identity: no cpu:manufacturer", osName)
		}
		if p.prefs["general.cpu_identity"] == nil {
			t.Errorf("drawn %s identity (%s %s): no general.cpu_identity", osName, p.cfg.CPUArch, p.cfg.CPUManufacturer)
		}
	}

	// No machine of the OS has the CPU, the GPU fpgen recorded for it sits beside
	// another, or none fits.
	amdIGPU := &config.Config{
		WebGLVendor:   "Google Inc. (AMD)",
		WebGLRenderer: "ANGLE (AMD, Radeon HD 3200 Graphics Direct3D11 vs_5_0 ps_5_0), or similar",
	}
	for _, c := range []struct {
		name, want string
		opts       []Option
	}{
		{"AMD Mac", "no mac machine has a CPU made by 'amd'", []Option{WithOS("macos"), WithCPU(fingerprint.CPU{Manufacturer: "amd"})}},
		{"Apple x86", "no mac machine has an x86 CPU made by 'apple'", []Option{WithOS("macos"), WithCPU(fingerprint.CPU{Arch: "x86", Manufacturer: "apple"})}},
		{"unknown architecture", "cpu arch must be one of", []Option{WithOS("linux"), WithCPU(fingerprint.CPU{Arch: "mips"})}},
		{"Snapdragon with no GPU", "sits beside a qualcomm arm CPU", []Option{WithOS("windows"), WithCPU(fingerprint.CPU{Arch: "arm", Manufacturer: "qualcomm"})}},
		{"WithNoFingerprint", "cannot combine with WithNoFingerprint", []Option{WithNoFingerprint(), WithCPU(fingerprint.CPU{Arch: "x86"})}},
		{"an Intel CPU beside an AMD GPU", "beside", []Option{WithOS("windows"), WithCPU(fingerprint.CPU{Manufacturer: "intel"}), WithConfig(amdIGPU)}},
	} {
		if _, err := plan(c.opts...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want one containing %q", c.name, err, c.want)
		}
	}

	// With no OS, the CPU picks among those that can have it: no Windows ARM,
	// and no Mac with AMD.
	// Not the OS the gate pins (CAMOUFOX_TEST_OS, #345).
	t.Cleanup(SetDefaultOS(""))
	for _, c := range []struct {
		cpu  fingerprint.CPU
		want []string
	}{
		{fingerprint.CPU{Arch: "arm"}, []string{"Macintosh", "X11"}},
		{fingerprint.CPU{Manufacturer: "amd"}, []string{"Windows", "X11"}},
	} {
		for seed := uint64(0); seed < 12; seed++ {
			p, err := plan(WithRand(rand.New(rand.NewPCG(seed, 610))), WithCPU(c.cpu))
			if err != nil {
				t.Fatalf("%+v seed %d: %v", c.cpu, seed, err)
			}
			if !slices.ContainsFunc(c.want, func(m string) bool { return strings.Contains(p.cfg.NavigatorUserAgent, m) }) {
				t.Errorf("%+v seed %d: user agent %q, want one of %v", c.cpu, seed, p.cfg.NavigatorUserAgent, c.want)
			}
		}
	}
}

// #609: the fingerprint's Accept-Encoding is dropped unless the caller set it,
// as launch_options does: Firefox's own value is what the identity claims, and
// a forced header sends br and zstd over plain http, which stock Firefox does not.
func TestPlanLaunchDropsTheDrawnAcceptEncoding(t *testing.T) {
	exe := plannedBuild(t)
	fp := fingerprint.Fingerprint{
		"navigator": map[string]any{"userAgent": "Mozilla/5.0 (X11; Linux x86_64; rv:135.0) Gecko/20100101 Firefox/135.0", "platform": "Linux x86_64"},
		"headers":   map[string]any{"accept-encoding": "gzip, deflate, br, zstd"},
	}
	plan := func(opts ...Option) *launchPlan {
		lc := &launchConfig{}
		for _, o := range append([]Option{WithExecutablePath(exe), WithHeadless(true), WithEnv("PATH=/usr/bin"), WithIKnowWhatImDoing()}, opts...) {
			o(lc)
		}
		p, err := planLaunch(context.Background(), lc, "macos", io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	if got := plan(WithFingerprint(fp)).cfg.HeadersAcceptEncoding; got != "" {
		t.Errorf("drawn Accept-Encoding %q kept, want it dropped", got)
	}
	if got := plan(WithFingerprint(fp), WithConfig(&config.Config{HeadersAcceptEncoding: "gzip"})).cfg.HeadersAcceptEncoding; got != "gzip" {
		t.Errorf("caller's Accept-Encoding %q, want %q kept", got, "gzip")
	}
}
