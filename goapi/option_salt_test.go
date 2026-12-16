package camoufox

import (
	"context"
	"encoding/json"
	"io"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// planPinned plans a launch whose config names a user agent, with the options,
// and returns what the plan sends as the browser's config. exe is shared, so
// the addons' paths are the same in every plan.
func planPinned(t *testing.T, exe string, skipFingerprint bool, more ...Option) map[string]any {
	t.Helper()
	cfg := &config.Config{NavigatorUserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:159.0) Gecko/20100101 Firefox/159.0"}
	lc := &launchConfig{}
	opts := []Option{
		WithExecutablePath(exe), WithHeadless(true), WithOS("windows"), WithEnv("PATH=/usr/bin"),
		WithRand(rand.New(rand.NewPCG(1, 2))), WithIKnowWhatImDoing(), WithConfig(cfg),
	}
	if skipFingerprint {
		opts = append(opts, WithNoFingerprint())
	}
	opts = append(opts, WithGeoIPAddress("8.8.8.8"))
	for _, o := range append(opts, more...) {
		o(lc)
	}
	p, err := planLaunch(context.Background(), lc, "macos", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := p.cfg.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// #733: utils.py takes the salt and the caller's keys before main_world_eval
// writes allowMainWorld, so a pinned identity draws the same with or without the
// options. goapi wrote the options first and hashed them into the salt.
func TestPlanLaunchOptionsDoNotMoveAPinnedIdentity(t *testing.T) {
	options := map[string][]Option{
		"WithMainWorldEval": {WithMainWorldEval(true)},
		"WithCanvasNoise":   {WithCanvasNoise(0.001, 2)},
		"WithWebRTCLocalIP": {WithWebRTCLocalIP("192.168.1.5", "")},
	}
	// What each option writes; every other key must be what the launch without it draws.
	written := map[string][]string{
		"WithMainWorldEval": {"allowMainWorld"},
		"WithCanvasNoise":   {"canvas:noiseDensity", "canvas:noiseStrength"},
		"WithWebRTCLocalIP": {"webrtc:localipv4"},
	}
	// A country with several languages, so the locale draw has a salt to follow:
	// on a launch with no identity drawn it is the only draw the pinned salt moves.
	t.Cleanup(SetLocate(func(_ context.Context, ip, _ string, _ io.Writer) (*proxy.GeoInfo, error) {
		return &proxy.GeoInfo{IP: ip, Timezone: "Europe/Zurich", CountryISO: "CH", Latitude: 47.37, Longitude: 8.54}, nil
	}))
	t.Cleanup(SetHostIPv6Location(func(context.Context, string, time.Duration) (*proxy.GeoInfo, error) { return nil, nil }))
	exe := plannedBuild(t)
	for _, noFingerprint := range []bool{false, true} {
		base := planPinned(t, exe, noFingerprint)
		for name, o := range options {
			got := planPinned(t, exe, noFingerprint, o...)
			for _, k := range written[name] {
				if _, ok := got[k]; !ok {
					t.Errorf("%s (no fingerprint %v): %s not written", name, noFingerprint, k)
				}
				delete(got, k)
			}
			for k, want := range base {
				if g, _ := json.Marshal(got[k]); string(g) != mustJSON(t, want) {
					t.Errorf("%s (no fingerprint %v): %s is %s, want %s as without the option", name, noFingerprint, k, g, mustJSON(t, want))
				}
			}
			for k := range got {
				if _, ok := base[k]; !ok {
					t.Errorf("%s (no fingerprint %v): %s added", name, noFingerprint, k)
				}
			}
		}
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
