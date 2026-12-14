package camoufox

import (
	"math/rand/v2"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #707, #710: a drawn identity claims a core count its machine has, as
// python/tests/test_core_count_of_the_machine.py does for pythonlib.
func TestADrawnIdentityClaimsACountItsMachineHas(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("", ""))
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
		// The seed draws more than 22 cores, which failed with "No recorded mac GPU fits".
		{"a pinned x86 Mac", 22, 251, []Option{x86, pin}, 20},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := plan(t, c.host, c.seed, c.opts...)
			n := p.cfg.NavigatorHardwareConcurrency
			if got := uaOSDir(p.cfg.NavigatorUserAgent, "windows"); got != "macos" || orZeroU(n) != c.count || p.pinCores != int(c.count) {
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
