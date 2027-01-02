package camoufox

import (
	"context"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #697: the launch claims the host's core count, and no Intel Mac GPU sits
// beside 22, so an x86 launch on such a host draws no Mac.
func TestAnX86LaunchOnA22CoreHostDrawsNoMac(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("", ""))
	t.Cleanup(SetDefaultOS(""))
	cores := 22
	t.Cleanup(SetHostCPUCount(func() int { return cores }))
	plan := func(seed uint64, oses []string, opts ...Option) (*launchPlan, error) {
		lc := &launchConfig{}
		for _, o := range append([]Option{WithExecutablePath(exe), WithHeadless(true), WithEnv("PATH=/usr/bin"),
			WithCanvasPlaceholder(true), WithCPU(fingerprint.CPU{Arch: "x86"}), WithOS(oses...),
			WithRand(rand.New(rand.NewPCG(seed, 679)))}, opts...) {
			o(lc)
		}
		return planLaunch(context.Background(), lc, "macos", io.Discard)
	}
	// Each seed draws a Mac on a 10-core host, in a scaled launch.
	for _, c := range []struct {
		oses  []string
		seeds []uint64
	}{{nil, []uint64{1, 14}}, {[]string{"macos", "linux"}, []uint64{10, 11}}} {
		for _, seed := range c.seeds {
			for _, cores = range []int{10, 22, 23} {
				p, err := plan(seed, c.oses, WithFirefoxUserPref("layout.css.devPixelsPerPx", "2"))
				if err != nil {
					t.Fatalf("os %v, seed %d, %d cores: %v", c.oses, seed, cores, err)
				}
				if got := fingerprint.TargetOS(p.cfg.NavigatorUserAgent, "macos"); (got == "macos") != (cores == 10) {
					t.Errorf("os %v, seed %d, %d cores: drew %s", c.oses, seed, cores, got)
				}
			}
		}
	}

	// A preset's OS is its own, so WithOS draws no Mac here to refuse.
	cores = 22
	preset := fingerprint.Preset{Navigator: fingerprint.PresetNavigator{
		UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:135.0) Gecko/20100101 Firefox/135.0",
		Platform:  "Win32", HardwareConcurrency: 8,
	}}
	if p, err := plan(1, []string{"macos"}, WithPreset(preset)); err != nil || fingerprint.TargetOS(p.cfg.NavigatorUserAgent, "macos") != "windows" {
		t.Errorf("a Windows preset WithOS(macos): %v", err)
	}

	wantRefusal := func(err error, parts ...string) {
		t.Helper()
		if err == nil || slices.ContainsFunc(parts, func(p string) bool { return !strings.Contains(err.Error(), p) }) {
			t.Errorf("error %v, want one naming %q", err, parts)
		}
	}
	callerCores := func(n uint32) Option { return WithConfig(&config.Config{NavigatorHardwareConcurrency: &n}) }
	cores = 23
	_, err := plan(1, []string{"macos"})
	wantRefusal(err, "22 logical cores", "this host")
	// A count the caller set is the one judged.
	cores = 22
	if p, err := plan(1, []string{"macos"}, callerCores(8)); err != nil || *p.cfg.NavigatorHardwareConcurrency != 8 {
		t.Errorf("caller's 8 cores on a 22-core host: %v", err)
	}
	cores = 10
	_, err = plan(1, []string{"macos"}, callerCores(22))
	wantRefusal(err, "22 logical cores", "You set")
	// Another navigator key keeps the drawn count, so the host's is not claimed.
	cores = 22
	if _, err := plan(1, []string{"macos"}, WithConfig(&config.Config{NavigatorLanguage: "en-US"})); err != nil {
		t.Errorf("with navigator.language set: %v", err)
	}
}
