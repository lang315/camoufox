package camoufox

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// #612: what a launch leaves to the machine it runs on, and what it leaves to Firefox.
func hostHidingPlan(t *testing.T, hostOS string, opts ...Option) *launchPlan {
	t.Helper()
	t.Cleanup(SetHostGPU("", ""))
	t.Cleanup(SetHostCPUCount(func() int { return 16 }))
	// The golden bundle has the fontconfig files a Linux host's plan reads; its runtime conf goes to a scratch cache.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	// A copy, so the fake browser can carry a name Windows runs: the bundle is Python's and TypeScript's too.
	bundle := t.TempDir()
	if err := os.CopyFS(bundle, os.DirFS(filepath.Join("..", "ci", "golden", "launch", "bundle"))); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(bundle, ExeName("camoufox-bin"))
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	plan, err := planLaunch(context.Background(), newLaunchConfig(append([]Option{WithExecutablePath(exe),
		WithHeadless(true), WithEnv("PATH=/usr/bin"), WithRand(rand.New(rand.NewPCG(0, 612))), WithCanvasPlaceholder(true)}, opts...)...), hostOS, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

// An identity of another OS than the host's claims that OS's HEVC; one of the host's own OS
// keeps the host's decoders, as python/tests/test_host_hiding_config_keys.py pins for Python.
func TestHEVCIsClaimedOnlyForAnotherOS(t *testing.T) {
	for _, c := range []struct {
		identity, host, canPlay string
		claims                  bool
	}{
		{"windows", "linux", "probably", true}, {"macos", "linux", "probably", true},
		{"linux", "macos", "", true}, {"linux", "windows", "", true},
		{"windows", "macos", "probably", true}, {"macos", "windows", "probably", true},
		{"windows", "windows", "", false}, {"macos", "macos", "", false}, {"linux", "linux", "", false},
	} {
		cfg := hostHidingPlan(t, c.host, WithOS(c.identity)).cfg
		if got := len(cfg.MediaCanPlayType) > 0 || len(cfg.MediaDecodingInfo) > 0; got != c.claims {
			t.Errorf("%s identity on a %s host: claims HEVC %v, want %v", c.identity, c.host, got, c.claims)
			continue
		}
		for _, codec := range []string{"hvc1", "hev1"} {
			if cfg.MediaCanPlayType[codec] != c.canPlay || cfg.MediaDecodingInfo[codec].Supported != (c.canPlay != "") {
				t.Errorf("%s identity on a %s host, %s: canPlayType %q, decodingInfo %+v", c.identity, c.host, codec, cfg.MediaCanPlayType[codec], cfg.MediaDecodingInfo[codec])
			}
		}
	}
}

// The colour scheme and the theme follow the host, as camoufox.cfg says; the monitor is the standard one.
func TestPlanLeavesTheThemeToTheHost(t *testing.T) {
	cfg := hostHidingPlan(t, "linux", WithOS("windows")).cfg
	raw, err := cfg.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"cssMedia:prefersColorScheme"`, `"disableTheming"`} {
		if strings.Contains(string(raw), key) {
			t.Errorf("the plan sets %s", key)
		}
	}
	if cfg.CSSColorGamut != "srgb" || cfg.CSSDynamicRange != "standard" {
		t.Errorf("gamut %q, dynamic range %q, want srgb and standard", cfg.CSSColorGamut, cfg.CSSDynamicRange)
	}
}

// These prefs restated Firefox 159's own behaviour or were answered by a patch: see the
// goapi-sets-no-pref-firefox-already-answers rule in ci/tribal-rules.yml.
func TestPlanSetsNoPrefFirefoxAlreadyAnswers(t *testing.T) {
	proxied := hostHidingPlan(t, "linux", WithOS("windows"), WithGeoIP(false),
		WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"})).prefs
	plain := hostHidingPlan(t, "linux", WithOS("macos")).prefs
	for name, prefs := range map[string]map[string]any{"proxied": proxied, "plain": plain} {
		for _, key := range []string{
			"network.http.http3.enable", "network.http.http3.enabled",
			"browser.sessionhistory.max_entries", "browser.sessionhistory.max_total_viewers",
			"ui.font.caption", "ui.font.icon", "ui.font.menu", "ui.font.message-box", "ui.font.small-caption", "ui.font.status-bar",
		} {
			if v, set := prefs[key]; set {
				t.Errorf("%s launch sets %s = %v", name, key, v)
			}
		}
	}
	cached := hostHidingPlan(t, "linux", WithOS("macos"), WithEnableCache()).prefs
	if fmt.Sprint(cached["browser.sessionhistory.max_total_viewers"]) != "-1" {
		t.Errorf("WithEnableCache: max_total_viewers = %v, want -1", cached["browser.sessionhistory.max_total_viewers"])
	}
}

// Python sets the quota pref from the host's disk (utils.py); a launch with a throwaway
// profile on a RAM-sized tmpfs would otherwise report a disk this machine does not have.
func TestPlanPinsTheStorageQuotaToTheHostsDisk(t *testing.T) {
	disk := int32(244140625)
	t.Cleanup(SetStockProfileDiskKB(func() int32 { return disk }))
	if got := hostHidingPlan(t, "linux", WithOS("windows")).prefs["dom.quotaManager.temporaryStorage.fixedLimit"]; got != disk {
		t.Errorf("fixedLimit = %v, want %d", got, disk)
	}
	if got := hostHidingPlan(t, "linux", WithOS("windows"), WithFirefoxUserPref("dom.quotaManager.temporaryStorage.fixedLimit", 7)).prefs["dom.quotaManager.temporaryStorage.fixedLimit"]; got != 7 {
		t.Errorf("a caller's fixedLimit became %v, want 7", got)
	}
	disk = 0
	if got, set := hostHidingPlan(t, "linux", WithOS("windows")).prefs["dom.quotaManager.temporaryStorage.fixedLimit"]; set {
		t.Errorf("a host with no measurable disk sets fixedLimit = %v", got)
	}
}
