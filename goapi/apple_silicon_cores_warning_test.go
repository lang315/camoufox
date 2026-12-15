package camoufox

import (
	"bytes"
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #711: a launch warns when its Apple Silicon Mac claims more cores than the
// host has, as python/tests/test_apple_silicon_cores_warning.py does for
// pythonlib.
func TestAnAppleSiliconMacOnASmallHostWarns(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("", ""))
	cores := 0
	t.Cleanup(SetHostCPUCount(func() int { return cores }))
	// The launch's count and its #711 warning, "" for none.
	launch := func(t *testing.T, hostOS string, usable int, opts ...Option) (uint32, string, error) {
		t.Helper()
		cores = usable
		var warned bytes.Buffer
		p, err := planLaunch(context.Background(), newLaunchConfig(append([]Option{WithExecutablePath(exe), WithHeadless(true),
			WithEnv("PATH=/usr/bin"), WithRand(rand.New(rand.NewPCG(0, 711)))}, opts...)...), hostOS, &warned)
		if err != nil {
			return 0, "", err
		}
		var found string
		for _, line := range strings.Split(warned.String(), leakPrefix) {
			if strings.Contains(line, "Apple Silicon") {
				found += line
			}
		}
		return orZeroU(p.cfg.NavigatorHardwareConcurrency), found, nil
	}
	const hint = `WithCPU(fingerprint.CPU{Arch: "x86"})`
	drawn := []Option{WithCanvasPlaceholder(true), WithOS("macos")}
	arm := slices.Clip(append(drawn, WithCPU(fingerprint.CPU{Arch: "arm"}))) // each case appends its own
	x86 := slices.Clip(append(drawn, WithCPU(fingerprint.CPU{Arch: "x86"})))
	for _, usable := range []int{4, 7} {
		n, warned, err := launch(t, "windows", usable, arm...)
		if err != nil || n != 8 {
			t.Fatalf("%d cores: claims %d, %v", usable, n, err)
		}
		for _, want := range []string{"claims 8 cores", fmt.Sprintf("has %d usable", usable), hint, "WithIKnowWhatImDoing"} {
			if !strings.Contains(warned, want) {
				t.Errorf("%d cores: warned %q, without %q", usable, warned, want)
			}
		}
		// The launch it suggests works and claims no more than the host has.
		if n, warned, err := launch(t, "windows", usable, x86...); err != nil || int(n) > usable || warned != "" {
			t.Errorf("%d cores, x86: claims %d, warned %q, %v", usable, n, warned, err)
		}
	}
	// Below every count the launcher claims, and beside an Apple GPU the caller
	// named or an Apple Silicon host has, no x86 cpu would do.
	named := append(arm, WithWebGLConfig("Apple", "Apple M1, or similar"))
	renderer := WithConfig(&config.Config{WebGLRenderer: "Apple M1, or similar"})
	alone := append(arm, renderer)
	for _, c := range []struct {
		name, hostOS string
		usable       int
		opts         []Option
	}{{"2 cores", "windows", 2, arm}, {"a named Apple GPU", "windows", 4, named}, {"a renderer named alone", "windows", 4, alone},
		{"an Apple Silicon host", "macos", 4, []Option{WithOS("macos")}}} {
		SetHostGPU("Apple", "Apple M1, or similar")
		if _, warned, err := launch(t, c.hostOS, c.usable, c.opts...); err != nil || warned == "" || strings.Contains(warned, hint) {
			t.Errorf("%s: warned %q, %v; want a warning with no x86 hint", c.name, warned, err)
		}
	}
	if _, _, err := launch(t, "macos", 4, WithOS("macos"), WithCPU(fingerprint.CPU{Arch: "x86"})); err == nil || !strings.Contains(err.Error(), "CPU x86 beside") {
		t.Errorf("an x86 cpu on an Apple Silicon host: %v", err)
	}
	if _, _, err := launch(t, "windows", 4, append(x86, renderer)...); err == nil || !strings.Contains(err.Error(), "CPU x86 beside") {
		t.Errorf("an x86 cpu beside a renderer named alone: %v", err)
	}
	eight := uint32(8)
	for name, c := range map[string]struct {
		usable int
		opts   []Option
	}{
		"8 cores":          {8, arm},
		"16 cores":         {16, arm},
		"a caller's count": {4, append(arm, WithConfig(&config.Config{NavigatorHardwareConcurrency: &eight}))},
		"i know":           {4, append(arm, WithIKnowWhatImDoing())},
		"an Intel Mac":     {4, x86},
		"ARM Linux":        {4, []Option{WithCanvasPlaceholder(true), WithOS("linux"), WithCPU(fingerprint.CPU{Arch: "arm"})}},
	} {
		if _, warned, err := launch(t, "windows", c.usable, c.opts...); err != nil || warned != "" {
			t.Errorf("%s: warned %q, %v", name, warned, err)
		}
	}
}
