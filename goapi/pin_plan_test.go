package camoufox

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #659: a launch keeps the drawn core count when it will pin the browser to it,
// and pins whenever the identity reports fewer cores than the host has, as
// Python's pinned_core_count does with pin_cpu_cores on or off. macOS has no
// affinity API.
func TestPlanLaunchPinsTheCoreCount(t *testing.T) {
	// Not the OS the gate pins (CAMOUFOX_TEST_OS, #345): the preset names its own.
	t.Cleanup(SetDefaultOS(""))
	exe := plannedBuild(t)
	windows := func(cores int) Option {
		return WithPreset(fingerprint.Preset{
			Navigator: fingerprint.PresetNavigator{
				UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:159.0) Gecko/20100101 Firefox/159.0",
				Platform:  "Win32", HardwareConcurrency: cores},
			Screen: fingerprint.PresetScreen{Width: 1920, Height: 1080},
		})
	}
	amd := WithCPU(fingerprint.CPU{Manufacturer: "amd"})
	two := WithConfig(&config.Config{NavigatorHardwareConcurrency: config.Uint32(2)})
	pin := WithPinCPUCores(true)
	for _, c := range []struct {
		name  string
		os    string
		host  int
		opts  []Option
		count uint32
		pins  int
	}{
		{"the drawn count is kept", "windows", 16, []Option{pin}, 8, 8},
		{"a host that cannot pin reports its own", "macos", 16, []Option{pin}, 16, 0},
		{"off reports the host's", "windows", 16, nil, 16, 0},
		{"off, a host count the table lacks is snapped and pinned", "windows", 64, nil, 32, 32},
		{"off, a 26-core host runs on 24", "windows", 26, nil, 24, 24},
		{"a 3-core host reports 4 and pins nothing", "windows", 3, nil, 4, 0},
		{"a 1-core host reports 4 and pins nothing", "windows", 1, []Option{pin}, 4, 0},
		{"off, another navigator key keeps the drawn count and pins it", "windows", 16,
			[]Option{WithConfig(&config.Config{NavigatorDoNotTrack: "1"})}, 8, 8},
		{"a caller's lower count pins", "windows", 16, []Option{two}, 2, 2},
		{"a caller's count on macOS", "macos", 16, []Option{two}, 2, 0},
		{"a named AMD CPU never gets an Intel-only count", "windows", 10, []Option{pin, amd, windows(10)}, 8, 8},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Cleanup(SetHostCPUCount(func() int { return c.host }))
			plan, err := plannedFor(c.os, append([]Option{WithExecutablePath(exe), windows(8)}, c.opts...)...)
			if err != nil {
				t.Fatal(err)
			}
			if got := *plan.cfg.NavigatorHardwareConcurrency; got != c.count || plan.pinCores != c.pins {
				t.Errorf("hardwareConcurrency %d, pinned to %d cores; want %d, %d", got, plan.pinCores, c.count, c.pins)
			}
		})
	}
}

// #498: a CPU refused over the core count says where the count came from, as
// core_count_note does.
func TestTheCoreCountRefusalSaysWhatChangesTheCount(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostCPUCount(func() int { return 10 }))
	amd := []Option{WithExecutablePath(exe), WithOS("windows"), WithCPU(fingerprint.CPU{Manufacturer: "amd"})}
	ten := WithConfig(&config.Config{NavigatorHardwareConcurrency: config.Uint32(10)})
	// A source that draws no count leaves the host's, pinned launch or not.
	noCount := WithPreset(fingerprint.Preset{
		Navigator: fingerprint.PresetNavigator{
			UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:159.0) Gecko/20100101 Firefox/159.0",
			Platform:  "Win32"},
		Screen: fingerprint.PresetScreen{Width: 1920, Height: 1080},
	})
	for _, c := range []struct {
		os   string
		opts []Option
		want string
	}{
		{"windows", []Option{noCount, WithPinCPUCores(true)}, "WithPinCPUCores kept the count"},
		{"windows", nil, "Pass WithPinCPUCores(true)"},
		{"macos", nil, "This host cannot pin"},
		{"windows", []Option{ten}, "You set that count"},
	} {
		_, err := plannedFor(c.os, append(c.opts, amd...)...)
		if err == nil || !strings.Contains(err.Error(), "which only an Intel CPU reports. ") || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s host: error %v, want the refusal to say %q", c.os, err, c.want)
		}
	}
}

