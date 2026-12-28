package camoufox

import (
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #882: a context's window, the viewport plus its frame, fits the available screen.
func TestContextViewFitsTheAvailableScreen(t *testing.T) {
	for _, targetOS := range []string{"windows", "macos", "linux"} {
		for _, frame := range [][2]uint32{{}, {16, 93}, {0, 85}} {
			lw := &launchWindow{outer: [2]uint32{1920, 1080}, screen: [2]uint32{1920, 1080}, frame: frame}
			want := frame
			if frame == [2]uint32{} {
				want = [2]uint32{52, 137}
			}
			vp, screen := contextView([2]uint32{1920, 1080}, lw, targetOS)
			avail := screen[1] - fingerprint.TaskbarHeight(targetOS)
			if vp[0]+want[0] > screen[0] || vp[1]+want[1] > avail {
				t.Errorf("%s frame %v: viewport %v on %dx%d", targetOS, want, vp, screen[0], avail)
			}
		}
	}
}

func TestLaunchWindowRecordsItsFrame(t *testing.T) {
	for _, c := range []struct {
		platform          string
		headless, virtual bool
		host              string
		innerHeight       uint32
		want              [2]uint32
	}{
		{"Win32", true, false, "linux", 0, [2]uint32{16, 93}},
		{"MacIntel", true, false, "windows", 0, [2]uint32{0, 85}},
		{"Linux x86_64", true, false, "linux", 0, [2]uint32{0, 85}},
		{"Linux x86_64", true, false, "linux", 700, [2]uint32{52, 137}},
		{"Win32", false, true, "linux", 0, [2]uint32{0, 85}},
		{"Win32", false, false, "windows", 0, [2]uint32{16, 81}},
		{"Linux x86_64", false, false, "windows", 0, [2]uint32{16, 93}},
		{"Win32", false, false, "linux", 0, [2]uint32{52, 137}},
		{"MacIntel", false, false, "macos", 0, [2]uint32{52, 137}},
	} {
		cfg := &config.Config{
			NavigatorPlatform: c.platform,
			WindowOuterWidth:  config.Uint32(1920), WindowOuterHeight: config.Uint32(1080),
			ScreenWidth: config.Uint32(1920), ScreenHeight: config.Uint32(1080),
		}
		if c.innerHeight > 0 {
			cfg.WindowInnerHeight = config.Uint32(c.innerHeight)
		}
		if got := newLaunchWindow(cfg, c.host, c.headless, c.virtual).frame; got != c.want {
			t.Errorf("%s headless=%v virtual=%v on %s: frame %v, want %v", c.platform, c.headless, c.virtual, c.host, got, c.want)
		}
	}
}
