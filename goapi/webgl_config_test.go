package camoufox

import (
	"context"
	"io"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #620: WithWebGLConfig is launch_options' webgl_config.
func TestALaunchClaimsTheGPUWithWebGLConfigNames(t *testing.T) {
	// Not the OS the gate pins (CAMOUFOX_TEST_OS, #345): two cases draw the OS.
	t.Cleanup(SetDefaultOS(""))
	const (
		vendor = "Google Inc. (Intel)"
		arc    = "ANGLE (Intel, Intel(R) Arc(TM) A750 Graphics Direct3D11 vs_5_0 ps_5_0), or similar"
		host   = "Google Inc. (AMD)"
		hd3200 = "ANGLE (AMD, Radeon HD 3200 Graphics Direct3D11 vs_5_0 ps_5_0), or similar"
	)
	exe := plannedBuild(t)
	// The host's own GPU is not claimed over the pinned one.
	t.Cleanup(SetHostGPU(host, hd3200))
	plan := func(opts ...Option) (*launchPlan, *launchConfig, error) {
		lc := &launchConfig{geoIPTimeout: time.Second}
		for _, o := range append([]Option{WithExecutablePath(exe), WithHeadless(true), WithRand(rand.New(rand.NewPCG(1, 2)))}, opts...) {
			o(lc)
		}
		p, err := planLaunch(context.Background(), lc, "windows", io.Discard)
		return p, lc, err
	}

	p, lc, err := plan(WithOS("windows"), WithWebGLConfig(vendor, arc))
	if err != nil {
		t.Fatal(err)
	}
	if p.cfg.WebGLVendor != vendor || p.cfg.WebGLRenderer != arc || len(p.cfg.WebGLParameters) == 0 {
		t.Errorf("claims %q, %q with %d parameters, want the pinned GPU's device", p.cfg.WebGLVendor, p.cfg.WebGLRenderer, len(p.cfg.WebGLParameters))
	}
	if !lc.canvasCovered || p.contextHost != nil {
		t.Error("a pinned GPU must cover the canvas, as plan_rendering's named_gpu does")
	}

	// merge_into keeps the names the config holds. The device is the pinned
	// one's: no device is recorded for these names, so their own would fail.
	p, _, err = plan(WithOS("windows"), WithWebGLConfig(vendor, arc),
		WithConfig(&config.Config{WebGLVendor: "Acme", WebGLRenderer: "Acme GPU 9000"}))
	if err != nil {
		t.Fatal(err)
	}
	if p.cfg.WebGLRenderer != "Acme GPU 9000" || len(p.cfg.WebGLParameters) == 0 {
		t.Errorf("claims %q, want the config's name kept", p.cfg.WebGLRenderer)
	}

	// WithCPU names the OSes before the OS check, as _os_for_cpu does; the pair
	// is then looked up on the drawn one.
	m1 := WithWebGLConfig("Apple", "Apple M1, or similar")
	apple := WithCPU(fingerprint.CPU{Manufacturer: "apple"})
	p, _, err = plan(apple, m1)
	if err != nil {
		t.Errorf("WithCPU and a pair it fits, without WithOS: %v", err)
	} else if p.cfg.NavigatorPlatform != "MacIntel" || p.cfg.WebGLRenderer != "Apple M1, or similar" {
		t.Errorf("claims %q on %q, want the pinned GPU on macOS", p.cfg.WebGLRenderer, p.cfg.NavigatorPlatform)
	}
	if _, _, err := plan(apple, WithWebGLConfig(vendor, arc)); err == nil || !strings.Contains(err.Error(), "from Firefox on macOS") {
		t.Errorf("WithCPU drawing an OS without the pair: %v, want the refusal", err)
	}

	// With WebGL off no device is looked up, as with Python's block_webgl.
	if _, lc, err := plan(WithOS("windows"), WithWebGLConfig("Nope", "Nope GPU"), WithBlockWebGL()); err != nil || !lc.canvasCovered {
		t.Errorf("block_webgl beside an unrecorded pair: %v, want a covered launch", err)
	}

	for name, c := range map[string]struct {
		want string
		opts []Option
	}{
		"no OS":             {"OS must be set", []Option{WithWebGLConfig(vendor, arc)}},
		"unrecorded pair":   {"No recorded WebGL data", []Option{WithOS("windows"), WithWebGLConfig("Nope", "Nope GPU")}},
		"empty pair":        {"No recorded WebGL data", []Option{WithOS("windows"), WithWebGLConfig("", "")}},
		"CPU contradiction": {"cpu=", []Option{WithOS("windows"), WithWebGLConfig(vendor, arc), WithCPU(fingerprint.CPU{Arch: "arm"})}},
		"no fingerprint":    {"WithNoFingerprint", []Option{WithOS("windows"), WithWebGLConfig(vendor, arc), WithNoFingerprint()}},
	} {
		if _, _, err := plan(c.opts...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}
