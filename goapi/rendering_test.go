package camoufox

import (
	"errors"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// plan_rendering's branches (#196, #581): the host branch probes only for an
// identity on the host's OS with WebGL on, and claims a GPU fpgen recorded. A
// named one it claims only when the probe reads the same.
func TestRenderingPlanFollowsPlanRendering(t *testing.T) {
	on, off := true, false
	recorded := &gpu{"AMD", "Radeon HD 3200 Graphics, or similar"}
	unrecorded := &gpu{"Acme", "Acme Imaginary GPU"}
	probeErr := errors.New("probe failed")
	for _, c := range []struct {
		name          string
		target        string
		placeholder   *bool
		named         []gpu
		webgl0        bool
		probe         *gpu
		err           error
		probes, cover bool
		host          *gpu
	}{
		{name: "placeholder forced", target: "linux", placeholder: &on, cover: true},
		{name: "another OS", target: "windows", cover: true},
		{name: "another OS, opted out", target: "windows", placeholder: &off},
		{name: "the host's GPU named", target: "linux", named: []gpu{*recorded}, probe: recorded, probes: true, host: recorded},
		{name: "the host's GPU named, opted out", target: "linux", placeholder: &off, named: []gpu{*recorded}},
		{name: "the host's GPU named, WebGL off", target: "linux", named: []gpu{*recorded}, webgl0: true, cover: true},
		{name: "another GPU named", target: "linux", named: []gpu{{"ATI Technologies Inc.", "Radeon HD 3200 Graphics, or similar"}}, probe: recorded, cover: true},
		{name: "an unrecorded GPU named", target: "linux", named: []gpu{*unrecorded}, probe: unrecorded, cover: true},
		{name: "two GPUs named", target: "linux", named: []gpu{*recorded, *unrecorded}, probe: recorded, cover: true},
		{name: "a named GPU, failed probe", target: "linux", named: []gpu{*recorded}, err: probeErr, probes: true, cover: true},
		{name: "WebGL off", target: "linux", webgl0: true},
		{name: "no WebGL on the host", target: "linux", probes: true},
		{name: "a recorded host GPU", target: "linux", probe: recorded, probes: true, host: recorded},
		{name: "an unrecorded host GPU", target: "linux", probe: unrecorded, probes: true, cover: true},
		{name: "an unrecorded host GPU, opted out", target: "linux", placeholder: &off, probe: unrecorded, probes: true},
		{name: "a failed probe", target: "linux", err: probeErr, probes: true},
	} {
		probed := false
		cover, host, err := planRendering(c.target, "linux", c.placeholder, c.named, c.webgl0, func() (*gpu, error) {
			probed = true
			return c.probe, c.err
		})
		// A named GPU's probe failure covers the canvas instead of failing.
		wantErr := c.err
		if len(c.named) > 0 {
			wantErr = nil
		}
		if !errors.Is(err, wantErr) || probed != c.probes || cover != c.cover || !reflect.DeepEqual(host, c.host) {
			t.Errorf("%s: covered %v, host %v, err %v, probed %v; want %v, %v, %v, %v",
				c.name, cover, host, err, probed, c.cover, c.host, wantErr, c.probes)
		}
	}
}

func TestOnlyAnUncoveredCanvasIsSeeded(t *testing.T) {
	for _, covered := range []bool{true, false} {
		cfg := &config.Config{}
		seedUncoveredCanvas(cfg, covered, rand.New(rand.NewPCG(1, 2)))
		if (cfg.CanvasSeed != nil) == covered {
			t.Fatalf("covered %v: canvas seed %v", covered, cfg.CanvasSeed)
		}
	}
}

func TestCanvasPlaceholderKeepsTheCallersOverrides(t *testing.T) {
	prefs := map[string]any{baselineOverridesPref: "+Foo,,-Bar"}
	addCanvasPlaceholder(prefs)
	want := "+Foo,-Bar," + strings.Join(canvasPlaceholderTargets, ",")
	if got := prefs[baselineOverridesPref]; got != want {
		t.Fatalf("overrides = %q, want %q", got, want)
	}
}

// set_webgpu: WebGPU where Firefox has it, with the host's adapter only for an
// identity that claims the host's hardware GPU. The Linux gate never reaches the
// adapter branch, so it is pinned here.
func TestWebGPUFollowsTheClaimedDeviceAndTheHostAdapter(t *testing.T) {
	nvidia := gpu{"Google Inc. (NVIDIA)", "ANGLE (NVIDIA, NVIDIA GeForce RTX 3060 Direct3D11 vs_5_0 ps_5_0, D3D11)"}
	apple := gpu{"Apple", "Apple M1"}
	software := gpu{"Google Inc. (Microsoft)", "ANGLE (Microsoft, Microsoft Basic Render Driver Direct3D11 vs_5_0 ps_5_0, D3D11)"}
	for _, c := range []struct {
		name    string
		os      string
		claimed gpu
		host    *gpu
		enabled bool
		status  any
	}{
		{"windows, a preset's GPU", "windows", nvidia, nil, true, featureBlockedDevice},
		{"windows, the host's GPU", "windows", nvidia, &nvidia, true, featureStatusOK},
		{"windows, another GPU than the host's", "windows", nvidia, &software, true, featureBlockedDevice},
		{"windows, the host's software renderer", "windows", software, &software, true, featureBlockedDevice},
		{"macos, the host's Apple GPU", "macos", apple, &apple, true, featureStatusOK},
		{"macos, an Intel GPU", "macos", gpu{"Intel Inc.", "Intel(R) UHD Graphics 630"}, nil, false, nil},
		{"linux", "linux", gpu{"Mesa", "llvmpipe"}, nil, false, nil},
	} {
		prefs := map[string]any{}
		setWebGPU(prefs, c.os, c.claimed, c.host)
		if prefs["dom.webgpu.enabled"] != c.enabled || prefs[webgpuBlocklistPref] != c.status {
			t.Errorf("%s: dom.webgpu.enabled = %v, %s = %v; want %v, %v",
				c.name, prefs["dom.webgpu.enabled"], webgpuBlocklistPref, prefs[webgpuBlocklistPref], c.enabled, c.status)
		}
	}
	prefs := map[string]any{"dom.webgpu.enabled": true, webgpuBlocklistPref: 4}
	setWebGPU(prefs, "windows", nvidia, &nvidia)
	if prefs[webgpuBlocklistPref] != 4 {
		t.Fatal("a caller's WebGPU status was overwritten")
	}
}

// pythonlib and the TypeScript launcher set webgl.force-enabled with every WebGL
// identity; goapi did not, and a hosted macOS runner whose native GL is refused
// then had no WebGL context.
func TestWebGLIsForcedOnForAnIdentityThatNamesAGPU(t *testing.T) {
	prefs := map[string]any{}
	setWebGL(prefs, true, nil)
	if prefs["webgl.force-enabled"] != true {
		t.Fatalf("an identity naming a GPU: webgl.force-enabled = %v, want true", prefs["webgl.force-enabled"])
	}
	prefs = map[string]any{}
	setWebGL(prefs, false, nil)
	if _, set := prefs["webgl.force-enabled"]; set {
		t.Fatalf("no WebGL identity: webgl.force-enabled set to %v", prefs["webgl.force-enabled"])
	}
	prefs = map[string]any{"webgl.force-enabled": false}
	setWebGL(prefs, true, nil)
	if prefs["webgl.force-enabled"] != false {
		t.Fatalf("the caller's pref was overwritten: %v", prefs["webgl.force-enabled"])
	}
}

// #553: WebGL2 is on exactly when the identity's device has it, as
// launch_options merges webGl2Enabled into the prefs; a caller's pref is kept.
func TestWebGL2FollowsTheIdentitysDevice(t *testing.T) {
	for _, has := range []bool{true, false} {
		prefs := map[string]any{}
		setWebGL(prefs, true, &has)
		if prefs["webgl.enable-webgl2"] != has {
			t.Errorf("a device with WebGL2 %v: webgl.enable-webgl2 = %v", has, prefs["webgl.enable-webgl2"])
		}
	}
	prefs := map[string]any{"webgl.enable-webgl2": true}
	off := false
	setWebGL(prefs, true, &off)
	if prefs["webgl.enable-webgl2"] != true {
		t.Errorf("the caller's webgl.enable-webgl2 was overwritten: %v", prefs["webgl.enable-webgl2"])
	}
}

func TestCoveredCanvasWarns(t *testing.T) {
	if w := launchWarnings(&config.Config{}, nil, true); len(w) != 1 || !strings.Contains(w[0].text(), "WithCanvasPlaceholder(false)") {
		t.Fatalf("covered canvas warnings = %v", w)
	}
}
