package camoufox

import (
	"bytes"
	"context"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #707, #710: a drawn identity claims a core count its machine has, as
// python/tests/test_core_count_of_the_machine.py does for pythonlib.
func TestADrawnIdentityClaimsACountItsMachineHas(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("", ""))
	// The x86 Mac names no OS, which CAMOUFOX_TEST_OS would pin (#704).
	t.Cleanup(SetDefaultOS(""))
	host := 0
	t.Cleanup(SetHostCPUCount(func() int { return host }))
	plan := func(t *testing.T, cores int, seed uint64, opts ...Option) *launchPlan {
		t.Helper()
		host = cores
		p, err := plannedFor("windows", append([]Option{WithExecutablePath(exe), WithHeadless(true), WithEnv("PATH=/usr/bin"),
			WithCanvasPlaceholder(true), WithRand(rand.New(rand.NewPCG(seed, 707)))}, opts...)...)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	arm, x86 := WithCPU(fingerprint.CPU{Arch: "arm"}), WithCPU(fingerprint.CPU{Arch: "x86"})
	mac, pin := WithOS("macos"), WithPinCPUCores(true)
	for _, c := range []struct {
		name  string
		host  int
		seed  uint64
		opts  []Option
		count uint32
	}{
		{"an Apple Silicon Mac on 18 cores", 18, 0, []Option{mac, arm}, 16},
		{"an Apple Silicon Mac on 22 cores", 22, 0, []Option{mac, arm}, 20},
		// The seed draws more than 22 cores, which was capped to 22 and then raised to 24.
		{"a pinned Apple Silicon Mac", 22, 187, []Option{mac, arm, pin}, 20},
		// In a scaled launch the seed draws more than 22 cores, which failed with "No recorded mac GPU fits".
		{"a pinned x86 Mac", 22, 251, []Option{x86, pin, WithFirefoxUserPref("layout.css.devPixelsPerPx", "2")}, 20},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := plan(t, c.host, c.seed, c.opts...)
			n := p.cfg.NavigatorHardwareConcurrency
			if got := fingerprint.TargetOS(p.cfg.NavigatorUserAgent, "windows"); got != "macos" || orZeroU(n) != c.count || p.pinCores != int(c.count) {
				t.Errorf("%s with %v cores, pinned to %d; want macos, %d", got, orZeroU(n), p.pinCores, c.count)
			}
		})
	}
	for _, cores := range []int{10, 14, 18, 22, 28} {
		p := plan(t, cores, 0, WithOS("linux"), arm)
		if p.cfg.CPUArch != "arm" || p.cfg.CPUManufacturer != "" || int(*p.cfg.NavigatorHardwareConcurrency) != cores {
			t.Errorf("ARM Linux on %d cores: %q %q CPU, %d cores", cores, p.cfg.CPUManufacturer, p.cfg.CPUArch, *p.cfg.NavigatorHardwareConcurrency)
		}
	}
}

// A count the caller set, beside a CPU the caller asked for: an ARM one stays ARM,
// and an x86 one is judged as before.
func TestACallersIntelOnlyCountKeepsItsCPU(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("", ""))
	t.Cleanup(SetHostCPUCount(func() int { return 8 }))
	plan := func(opts ...Option) (*launchPlan, string, error) {
		var warned bytes.Buffer
		p, err := planLaunch(context.Background(), newLaunchConfig(append([]Option{WithExecutablePath(exe), WithHeadless(true),
			WithEnv("PATH=/usr/bin"), WithCanvasPlaceholder(true), WithOS("linux"),
			WithRand(rand.New(rand.NewPCG(0, 707)))}, opts...)...), "windows", &warned)
		return p, warned.String(), err
	}
	for _, cores := range []uint32{14, 22} {
		count := WithConfig(&config.Config{NavigatorHardwareConcurrency: &cores})
		for _, c := range []struct {
			name, arch, maker, warning string
			opts                       []Option
		}{
			{"cpu arm", "arm", "", "", []Option{WithCPU(fingerprint.CPU{Arch: "arm"}), count}},
			{"config cpu:arch arm", "arm", "", "",
				[]Option{WithConfig(&config.Config{NavigatorHardwareConcurrency: &cores, CPUArch: "arm"})}},
			{"cpu x86", "x86", "intel", "", []Option{WithCPU(fingerprint.CPU{Arch: "x86"}), count}},
			{"config cpu:manufacturer amd", "x86", "amd", "only an Intel CPU reports",
				[]Option{WithConfig(&config.Config{NavigatorHardwareConcurrency: &cores, CPUManufacturer: "amd"})}},
		} {
			p, warned, err := plan(c.opts...)
			if err != nil {
				t.Fatalf("%s, %d cores: %v", c.name, cores, err)
			}
			if p.cfg.CPUArch != c.arch || p.cfg.CPUManufacturer != c.maker || orZeroU(p.cfg.NavigatorHardwareConcurrency) != cores {
				t.Errorf("%s, %d cores: %q %q CPU", c.name, cores, p.cfg.CPUManufacturer, p.cfg.CPUArch)
			}
			if said := strings.Contains(warned, "config sets cpu:"); said != (c.warning != "") || !strings.Contains(warned, c.warning) {
				t.Errorf("%s, %d cores: warned %q", c.name, cores, warned)
			}
		}
		if _, _, err := plan(WithCPU(fingerprint.CPU{Manufacturer: "amd"}), count); err == nil || !strings.Contains(err.Error(), "only an Intel CPU reports") {
			t.Errorf("cpu amd, %d cores: %v", cores, err)
		}
	}
}
