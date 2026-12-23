package camoufox

import (
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// The rendering plan, as python/src/camoufox/utils.py plan_rendering and
// host_rendering.py decide it (#196, #581). A page reads canvas and WebGL pixels
// the host renders, whatever the identity claims. An identity on the host's OS
// with no GPU named, or the host's own named, claims the GPU the host's browser
// reports, when fpgen recorded it, and its canvas keeps the fork's seeded noise.
// Any other identity contradicts the pixels, so its canvas readback becomes
// privacy.resistFingerprinting's random placeholder and no noise seed is sent.
// WithCanvasPlaceholder(false) keeps the fork's seeded noise for any identity
// (pythonlib's canvas_noise=False), and true covers every one.

const (
	baselineOverridesPref = "privacy.baselineFingerprintingProtection.overrides"
	webgpuBlocklistPref   = "gfx.blacklist.webgpu"
	// nsIGfxInfo statuses (widget/GfxInfoFeatureStatusDefs.inc). A blocked device
	// resolves requestAdapter() to null.
	featureStatusOK      = 1
	featureBlockedDevice = 4
)

// gpu is a (vendor, renderer) pair, as WEBGL_debug_renderer_info reports it.
type gpu [2]string

// The canvas targets privacy.resistFingerprinting turns on, and only those.
var canvasPlaceholderTargets = []string{
	"+CanvasImageExtractionPrompt",
	"+CanvasExtractionBeforeUserInputIsBlocked",
	"+CanvasExtractionFromThirdPartiesIsBlocked",
}

// coversCanvas reports whether a launch the rendering plan does not decide (one
// WithNoFingerprint presents as the host) turns on the canvas placeholder.
func coversCanvas(placeholder *bool) bool {
	return placeholder == nil || *placeholder
}

// planRendering is plan_rendering: whether the canvas is covered, and the host
// GPU the identity claims. named holds the GPU names the caller or a preset
// gave. probe launches the browser, so it runs only for an identity on the
// host's OS with WebGL on, and no GPU named or, with no placeholder choice, one
// fpgen recorded. With no GPU named, WebGL off or none on the host claims
// nothing and leaves the canvas, rendered as the host's OS, uncovered. A named
// GPU the probe does not confirm, a failed one included, is covered.
func planRendering(targetOS, hostOS string, placeholder *bool, named []gpu, webglDisabled bool, probe func() (*gpu, error)) (bool, *gpu, error) {
	if placeholder != nil && *placeholder {
		return true, nil, nil
	}
	if targetOS == hostOS && len(named) == 0 {
		if webglDisabled {
			return false, nil, nil
		}
		host, err := probe()
		if err != nil || host == nil {
			return false, nil, err
		}
		if fingerprint.RecordedGPU(targetOS, host[0], host[1]) {
			return false, host, nil
		}
	} else if targetOS == hostOS && placeholder == nil && !webglDisabled &&
		!slices.ContainsFunc(named, func(g gpu) bool { return g != named[0] }) &&
		fingerprint.RecordedGPU(targetOS, named[0][0], named[0][1]) {
		if host, err := probe(); err == nil && host != nil && *host == named[0] {
			return false, host, nil
		}
	}
	return placeholder == nil, nil, nil
}

// seedUncoveredCanvas draws the fork's canvas noise seed (canvas-spoofing.patch),
// in [1, 2^32-1] as Python's randint, for a launch that leaves the canvas
// uncovered; under the placeholder the seed is inert, so none is sent.
func seedUncoveredCanvas(cfg *config.Config, covered bool, rng *rand.Rand) {
	if covered || cfg.CanvasSeed != nil {
		return
	}
	cfg.CanvasSeed = config.Uint32(canvasSeed(rng))
}

// canvasSeed is a package var so the conformance replay can draw it as Python's
// module generator does.
var canvasSeed = func(rng *rand.Rand) uint32 {
	if rng == nil {
		return 1 + rand.Uint32N(0xFFFFFFFF)
	}
	return 1 + rng.Uint32N(0xFFFFFFFF)
}

// addCanvasPlaceholder is add_canvas_placeholder: turn the targets on, keeping
// any baseline overrides already set.
func addCanvasPlaceholder(prefs map[string]any) {
	var overrides []string
	if s, _ := prefs[baselineOverridesPref].(string); s != "" {
		for _, o := range strings.Split(s, ",") {
			if o != "" {
				overrides = append(overrides, o)
			}
		}
	}
	prefs[baselineOverridesPref] = strings.Join(append(overrides, canvasPlaceholderTargets...), ",")
}

// setWebGL forces the WebGL context on when the launch claims a WebGL identity,
// whatever the vendor reads (a caller's empty one included), as pythonlib and the
// TypeScript launcher do for every launch that merges one: without it a host whose native GL is refused has no context at all
// (a bot tell), once camoufox.cfg no longer falls back to software. WebGL2 is
// on when the identity's device has it (webgl2: nil when none was drawn). A
// pref the caller set is kept.
func setWebGL(prefs map[string]any, claimed bool, webgl2 *bool) {
	if _, set := prefs["webgl.force-enabled"]; !set && claimed {
		prefs["webgl.force-enabled"] = true
	}
	if webgl2 != nil {
		setDefault(prefs, "webgl.enable-webgl2", *webgl2)
	}
}

// setWebGPU is set_webgpu: Firefox enables WebGPU on Windows and on Apple
// Silicon Macs only, and requestAdapter() hands the page the host's adapter, so
// it resolves only when the identity claims the host's own hardware GPU, and to
// null otherwise, as Windows Firefox does on a blocked device. Prefs the caller
// set are kept.
func setWebGPU(prefs map[string]any, targetOS string, claimed gpu, host *gpu) {
	setDefault(prefs, "dom.webgpu.enabled", targetOS == "windows" || (targetOS == "macos" && claimed[0] == "Apple"))
	if on, _ := prefs["dom.webgpu.enabled"].(bool); on {
		status := featureBlockedDevice
		if host != nil && !fingerprint.SoftwareRenderer(host[1]) && claimed == *host {
			status = featureStatusOK
		}
		setDefault(prefs, webgpuBlocklistPref, status)
	}
}
