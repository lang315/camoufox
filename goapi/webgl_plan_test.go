package camoufox

import (
	"context"
	"io"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// #553: a launch claims the whole WebGL device behind its GPU, as
// launch_options merges webgl.to_config: extensions, parameters and shader
// precisions for WebGL1 and, when the device has it, WebGL2, with the pref
// that turns WebGL2 on or off to match.
func TestALaunchClaimsTheWholeWebGLDevice(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("", ""))
	plan := func(opts ...Option) (*launchPlan, error) {
		lc := &launchConfig{geoIPTimeout: time.Second}
		for _, o := range append([]Option{WithExecutablePath(exe), WithHeadless(true), WithRand(rand.New(rand.NewPCG(1, 2)))}, opts...) {
			o(lc)
		}
		return planLaunch(context.Background(), lc, "macos", io.Discard)
	}
	for _, osName := range []string{"windows", "macos", "linux"} {
		p, err := plan(WithOS(osName))
		if err != nil {
			t.Fatal(err)
		}
		c := p.cfg
		if len(c.WebGLSupportedExtensions) == 0 || len(c.WebGLParameters) == 0 || len(c.WebGLShaderPrecisionFormats) == 0 {
			t.Errorf("%s: WebGL1 extensions %d, parameters %d, precisions %d: want the device's", osName,
				len(c.WebGLSupportedExtensions), len(c.WebGLParameters), len(c.WebGLShaderPrecisionFormats))
		}
		webgl2, ok := p.prefs["webgl.enable-webgl2"].(bool)
		if !ok || webgl2 != (len(c.WebGL2Parameters) > 0) {
			t.Errorf("%s: webgl.enable-webgl2 %v beside %d WebGL2 parameters", osName, p.prefs["webgl.enable-webgl2"], len(c.WebGL2Parameters))
		}
	}

	// A GPU fpgen never recorded has no device to claim, as webgl_for_gpu refuses it.
	_, err := plan(WithOS("windows"), WithConfig(&config.Config{
		WebGLVendor: "Google Inc. (Acme)", WebGLRenderer: "ANGLE (Acme, Acme GPU 9000 Direct3D11 vs_5_0 ps_5_0)"}))
	if err == nil || !strings.Contains(err.Error(), "No recorded WebGL data") {
		t.Errorf("a GPU fpgen never recorded: %v, want the refusal", err)
	}

	// With WebGL off there is no device, as with block_webgl.
	p, err := plan(WithOS("windows"), WithFirefoxUserPref("webgl.disabled", true))
	if err != nil {
		t.Fatal(err)
	}
	if p.cfg.WebGLParameters != nil {
		t.Error("WebGL is off, yet the identity claims a device")
	}
	if _, set := p.prefs["webgl.enable-webgl2"]; set {
		t.Error("WebGL is off, yet webgl.enable-webgl2 is set")
	}
}
