package camoufox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// hostGPUProbeTimeout bounds a display that accepts connections but never
// completes the X handshake, which leaves Firefox's GL initialization inside
// getContext() forever. A healthy probe took up to 80 s on a loaded hosted
// Windows runner (`host-gpu-probe-timeout` in ci/tribal-rules.yml).
const hostGPUProbeTimeout = 120 * time.Second

const readGPU = `(() => {
	const gl = document.createElement('canvas').getContext('webgl');
	const info = gl && gl.getExtension('WEBGL_debug_renderer_info');
	return info
		? [gl.getParameter(info.UNMASKED_VENDOR_WEBGL), gl.getParameter(info.UNMASKED_RENDERER_WEBGL)]
		: null;
})()`

// launcherEnv are the variables that choose no device: what Launch adds to the
// browser's environment, and Firefox's logging. A caller that logs each launch
// to its own MOZ_LOG_FILE would otherwise probe every time (#497).
var launcherEnv = []string{"CAMOU_", "FONTCONFIG_FILE", "MOZ_LOG"}

// renderNodeEnv is the one CAMOU_ variable that does: the GPU a headless Linux
// browser draws on.
const renderNodeEnv = "CAMOU_HEADLESS_RENDER_NODE="

// hostGPU is host_rendering.host_gpu: the GPU this machine's browser reports
// with no identity applied, or nil without WebGL. A package var, so tests and
// the conformance replay pin it. Set in init: the probe is itself a launch.
var hostGPU func(ctx context.Context, lc *launchConfig) (*gpu, error)

func init() { hostGPU = probeHostGPU }

var hostGPUs sync.Map // probe key -> *gpu

// probeHostGPU launches the binary about to run, under the same display, env
// and rendering prefs, since headless, Xvfb and a real display can each render
// on another device, and reads its WebGL vendor and renderer. The answer is kept
// for the process.
func probeHostGPU(ctx context.Context, lc *launchConfig) (*gpu, error) {
	env := probeEnv(lc)
	prefs := map[string]any{}
	for _, k := range fingerprint.GPUPrefs() {
		if v, ok := lc.firefoxUserPrefs[k]; ok {
			prefs[k] = v
		}
	}
	key := fmt.Sprint(lc.executablePath, lc.headless, env, prefs)
	if v, ok := hostGPUs.Load(key); ok {
		return v.(*gpu), nil
	}

	ctx, cancel := context.WithTimeout(ctx, hostGPUProbeTimeout)
	defer cancel()
	// The launch forces WebGL on, as the identity's does, which can choose
	// another device.
	opts := []Option{
		WithExecutablePath(lc.executablePath), WithHeadless(lc.headless), WithNoFingerprint(), WithIKnowWhatImDoing(),
		WithEnv(env...), WithFirefoxUserPref("webgl.force-enabled", true),
	}
	for k, v := range prefs {
		opts = append(opts, WithFirefoxUserPref(k, v))
	}
	host, err := readHostGPU(ctx, opts)
	if errors.Is(err, context.DeadlineExceeded) {
		hint := ""
		if d := envValue(env, "DISPLAY"); d != "" {
			hint = fmt.Sprintf(" (DISPLAY=%s); check that the display accepts X connections", d)
		}
		return nil, fmt.Errorf("camoufox: host GPU probe timed out after %v while launching %s%s",
			hostGPUProbeTimeout, lc.executablePath, hint)
	}
	if err != nil {
		return nil, fmt.Errorf("camoufox: host GPU probe failed while launching %s: %w", lc.executablePath, err)
	}
	hostGPUs.Store(key, host)
	return host, nil
}

// failedCard is a browser and the render node its GPU probe failed on.
type failedCard struct{ executablePath, renderNode string }

// failedCards holds this process's failedCard values. A driver that hangs would
// otherwise hold every launch for the probe's whole bound.
var failedCards sync.Map

// probeAutomaticCard is hostGPU on a card nobody named, which a failure drops
// and does not fail the launch. It leaves the launch without the card half of
// the time the caller has left.
func probeAutomaticCard(ctx context.Context, lc *launchConfig, card failedCard, warn io.Writer) *gpu {
	probeCtx := ctx
	if end, ok := ctx.Deadline(); ok {
		var cancel context.CancelFunc
		probeCtx, cancel = context.WithTimeout(ctx, time.Until(end)/2)
		defer cancel()
	}
	h, err := hostGPU(probeCtx, lc)
	// A caller who gave up says nothing about the card.
	if err != nil && ctx.Err() == nil {
		failedCards.Store(card, true)
		fmt.Fprintf(warn, "camoufox: probing the host's GPU on %s failed, launching without it: %v\n", card.renderNode, err)
	}
	if err != nil {
		return nil
	}
	return h
}

func readHostGPU(ctx context.Context, opts []Option) (*gpu, error) {
	b, err := launch(ctx, opts...)
	if err != nil {
		return nil, err
	}
	defer b.Close()
	page, err := b.DefaultContext().NewPage(ctx)
	if err != nil {
		return nil, err
	}
	v, err := page.Evaluate(ctx, readGPU)
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, nil
	}
	pair, ok := v.([]any)
	if !ok || len(pair) != 2 {
		return nil, fmt.Errorf("WebGL reported %v, not a vendor and a renderer", v)
	}
	vendor, _ := pair[0].(string)
	renderer, _ := pair[1].(string)
	return &gpu{vendor, renderer}, nil
}

// probeEnv is the browser's environment without the launcher's own variables,
// with the virtual display the launch renders on.
func probeEnv(lc *launchConfig) []string {
	env := slices.DeleteFunc(baseEnv(lc), func(e string) bool {
		return !strings.HasPrefix(e, renderNodeEnv) &&
			slices.ContainsFunc(launcherEnv, func(p string) bool { return strings.HasPrefix(e, p) })
	})
	if lc.virtualDisplay != "" {
		env = withoutWayland(env)
		env = append(env, "DISPLAY="+lc.virtualDisplay, "GDK_BACKEND=x11", "MOZ_ENABLE_WAYLAND=0")
	}
	slices.Sort(env)
	return env
}

func envValue(env []string, name string) string {
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, name+"="); ok {
			return v
		}
	}
	return ""
}
