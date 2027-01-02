package camoufox

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"regexp"
	"slices"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/juggler"
)

// Every macOS screen fpgen's model-2/2026 records for Firefox at a devicePixelRatio of 1.
var macAtOne = []string{"2560x1440", "1920x1080", "3440x1440", "3840x2160", "1280x800"}

var initScreen = regexp.MustCompile(`setScreenDimensions\((\d+), ?(\d+)\)`)

// #887: a launch with no real display renders at devicePixelRatio 1, so the identity
// it draws, and each of its contexts, claims a screen recorded at 1, unless the
// caller set another ratio. Twin of python/tests/test_unscaled_draw.py.
func TestALaunchWithNoRealDisplayClaimsAScreenRecordedAtOne(t *testing.T) {
	exe := plannedLinuxBuild(t)
	t.Cleanup(SetHostGPU("", ""))
	for name, c := range map[string]struct {
		opts              []Option
		headless, virtual bool
		scaled            bool
	}{
		"headless":        {[]Option{WithHeadless(true)}, true, false, false},
		"virtual display": {[]Option{WithHeadless(false), WithVirtualDisplay(":99")}, false, true, false},
		"caller's pref":   {[]Option{WithHeadless(true), WithFirefoxUserPref("layout.css.devPixelsPerPx", "2")}, true, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			var launches, contexts []string
			for i := range uint64(12) {
				// A small window, or a context claims the launch's screen because its own cannot hold it
				lc := newLaunchConfig(append([]Option{WithExecutablePath(exe), WithFirefoxVersion("159"), WithOS("macos"),
					WithWindow(1000, 700), WithRand(rand.New(rand.NewPCG(i, 1)))}, c.opts...)...)
				plan, err := planLaunch(context.Background(), lc, "linux", io.Discard)
				if err != nil {
					t.Fatal(err)
				}
				launches = append(launches, fmt.Sprintf("%dx%d", *plan.cfg.ScreenWidth, *plan.cfg.ScreenHeight))
				b := &Browser{info: juggler.BrowserGetInfoResult{Version: "Firefox/159.0"}}
				b.recordLaunch(plan, "linux", c.headless, c.virtual)
				b.contextHost = nil
				m := initScreen.FindStringSubmatch(planOf(t, b, WithContextOS("macos")).initScript)
				if m == nil {
					t.Fatal("the context's init script sets no screen")
				}
				contexts = append(contexts, m[1]+"x"+m[2])
			}
			for what, screens := range map[string][]string{"launches": launches, "contexts": contexts} {
				if beyond := slices.ContainsFunc(screens, func(s string) bool { return !slices.Contains(macAtOne, s) }); beyond != c.scaled {
					t.Errorf("%s claim %v; want a screen never recorded at 1 among them: %v", what, screens, c.scaled)
				}
			}
		})
	}
}