// cpu= is judged on the OS of the user agent the identity ends up with, as
// get_target_os, whatever platform its source names.
func TestACPUIsWrittenForTheUserAgentsOS(t *testing.T) {
	// Not the OS the gate pins (CAMOUFOX_TEST_OS, #345): the preset names its own.
	t.Cleanup(SetDefaultOS(""))
	exe := plannedBuild(t)
	t.Cleanup(SetHostCPUCount(func() int { return 16 }))
	const windowsUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:159.0) Gecko/20100101 Firefox/159.0"
	screen := fingerprint.PresetScreen{Width: 1920, Height: 1080}
	amd := WithCPU(fingerprint.CPU{Manufacturer: "amd"})
	for name, opts := range map[string][]Option{
		"a preset with no platform": {WithPreset(fingerprint.Preset{
			Navigator: fingerprint.PresetNavigator{UserAgent: windowsUA}, Screen: screen})},
		"a Mac preset under the caller's user agent": {
			WithPreset(fingerprint.Preset{Navigator: fingerprint.PresetNavigator{Platform: "MacIntel"}, Screen: screen}),
			WithConfig(&config.Config{NavigatorUserAgent: windowsUA})},
	} {
		plan, err := plannedFor("windows", append(opts, WithExecutablePath(exe), amd)...)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if got := plan.cfg.CPUManufacturer; got != "amd" {
			t.Errorf("%s: cpu:manufacturer %q, want amd", name, got)
		}
	}
}

// #659: a count or CPU in Config.Extra reaches the browser, so the launch reads
// it there too, as Python reads the whole config.
func TestPlanLaunchReadsTheExtraKeys(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostCPUCount(func() int { return 10 }))
	preset := func(cores int) Option {
		return WithPreset(fingerprint.Preset{
			Navigator: fingerprint.PresetNavigator{
				UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:159.0) Gecko/20100101 Firefox/159.0",
				Platform:  "Win32", HardwareConcurrency: cores},
			Screen: fingerprint.PresetScreen{Width: 1920, Height: 1080},
		})
	}
	extra := func(key string, v any) Option { return WithConfig(&config.Config{Extra: map[string]any{key: v}}) }
	// A source's own count would take the named field, which wins over Extra.
	for name, c := range map[string]struct {
		opts []Option
		pins int
	}{
		"a count":                         {[]Option{preset(0), extra("navigator.hardwareConcurrency", 2)}, 2},
		"a count with no fingerprint":     {[]Option{WithNoFingerprint(), extra("navigator.hardwareConcurrency", 2)}, 2},
		"a maker without the drawn count": {[]Option{preset(10), extra("cpu:manufacturer", "amd"), WithPinCPUCores(true)}, 8},
	} {
		plan, err := plannedFor("windows", append(c.opts, WithExecutablePath(exe))...)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if plan.pinCores != c.pins {
			t.Errorf("%s: pinned to %d cores, want %d", name, plan.pinCores, c.pins)
		}
	}
}

// #659 and #697: a pinned launch keeps the drawn count, so the host's 22 rules
// no Mac out on a host that can pin. The caller's own count is still judged.
func TestAPinnedLaunchDrawsAMacOnA22CoreHost(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostCPUCount(func() int { return 22 }))
	plan := func(hostOS string, seed uint64, opts ...Option) (*launchPlan, error) {
		return plannedFor(hostOS, append([]Option{WithExecutablePath(exe), WithHeadless(true), WithEnv("PATH=/usr/bin"),
			WithCanvasPlaceholder(true), WithCPU(fingerprint.CPU{Arch: "x86"}), WithOS("macos"),
			WithRand(rand.New(rand.NewPCG(seed, 679)))}, opts...)...)
	}
	pin := WithPinCPUCores(true)
	for seed := range uint64(5) {
		p, err := plan("windows", seed, pin)
		if err != nil {
			t.Errorf("seed %d, pinned: %v", seed, err)
			continue
		}
		n := p.cfg.NavigatorHardwareConcurrency
		if got := fingerprint.TargetOS(p.cfg.NavigatorUserAgent, "windows"); got != "macos" || n == nil || int(*n) > 22 {
			t.Errorf("seed %d, pinned: drew %q with %v cores", seed, got, n)
		} else if want := int(*n) % 22; p.pinCores != want {
			t.Errorf("seed %d, pinned: %d cores, pinned to %d", seed, *n, p.pinCores)
		}
	}
	extra := WithConfig(&config.Config{Extra: map[string]any{"navigator.hardwareConcurrency": 22}})
	for name, c := range map[string]struct {
		os   string
		opts []Option
		want string
	}{
		"off":                 {"windows", nil, "Pass WithPinCPUCores(true)"},
		"on, a macOS host":    {"macos", []Option{pin}, "This host cannot pin"},
		"on, the caller's 22": {"windows", []Option{pin, WithConfig(&config.Config{NavigatorHardwareConcurrency: config.Uint32(22)})}, "You set that count"},
		"on, 22 in Extra":     {"windows", []Option{pin, extra}, "You set that count"},
	} {
		if _, err := plan(c.os, 1, c.opts...); err == nil || !strings.Contains(err.Error(), "no Intel Mac reports 22 logical cores") ||
			!strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want one saying %q", name, err, c.want)
		}
	}
}
