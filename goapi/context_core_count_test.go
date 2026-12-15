package camoufox

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// contextCounts are the counts the pages of draws contexts of b get.
func contextCounts(t *testing.T, b *Browser, draws uint64, opts ...ContextOption) []int {
	t.Helper()
	var seen []int
	for i := range draws {
		contextRand = func() *rand.Rand { return rand.New(rand.NewPCG(i, 717)) }
		_, rest, _ := strings.Cut(planOf(t, b, opts...).initScript, "w.setNavigatorHardwareConcurrency(")
		arg, _, _ := strings.Cut(rest, ")")
		n, err := strconv.Atoi(arg)
		if err != nil {
			t.Fatalf("draw %d sets no core count: %v", i, err)
		}
		seen = append(seen, n)
	}
	slices.Sort(seen)
	return slices.Compact(seen)
}

// #717: a context claims the core count its browser's launch reports, as
// python/tests/test_context_core_count.py does for pythonlib.
func TestAContextClaimsItsLaunchsCoreCount(t *testing.T) {
	seedContexts(t)
	for _, os := range []string{"windows", "linux", "macos"} {
		b := cpuBrowser("")
		b.launchCores = 12
		if got := contextCounts(t, b, 20, WithContextOS(os)); !slices.Equal(got, []int{12}) {
			t.Errorf("%s contexts of a 12-core launch claim %v", os, got)
		}
	}
	// A browser with no record of its launch keeps the drawn counts.
	if got := contextCounts(t, cpuBrowser(""), 60, WithContextOS("windows")); len(got) < 2 {
		t.Errorf("a browser with no launch record: %v", got)
	}
}

// A context whose machine does not have that count takes the next lower one it
// has, and Apple Silicon stays at 8 below it.
func TestAContextTakesTheCountItsMachineHas(t *testing.T) {
	seedContexts(t)
	apple := fingerprint.Preset{}
	apple.Navigator.Platform, apple.Navigator.HardwareConcurrency = "MacIntel", 24
	apple.Screen.Width, apple.Screen.Height = 1920, 1080
	apple.WebGL.UnmaskedVendor, apple.WebGL.UnmaskedRenderer = "Apple", "Apple M1, or similar"
	intel := apple
	intel.WebGL.UnmaskedVendor, intel.WebGL.UnmaskedRenderer = "Intel Inc.", "Intel(R) HD Graphics 400, or similar"
	apu := apple
	apu.Navigator.Platform = "Win32"
	apu.WebGL.UnmaskedVendor = "Google Inc. (AMD)"
	apu.WebGL.UnmaskedRenderer = "ANGLE (AMD, Radeon HD 3200 Graphics Direct3D11 vs_5_0 ps_5_0), or similar"
	mac, preset := WithContextOS("macos"), WithContextPreset
	for _, c := range []struct {
		arch   string
		launch uint32
		opt    ContextOption
		want   int
	}{
		{"arm", 22, mac, 20},
		{"x86", 22, mac, 20},
		{"arm", 4, mac, 8},
		{"x86", 4, mac, 4},
		{"arm", 12, preset(apple), 12},
		{"arm", 22, preset(apple), 20},
		{"arm", 6, preset(apple), 8},
		{"x86", 22, preset(intel), 16},
		// An AMD iGPU beside a count only Intel reports: the next count machines ship with.
		{"x86", 18, preset(apu), 16},
		{"x86", 22, preset(apu), 20},
	} {
		b := cpuBrowser(c.arch)
		b.launchCores = c.launch
		if got := contextCounts(t, b, 20, c.opt); !slices.Equal(got, []int{c.want}) {
			t.Errorf("%s browser, %d-core launch: contexts claim %v, want %d", c.arch, c.launch, got, c.want)
		}
	}
}
