package camoufox

import (
	"bytes"
	"context"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// #579: a launch plan takes the host OS as an argument, so a pinned one gives
// that host's plan whatever machine runs the test.
func TestPlanLaunchReadsPinnedHostFacts(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("", ""))
	var looked []string
	t.Cleanup(SetGeoLookup(func(_ context.Context, p *proxy.Proxy, _ time.Duration) (*proxy.GeoInfo, error) {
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
	if !strings.Contains(warned, customFingerprintWarning) {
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
	return exe
}
