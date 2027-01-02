package camoufox

import (
	"context"
	"io"
	"math/rand/v2"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #679: an x86 launch that draws macOS among several OSes gets an Intel Mac's
// screen and cores. Each seed's first draw is a Mac behind an Apple Silicon
// panel, which no recorded Intel Mac GPU fits. At a ratio of 1 no Mac has such a
// panel (#887), so the launch is a scaled one.
func TestAnX86MacDrawnAmongSeveralOSesIsAnIntelMac(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("", ""))
	// The gate pins an OS (CAMOUFOX_TEST_OS, #345); this launch names several.
	t.Cleanup(SetDefaultOS(""))
	t.Cleanup(SetHostCPUCount(func() int { return 10 }))
	for _, c := range []struct {
		oses  []string
		seeds []uint64
	}{{nil, []uint64{1, 14}}, {[]string{"macos", "linux"}, []uint64{10, 11}}} {
		for _, seed := range c.seeds {
			lc := &launchConfig{}
			for _, o := range []Option{WithExecutablePath(exe), WithHeadless(true), WithEnv("PATH=/usr/bin"), WithCanvasPlaceholder(true),
				WithCPU(fingerprint.CPU{Arch: "x86"}), WithFirefoxUserPref("layout.css.devPixelsPerPx", "2"), WithOS(c.oses...), WithRand(rand.New(rand.NewPCG(seed, 679)))} {
				o(lc)
			}
			plan, err := planLaunch(context.Background(), lc, "macos", io.Discard)
			if err != nil {
				t.Fatalf("os %v, seed %d: %v", c.oses, seed, err)
			}
			if got := fingerprint.TargetOS(plan.cfg.NavigatorUserAgent, "macos"); got != "macos" {
				t.Fatalf("os %v, seed %d drew %s, not the Mac this case is about", c.oses, seed, got)
			}
			violations, err := fingerprint.ValidateCoherence(plan.cfg, "macos")
			if err != nil || len(violations) != 0 {
				t.Errorf("os %v, seed %d: %v %v", c.oses, seed, violations, err)
			}
		}
	}
}
