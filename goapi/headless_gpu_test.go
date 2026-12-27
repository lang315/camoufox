//go:build !windows

package camoufox

import (
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #799: a headless launch on Linux names the card the browser draws on, and the
// host GPU probe runs with it. python/tests/test_headless_gpu.py's twin.
func TestHeadlessLaunchNamesTheHostCard(t *testing.T) {
	boot := amdCard
	boot.BootVGA = ptr("1")
	const amd, nvidia = renderNodeEnv + "/dev/dri/renderD128", renderNodeEnv + "/dev/dri/renderD129"
	// What the probe reads: GPUs fpgen recorded on Linux, and one it never did.
	radeon, intel := &gpu{"AMD", "Radeon R9 200 Series, or similar"}, &gpu{"Intel", "Intel(R) HD Graphics, or similar"}
	llvmpipe, unrecorded := &gpu{"Mesa", "llvmpipe, or similar"}, &gpu{"Red Hat", "virgl"}
	x11 := WithEnv("DISPLAY=:0")
	for name, tc := range map[string]struct {
		devices         []vectorDevice
		closed          bool // this user cannot open the render nodes
		gpuEnv          string
		opts            []Option
		hostOS          string
		onCard, without *gpu // what the probe reads with a render node named and with none
		cardNoWebGL     bool
		cardErr         error
		want            string // the browser's entry, "" for none
		probes          int
		covered         bool
		claimed         *gpu
		err             error
		message         string // in the error, or in what is warned
	}{
		"the only GPU":              {devices: []vectorDevice{amdCard}, want: amd, probes: 1, claimed: radeon},
		"the boot card of several":  {devices: []vectorDevice{nvidiaCard, boot}, want: amd, probes: 1, claimed: radeon},
		"with a display":            {devices: []vectorDevice{boot}, opts: []Option{x11}, want: amd, probes: 1, claimed: radeon},
		"no boot card names none":   {devices: []vectorDevice{nvidiaCard, amdCard}, opts: []Option{x11}, probes: 1, claimed: llvmpipe, message: "This host has 2 GPUs"},
		"a card nobody can open":    {devices: []vectorDevice{amdCard}, closed: true, opts: []Option{x11}, probes: 1, claimed: llvmpipe},
		"CAMOUFOX_GPU's":            {devices: []vectorDevice{nvidiaCard, boot}, gpuEnv: "nvidia", want: nvidia, probes: 1, claimed: radeon},
		"WithGPU over CAMOUFOX_GPU": {devices: []vectorDevice{nvidiaCard, boot}, gpuEnv: "amd", opts: []Option{WithGPU("nvidia")}, want: nvidia, probes: 1, claimed: radeon},
		"the caller's node wins":    {devices: []vectorDevice{nvidiaCard, boot}, gpuEnv: "amd", opts: []Option{WithEnv(nvidia)}, want: nvidia, probes: 1, claimed: radeon},
		"the caller's empty one too": {devices: []vectorDevice{boot}, opts: []Option{WithEnv(renderNodeEnv)}, want: renderNodeEnv, probes: 1,
			onCard: llvmpipe, claimed: llvmpipe},
		"WithGPU and the same node": {devices: []vectorDevice{nvidiaCard, boot}, opts: []Option{WithGPU("nvidia"), WithEnv(nvidia)}, want: nvidia, probes: 1, claimed: radeon},
		"no GPU":                    {probes: 1, claimed: llvmpipe},
		"headful":                   {devices: []vectorDevice{boot}, opts: []Option{WithHeadless(false)}, probes: 1, claimed: llvmpipe},

		// The automatic choice never makes a launch worse than one that names no card.
		"an ARM CPU beside an x86 GPU": {devices: []vectorDevice{amdCard}, opts: []Option{WithCPU(fingerprint.CPU{Arch: "arm"})},
			onCard: intel, probes: 2, claimed: llvmpipe},
		"an AMD CPU beside an Intel GPU": {devices: []vectorDevice{amdCard}, opts: []Option{WithCPU(fingerprint.CPU{Manufacturer: "amd"}),
			WithConfig(&config.Config{NavigatorHardwareConcurrency: config.Uint32(8)})}, onCard: intel, probes: 2, claimed: llvmpipe},
		"no WebGL on the card": {devices: []vectorDevice{amdCard}, cardNoWebGL: true, probes: 2, claimed: llvmpipe},
		"a GPU named over an uncovered canvas": {devices: []vectorDevice{amdCard},
			opts: []Option{WithCanvasPlaceholder(false), WithWebGLConfig(llvmpipe[0], llvmpipe[1])}},
		"a probe that fails on a card a pin names": {devices: []vectorDevice{amdCard}, opts: []Option{WithWebGLConfig(llvmpipe[0], llvmpipe[1])},
			cardErr: errors.New("no answer"), probes: 2, claimed: llvmpipe, message: "launching without it: no answer"},
		"canvas noise on":            {devices: []vectorDevice{amdCard}, opts: []Option{WithCanvasPlaceholder(true)}, want: amd, covered: true},
		"WebGL blocked":              {devices: []vectorDevice{amdCard}, opts: []Option{WithBlockWebGL()}, want: amd},
		"a GPU fpgen never recorded": {devices: []vectorDevice{amdCard}, onCard: unrecorded, probes: 2, claimed: llvmpipe},
		"a pinned llvmpipe": {devices: []vectorDevice{amdCard}, opts: []Option{WithWebGLConfig(llvmpipe[0], llvmpipe[1])},
			probes: 2, claimed: llvmpipe},
		"a node EGL has no device for": {devices: []vectorDevice{amdCard}, opts: []Option{x11}, onCard: llvmpipe, without: radeon, probes: 2, claimed: radeon},
		"a probe that fails on the card": {devices: []vectorDevice{amdCard}, cardErr: errors.New("no answer"), probes: 2, claimed: llvmpipe,
			message: "renderD128 failed, launching without it: no answer"},
		"a named card is kept":     {devices: []vectorDevice{amdCard}, gpuEnv: "amd", onCard: unrecorded, want: amd, probes: 1, covered: true},
		"a named card in software": {devices: []vectorDevice{amdCard}, opts: []Option{WithGPU("amd")}, onCard: llvmpipe, want: amd, probes: 1, claimed: llvmpipe, message: "/dev/dri/renderD128, but"},
		"and with a GPU pinned": {devices: []vectorDevice{amdCard}, opts: []Option{WithEnv(amd), WithWebGLConfig(radeon[0], radeon[1])},
			onCard: llvmpipe, want: amd, probes: 1, covered: true, message: "/dev/dri/renderD128, but"},
		"an identity of another OS":   {devices: []vectorDevice{amdCard}, opts: []Option{WithOS("windows")}, want: amd, covered: true},
		"no identity names none":      {devices: []vectorDevice{amdCard}, opts: []Option{WithNoFingerprint(), WithOS()}, covered: true},
		"WithGPU with no identity":    {devices: []vectorDevice{amdCard}, opts: []Option{WithNoFingerprint(), WithOS(), WithGPU("amd")}, want: amd, covered: true},
		"a GPU that is not there":     {devices: []vectorDevice{amdCard}, opts: []Option{WithGPU("nvidia")}, err: ErrGpuNotFound},
		"CAMOUFOX_GPU not there":      {devices: []vectorDevice{amdCard}, gpuEnv: "nvidia", err: ErrGpuNotFound},
		"WithGPU on a host with none": {opts: []Option{WithGPU("0")}, err: ErrNoGpuFound},
		"WithGPU naming none of two":  {devices: []vectorDevice{nvidiaCard, amdCard}, opts: []Option{WithGPU("")}, err: ErrAmbiguousGpuSelection, message: "Name one with WithGPU"},
		"WithGPU nobody can open":     {devices: []vectorDevice{amdCard}, closed: true, opts: []Option{WithGPU("amd")}, err: ErrGpuSoftwareFallback, message: "cannot open /dev/dri/renderD128"},
		"CAMOUFOX_GPU's not opening":  {devices: []vectorDevice{amdCard}, closed: true, gpuEnv: "amd", err: ErrGpuSoftwareFallback, message: "cannot open /dev/dri/renderD128"},
		"WithGPU and another node":    {devices: []vectorDevice{nvidiaCard, boot}, opts: []Option{WithGPU("nvidia"), WithEnv(amd)}, err: errAny, message: `WithGPU("nvidia") is /dev/dri/renderD129, but the environment has CAMOU_HEADLESS_RENDER_NODE='/dev/dri/renderD128'`},
		"WithGPU and the empty node":  {devices: []vectorDevice{boot}, opts: []Option{WithGPU("amd"), WithEnv(renderNodeEnv)}, err: errAny, message: "CAMOU_HEADLESS_RENDER_NODE=''"},
		"WithGPU headful":             {opts: []Option{WithGPU("0"), WithHeadless(false)}, err: errAny, message: "WithGPU applies to WithHeadless(true) on Linux only"},
		"WithGPU on another host OS":  {opts: []Option{WithGPU("0")}, hostOS: "macos", err: errAny, message: "WithGPU applies to WithHeadless(true) on Linux only"},
	} {
		t.Run(name, func(t *testing.T) {
			fakeGPUHost(t, tc.devices...)
			if tc.closed {
				closeNodes(t, gpuRoot, tc.devices)
			}
			t.Setenv(gpuEnvVar, tc.gpuEnv)
			nodes := func(env []string) []string {
				return slices.DeleteFunc(slices.Clone(env), func(e string) bool { return !strings.HasPrefix(e, renderNodeEnv) })
			}
			old := hostGPU
			t.Cleanup(func() { hostGPU = old })
			var probed [][]string
			hostGPU = func(_ context.Context, lc *launchConfig) (*gpu, error) {
				node := nodes(probeEnv(lc))
				probed = append(probed, node)
				if len(node) == 0 {
					return orGPU(tc.without, llvmpipe), nil
				}
				if tc.cardNoWebGL || tc.cardErr != nil {
					return nil, tc.cardErr
				}
				return orGPU(tc.onCard, radeon), nil
			}
			hostOS := "linux"
			if tc.hostOS != "" {
				hostOS = tc.hostOS
			}
			exe, _ := fakeBundle(t)
			writeFile(t, exe, "")
			if err := os.Chmod(exe, 0o755); err != nil {
				t.Fatal(err)
			}
			lc := newLaunchConfig(append([]Option{WithExecutablePath(exe), WithFirefoxVersion("159"), WithHeadless(true), WithOS(hostOS),
				WithEnv("HOME=" + t.TempDir())}, tc.opts...)...)
			var warned strings.Builder
			plan, err := planLaunch(context.Background(), lc, hostOS, &warned)
			if tc.err != nil {
				if err == nil || tc.err != errAny && !errors.Is(err, tc.err) || !strings.Contains(err.Error(), tc.message) {
					t.Fatalf("planLaunch: %v, want %v %q", err, tc.err, tc.message)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.message == "" && strings.Contains(warned.String(), "/dev/dri/") {
				t.Errorf("warned %q of a card", warned.String())
			}
			if !strings.Contains(warned.String(), tc.message) {
				t.Errorf("warned %q, want %q", warned.String(), tc.message)
			}
			if !tc.covered && strings.Contains(warned.String(), "using the canvas placeholder") {
				t.Errorf("warned %q of a placeholder the launch does not have", warned.String())
			}
			var want []string
			if tc.want != "" {
				want = []string{tc.want}
			}
			if got := nodes(plan.env); !slices.Equal(got, want) {
				t.Errorf("the browser has %q, want %q", got, want)
			}
			if len(probed) != tc.probes || tc.probes > 0 && !slices.Equal(probed[len(probed)-1], want) {
				t.Errorf("probed with %q, want %d probes, the last with %q", probed, tc.probes, want)
			}
			if lc.canvasCovered != tc.covered || (lc.claimedHostGPU == nil) != (tc.claimed == nil) || tc.claimed != nil && *lc.claimedHostGPU != *tc.claimed {
				t.Errorf("covered %v claiming %v, want %v claiming %v", lc.canvasCovered, lc.claimedHostGPU, tc.covered, tc.claimed)
			}
		})
	}
}

// #799: a card whose probe failed is not probed again, unless the caller gave up on it.
func TestHeadlessCardWhoseProbeFailed(t *testing.T) {
	for name, cancelled := range map[string]bool{"failed": false, "cancelled": true} {
		t.Run(name, func(t *testing.T) {
			fakeGPUHost(t, amdCard)
			exe, _ := fakeBundle(t)
			writeFile(t, exe, "")
			if err := os.Chmod(exe, 0o755); err != nil {
				t.Fatal(err)
			}
			old := hostGPU
			t.Cleanup(func() { hostGPU = old })
			onCard := 0
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			hostGPU = func(_ context.Context, lc *launchConfig) (*gpu, error) {
				if lc.renderNode == "" {
					return &gpu{"Mesa", "llvmpipe, or similar"}, nil
				}
				onCard++
				if cancelled {
					cancel()
				}
				return nil, errors.New("no answer")
			}
			for range 2 {
				lc := newLaunchConfig(WithExecutablePath(exe), WithFirefoxVersion("159"), WithHeadless(true), WithOS("linux"), WithEnv("HOME="+t.TempDir()))
				if _, err := planLaunch(ctx, lc, "linux", io.Discard); err != nil {
					t.Fatal(err)
				}
				ctx = context.Background()
			}
			if want := map[bool]int{false: 1, true: 2}[cancelled]; onCard != want {
				t.Errorf("%d probes on the card, want %d", onCard, want)
			}
		})
	}
}

// #799: the probe on an automatic card leaves the launch half of the caller's time.
func TestHeadlessCardProbeLeavesTimeForTheLaunch(t *testing.T) {
	fakeGPUHost(t, amdCard)
	exe, _ := fakeBundle(t)
	writeFile(t, exe, "")
	if err := os.Chmod(exe, 0o755); err != nil {
		t.Fatal(err)
	}
	old := hostGPU
	t.Cleanup(func() { hostGPU = old })
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	whole, _ := ctx.Deadline()
	var onCard, after time.Time
	hostGPU = func(ctx context.Context, lc *launchConfig) (*gpu, error) {
		if lc.renderNode != "" {
			onCard, _ = ctx.Deadline()
			return nil, context.DeadlineExceeded
		}
		after, _ = ctx.Deadline()
		return &gpu{"Mesa", "llvmpipe, or similar"}, nil
	}
	lc := newLaunchConfig(WithExecutablePath(exe), WithFirefoxVersion("159"), WithHeadless(true), WithOS("linux"), WithEnv("HOME="+t.TempDir()))
	if _, err := planLaunch(ctx, lc, "linux", io.Discard); err != nil {
		t.Fatal(err)
	}
	if left := whole.Sub(onCard); left < 29*time.Minute { // half of what was left when it began
		t.Errorf("the probe on the card leaves %v of an hour", left)
	}
	if !after.Equal(whole) {
		t.Errorf("the second probe ends at %v, want the caller's %v", after, whole)
	}
}

// errAny is an error of no kind of its own.
var errAny = errors.New("any")

func orGPU(g, or *gpu) *gpu {
	if g != nil {
		return g
	}
	return or
}
