package camoufox

import (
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
	for _, c := range []struct {
		os   string
		opts []Option
		want string
	}{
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
