package camoufox

import (
	"context"
	"io"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/juggler"
)

func cpuBrowser(arch string) *Browser {
	return &Browser{info: juggler.BrowserGetInfoResult{Version: "Firefox/152.0"}, window: launchWindow{outer: [2]uint32{1280, 1040}}, cpuArch: arch}
}

func seedContexts(t *testing.T) {
	t.Helper()
	fresh := contextRand
	t.Cleanup(func() { contextRand = fresh })
}

// #663: a context claims the CPU architecture its browser computes as. An x86
// browser gives a macOS context an Intel Mac, an ARM one an Apple Silicon Mac.
func TestAContextClaimsItsBrowsersCPUArchitecture(t *testing.T) {
	seedContexts(t)
	for _, c := range []struct {
		arch, os string
		apple    bool
	}{{"x86", "macos", false}, {"arm", "macos", true}, {"arm", "", true}} {
		for i := range uint64(30) {
			contextRand = func() *rand.Rand { return rand.New(rand.NewPCG(i, 663)) }
			var opts []ContextOption
			if c.os != "" {
				opts = append(opts, WithContextOS(c.os))
			}
			plan := planOf(t, cpuBrowser(c.arch), opts...)
			renderer := initArg(plan.initScript, "setWebGLRenderer")
			if got := strings.Contains(renderer, "Apple"); got != c.apple || initArg(plan.initScript, "setNavigatorPlatform") != "MacIntel" {
				t.Fatalf("%s browser, os %q, draw %d: platform %q GPU %q, want a Mac (Apple GPU: %v)",
					c.arch, c.os, i, initArg(plan.initScript, "setNavigatorPlatform"), renderer, c.apple)
			}
		}
	}
}

// A context with no OS draws one its browser's CPU runs, and a browser of the
// host's own CPU (no general.cpu_identity) draws any.
func TestAContextWithoutAnOSDrawsOneItsBrowsersCPURuns(t *testing.T) {
	seedContexts(t)
	seen := map[string]bool{}
	for i := range uint64(60) {
		contextRand = func() *rand.Rand { return rand.New(rand.NewPCG(i, 664)) }
		plan := planOf(t, cpuBrowser(""))
		seen[fingerprint.OSFromPlatform(initArg(plan.initScript, "setNavigatorPlatform"))] = true
	}
	if len(seen) < 2 {
		t.Errorf("a browser with no claimed CPU drew only %v", seen)
	}
}

// A browser that claims one CPU refuses a context whose OS has no GPU beside it,
// and a preset whose GPU names the other, with Python's reasons.
func TestAContextRefusesAnotherCPUArchitecture(t *testing.T) {
	arm := cpuBrowser("arm")
	_, err := arm.planContext(context.Background(), contextConfig{os: "windows"})
	if err == nil || !strings.Contains(err.Error(), "This browser computes as an arm CPU (its launch's general.cpu_identity)") ||
		!strings.Contains(err.Error(), "no win GPU fpgen recorded can stand beside it (No GPU fpgen has recorded from Firefox on win sits beside a arm CPU)") ||
		!strings.HasSuffix(err.Error(), "Launch a separate browser for an identity with another CPU.") {
		t.Errorf("an arm browser's windows context: %v", err)
	}

	intel := fingerprint.Preset{
		Navigator: fingerprint.PresetNavigator{Platform: "MacIntel", HardwareConcurrency: 8,
			UserAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:135.0) Gecko/20100101 Firefox/135.0"},
		Screen: fingerprint.PresetScreen{Width: 1920, Height: 1080, ColorDepth: 30},
		WebGL:  fingerprint.PresetWebGL{UnmaskedVendor: "Intel Inc.", UnmaskedRenderer: "Intel(R) Iris(TM) Plus Graphics 640"},
	}
	_, err = arm.planContext(context.Background(), contextConfig{preset: &intel})
	if err == nil || !strings.Contains(err.Error(), "and this identity claims an x86 CPU.") {
		t.Errorf("an arm browser's context from an Intel Mac preset: %v", err)
	}
	if _, err := cpuBrowser("x86").planContext(context.Background(), contextConfig{preset: &intel}); err != nil {
		t.Errorf("an x86 browser's context from an Intel Mac preset: %v", err)
	}
}

// The CPU a context follows is the one the launch's general.cpu_identity names.
func TestALaunchRecordsTheCPUItsContextsFollow(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("", ""))
	// A CPU with no OS draws among every OS, not the one the gate pins (CAMOUFOX_TEST_OS, #345).
	t.Cleanup(SetDefaultOS(""))
	for _, c := range []struct {
		cpu  fingerprint.CPU
		want string
	}{{fingerprint.CPU{Arch: "arm"}, "arm"}, {fingerprint.CPU{Arch: "x86", Manufacturer: "intel"}, "x86"}} {
		lc := &launchConfig{}
		for _, o := range []Option{WithExecutablePath(exe), WithHeadless(true), WithEnv("PATH=/usr/bin"), WithCPU(c.cpu), WithRand(rand.New(rand.NewPCG(1, 663)))} {
			o(lc)
		}
		var warn strings.Builder
		plan, err := planLaunch(context.Background(), lc, "macos", &warn)
		if err != nil {
			t.Fatal(err)
		}
		if got := launchCPUArch(plan.prefs); got != c.want {
			t.Errorf("a launch with cpu %+v: contexts follow %q, want %q", c.cpu, got, c.want)
		}
	}
	if got := launchCPUArch(map[string]any{}); got != "" {
		t.Errorf("a launch with no general.cpu_identity: %q, want the host's", got)
	}
}

// ContextsTestLaunch is TestContextsClaimTheOSTheyAskFor's launch. Its OS list
// keeps every Mac out: an ARM one has no Windows context.
func ContextsTestLaunch(exe string, headless bool) []Option {
	opts := []Option{WithExecutablePath(exe), WithHeadless(headless), WithCanvasPlaceholder(true)}
	// The gate's pinned OS stays: a Linux identity is slow to start on Windows (#345).
	if defaultOS == "" {
		opts = append(opts, WithOS("windows", "linux"))
	}
	return opts
}

// #678: whatever that launch draws, its browser takes the contexts the test asks for.
func TestTheOSContextsLaunchTakesEveryOSItAsksFor(t *testing.T) {
	// Not the OS the gate pins (CAMOUFOX_TEST_OS, #345): the test is about the launch's own OS list.
	t.Cleanup(SetDefaultOS(""))
	exe := plannedBuild(t)
	seedContexts(t)
	t.Cleanup(SetHostGPU("", ""))
	t.Cleanup(SetHostCPUCount(func() int { return 10 }))
	for seed := range uint64(40) {
		lc := &launchConfig{}
		for _, o := range append(ContextsTestLaunch(exe, true), WithEnv("PATH=/usr/bin"), WithRand(rand.New(rand.NewPCG(seed, 678)))) {
			o(lc)
		}
		plan, err := planLaunch(context.Background(), lc, "macos", io.Discard)
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		contextRand = func() *rand.Rand { return rand.New(rand.NewPCG(seed, 678)) }
		for _, os := range []string{"windows", "macos"} {
			if _, err := cpuBrowser(launchCPUArch(plan.prefs)).planContext(context.Background(), contextConfig{os: os}); err != nil {
				t.Fatalf("seed %d, a %s context: %v", seed, os, err)
			}
		}
	}
}
