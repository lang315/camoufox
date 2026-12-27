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
)

// #799: a headless launch on Linux names the card the browser draws on, and the
// host GPU probe runs with it. python/tests/test_headless_gpu.py's twin.
func TestHeadlessLaunchNamesTheHostCard(t *testing.T) {
	boot := amdCard
	boot.BootVGA = ptr("1")
	const amd, nvidia = renderNodeEnv + "/dev/dri/renderD128", renderNodeEnv + "/dev/dri/renderD129"
	for name, tc := range map[string]struct {
		devices []vectorDevice
		gpuEnv  string
		opts    []Option
		hostOS  string
		want    string // the browser's entry, "" for none
		err     error
		message string
	}{
		"the only GPU":                {devices: []vectorDevice{amdCard}, want: amd},
		"the boot card of several":    {devices: []vectorDevice{nvidiaCard, boot}, want: amd},
		"with a display":              {devices: []vectorDevice{boot}, opts: []Option{WithEnv("DISPLAY=:0")}, want: amd},
		"no boot card is software":    {devices: []vectorDevice{nvidiaCard, amdCard}, want: renderNodeEnv},
		"CAMOUFOX_GPU's":              {devices: []vectorDevice{nvidiaCard, boot}, gpuEnv: "nvidia", want: nvidia},
		"WithGPU over CAMOUFOX_GPU":   {devices: []vectorDevice{nvidiaCard, boot}, gpuEnv: "amd", opts: []Option{WithGPU("nvidia")}, want: nvidia},
		"the caller's node wins":      {devices: []vectorDevice{nvidiaCard, boot}, opts: []Option{WithGPU("amd"), WithEnv(nvidia)}, want: nvidia},
		"the caller's empty one too":  {devices: []vectorDevice{boot}, opts: []Option{WithEnv(renderNodeEnv)}, want: renderNodeEnv},
		"no GPU":                      {},
		"another host OS":             {devices: []vectorDevice{boot}, hostOS: "macos"},
		"headful":                     {devices: []vectorDevice{boot}, opts: []Option{WithHeadless(false)}},
		"a GPU that is not there":     {devices: []vectorDevice{amdCard}, opts: []Option{WithGPU("nvidia")}, err: ErrGpuNotFound},
		"WithGPU on a host with none": {opts: []Option{WithGPU("0")}, err: ErrNoGpuFound},
		"WithGPU headful":             {opts: []Option{WithGPU("0"), WithHeadless(false)}, message: "WithGPU applies to WithHeadless(true) on Linux only"},
		"WithGPU on another host OS":  {opts: []Option{WithGPU("0")}, hostOS: "macos", message: "WithGPU applies to WithHeadless(true) on Linux only"},
	} {
		t.Run(name, func(t *testing.T) {
			fakeGPUHost(t, tc.devices...)
			t.Setenv(gpuEnvVar, tc.gpuEnv)
			old := hostGPU
			t.Cleanup(func() { hostGPU = old })
			var probed [][]string
			hostGPU = func(_ context.Context, lc *launchConfig) (*gpu, error) {
				probed = append(probed, probeEnv(lc))
				return nil, nil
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
			plan, err := planLaunch(context.Background(), lc, hostOS, io.Discard)
			if tc.err != nil || tc.message != "" {
				if err == nil || tc.err != nil && !errors.Is(err, tc.err) || !strings.Contains(err.Error(), tc.message) {
					t.Fatalf("planLaunch: %v, want %v %q", err, tc.err, tc.message)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(probed) != 1 {
				t.Fatalf("%d probes, want 1", len(probed))
			}
			var want []string
			if tc.want != "" {
				want = []string{tc.want}
			}
			for what, env := range map[string][]string{"browser": plan.env, "probe": probed[0]} {
				got := slices.DeleteFunc(slices.Clone(env), func(e string) bool { return !strings.HasPrefix(e, renderNodeEnv) })
				if !slices.Equal(got, want) {
					t.Errorf("the %s has %q, want %q", what, got, want)
				}
			}
		})
	}
}
