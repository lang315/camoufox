package camoufox

import (
	"context"
	"errors"
	"io"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// planExtra plans a Windows launch of cfg on a macOS host, with any options after
// the fixed ones.
func planExtra(t *testing.T, cfg *config.Config, more ...Option) (*launchPlan, error) {
	t.Helper()
	lc := &launchConfig{}
	for _, o := range []Option{
		WithExecutablePath(plannedBuild(t)), WithHeadless(true), WithOS("windows"), WithEnv("PATH=/usr/bin"),
		WithRand(rand.New(rand.NewPCG(1, 2))), WithIKnowWhatImDoing(), WithConfig(cfg),
	} {
		o(lc)
	}
	for _, o := range more {
		o(lc)
	}
	return planLaunch(context.Background(), lc, "macos", io.Discard)
}

// #705: a key in Config.Extra that has a named field is kept as the field is, as
// Python keeps every key the caller sets.
func TestPlanLaunchKeepsAnExtraKeyThatHasAField(t *testing.T) {
	extra := map[string]any{
		"navigator.hardwareConcurrency": 2,
		"cpu:arch":                      "x86",
		"cpu:manufacturer":              "amd",
	}
	cfg := &config.Config{Extra: maps.Clone(extra)}
	p, err := planExtra(t, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if n := p.cfg.NavigatorHardwareConcurrency; n == nil || *n != 2 {
		t.Errorf("navigator.hardwareConcurrency %d, want the 2 in Extra", orZeroU(n))
	}
	// Read from the named fields only (CPUIdentityPref).
	named, err := planExtra(t, &config.Config{CPUArch: "x86", CPUManufacturer: "amd"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := p.prefs["general.cpu_identity"], named.prefs["general.cpu_identity"]; want == nil || got != want {
		t.Errorf("general.cpu_identity %v, want %v as with the named fields", got, want)
	}
	if !maps.Equal(cfg.Extra, extra) {
		t.Errorf("caller's Extra became %v", cfg.Extra)
	}
}

// #705: a key set both ways is refused, and so is a value its field does not hold.
func TestPlanLaunchRefusesABadExtraKey(t *testing.T) {
	_, err := planExtra(t, &config.Config{
		NavigatorHardwareConcurrency: config.Uint32(4),
		Extra:                        map[string]any{"navigator.hardwareConcurrency": 2},
	})
	for _, name := range []string{"Config.NavigatorHardwareConcurrency", `Config.Extra["navigator.hardwareConcurrency"]`} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("set both ways: error %v, want one naming %s", err, name)
		}
	}
	for key, value := range map[string]any{
		"navigator.hardwareConcurrency": "2",      // the schema's type check
		"fonts":                         []any{1}, // an array the schema accepts, of the wrong elements
		"screen.width":                  true,     // a bool the schema takes for a number
		"screen.height":                 1 << 32,  // a number the field cannot hold
	} {
		_, err := planExtra(t, &config.Config{Extra: map[string]any{key: value}})
		if !errors.Is(err, ErrInvalidPropertyType) || !strings.Contains(err.Error(), key) {
			t.Errorf("%s: %v: error %v, want InvalidPropertyType naming the key", key, value, err)
		}
	}
	// The build no longer reads navigator.buildID: it is not promoted, so not checked.
	if _, err := planExtra(t, &config.Config{Extra: map[string]any{"navigator.buildID": 5}}); err != nil {
		t.Errorf("a removed key: %v, want none", err)
	}
}

// #705, #728: an empty value is as unset in Extra as in the field, so it is no
// second setting of a key the field holds.
func TestPlanLaunchTakesAnEmptyExtraValueAsUnset(t *testing.T) {
	p, err := planExtra(t, &config.Config{Timezone: "Europe/Paris", Extra: map[string]any{"timezone": ""}})
	if err != nil {
		t.Fatal(err)
	}
	if p.cfg.Timezone != "Europe/Paris" {
		t.Errorf("timezone %q, want the field's Europe/Paris", p.cfg.Timezone)
	}
}

// #705: the options that write config keys write the launch's copy, whichever
// order they come in; Python's main_world_eval leaves a key the caller set.
func TestPlanLaunchOptionsLeaveTheCallersConfigAlone(t *testing.T) {
	newCfg := func() *config.Config {
		return &config.Config{Extra: map[string]any{
			"allowMainWorld": false, "canvas:noiseDensity": 0.5, "canvas:noiseStrength": 9, "webrtc:localipv4": "10.0.0.9",
		}}
	}
	options := []Option{WithMainWorldEval(true), WithCanvasNoise(0.001, 2), WithWebRTCLocalIP("192.168.1.5", "")}
	for name, order := range map[string]func(Option, []Option) []Option{
		"before WithConfig": func(c Option, o []Option) []Option { return append(slices.Clone(o), c) },
		"after WithConfig":  func(c Option, o []Option) []Option { return append([]Option{c}, o...) },
	} {
		cfg := newCfg()
		lc := &launchConfig{}
		for _, o := range append([]Option{
			WithExecutablePath(plannedBuild(t)), WithHeadless(true), WithOS("windows"), WithEnv("PATH=/usr/bin"),
			WithRand(rand.New(rand.NewPCG(1, 2))), WithIKnowWhatImDoing(),
		}, order(WithConfig(cfg), options)...) {
			o(lc)
		}
		p, err := planLaunch(context.Background(), lc, "macos", io.Discard)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !reflect.DeepEqual(cfg, newCfg()) {
			t.Errorf("%s: the caller's Config became %+v", name, cfg)
		}
		if a := p.cfg.AllowMainWorld; a == nil || *a {
			t.Errorf("%s: allowMainWorld %v, want the caller's false", name, a)
		}
		if p.cfg.WebRTCLocalIPv4 != "192.168.1.5" || *p.cfg.CanvasNoiseDensity != 0.001 || *p.cfg.CanvasNoiseStrength != 2 {
			t.Errorf("%s: config %+v, want the options' canvas noise and WebRTC IP", name, p.cfg)
		}
	}
	p, err := planExtra(t, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if p.cfg.AllowMainWorld != nil {
		t.Errorf("no option, no key: allowMainWorld %v, want unset", *p.cfg.AllowMainWorld)
	}
	lc := &launchConfig{}
	for _, o := range []Option{WithExecutablePath(plannedBuild(t)), WithHeadless(true), WithOS("windows"), WithEnv("PATH=/usr/bin"),
		WithRand(rand.New(rand.NewPCG(1, 2))), WithIKnowWhatImDoing(), WithMainWorldEval(true)} {
		o(lc)
	}
	p, err = planLaunch(context.Background(), lc, "macos", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if a := p.cfg.AllowMainWorld; a == nil || !*a {
		t.Errorf("WithMainWorldEval(true), no key: allowMainWorld %v, want true", a)
	}
}
