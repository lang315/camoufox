package camoufox

import (
	"context"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// #579: a launch plan reads the host only through hostFacts, so pinned facts
// give the plan of that host whatever machine runs the test, and the geo lookup
// is the one passed in.
func TestPlanLaunchReadsPinnedHostFacts(t *testing.T) {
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
	var looked []string
	geo := func(_ context.Context, p *proxy.Proxy, _ time.Duration) (*proxy.GeoInfo, error) {
		looked = append(looked, p.Server)
		return &proxy.GeoInfo{IP: "203.0.113.7", Timezone: "America/Chicago", CountryISO: "US", Latitude: 41.9, Longitude: -87.6}, nil
	}
	plan := func(hostOS string) *launchPlan {
		lc := &launchConfig{geoIPTimeout: time.Second}
		for _, o := range []Option{
			WithExecutablePath(exe), WithHeadless(true), WithOS("windows"), WithEnv("PATH=/usr/bin"),
			WithRand(rand.New(rand.NewPCG(1, 2))),
			WithProxy(proxy.Proxy{Server: "http://proxy.test:8080"}), WithGeoIP(true),
		} {
			o(lc)
		}
		p, err := planLaunch(context.Background(), lc, hostFacts{os: hostOS, resolveGeo: geo}, io.Discard)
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
		t.Errorf("geo lookups %v, want one per plan through the injected resolver", looked)
	}
	if onMac.cfg.Timezone != "America/Chicago" {
		t.Errorf("timezone %q, want the injected lookup's", onMac.cfg.Timezone)
	}
	if !slices.Equal(onMac.args, []string{"--headless", "-silent"}) {
		t.Errorf("args %v, want the arguments after the profile only", onMac.args)
	}
}
