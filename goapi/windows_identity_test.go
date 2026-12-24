package camoufox

import (
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// #552: utils.py gives a Windows identity on another host what stock Windows
// Firefox answers: the CRT's Math, Windows' keyboard, the behaviour prefs of
// launcher-constants.json and Windows' scrollbars. A caller's value is kept, and
// nothing is set on a Windows host or for another identity.
func TestWindowsIdentityOnAnotherHost(t *testing.T) {
	behaviour := fingerprint.WindowsBehaviourPrefs()
	if len(behaviour) == 0 {
		t.Fatal("launcher-constants.json has no windowsBehaviourPrefs")
	}
	for _, c := range []struct{ osDir, host string }{{"windows", "linux"}, {"windows", "macos"}} {
		prefs := map[string]any{"general.autoScroll": "caller"}
		setWindowsIdentity(prefs, c.osDir, c.host)
		if prefs["javascript.options.use_ucrt_math"] != true || prefs["widget.non-native-theme.scrollbar.style"] != 4 {
			t.Errorf("%s on %s: ucrt %v, scrollbar %v; want true, 4", c.osDir, c.host, prefs["javascript.options.use_ucrt_math"], prefs["widget.non-native-theme.scrollbar.style"])
		}
		for k, v := range behaviour {
			want := v
			if k == "general.autoScroll" {
				want = "caller"
			}
			if prefs[k] != want {
				t.Errorf("%s on %s: %s = %v, want %v", c.osDir, c.host, k, prefs[k], want)
			}
		}
		cfg := &config.Config{}
		setWindowsKeyboard(cfg, c.osDir, c.host)
		if cfg.InputWindowsKeyboard == nil || !*cfg.InputWindowsKeyboard {
			t.Errorf("%s on %s: input:windowsKeyboard not set", c.osDir, c.host)
		}
	}
	for _, c := range []struct{ osDir, host string }{{"windows", "windows"}, {"macos", "linux"}, {"linux", "macos"}} {
		prefs := map[string]any{}
		setWindowsIdentity(prefs, c.osDir, c.host)
		cfg := &config.Config{}
		setWindowsKeyboard(cfg, c.osDir, c.host)
		if len(prefs) != 0 || cfg.InputWindowsKeyboard != nil {
			t.Errorf("%s on %s: set %v, keyboard %v; want nothing", c.osDir, c.host, prefs, cfg.InputWindowsKeyboard)
		}
	}
	off := &config.Config{InputWindowsKeyboard: config.Bool(false)}
	setWindowsKeyboard(off, "windows", "linux")
	if *off.InputWindowsKeyboard {
		t.Error("a caller's input:windowsKeyboard=false was replaced")
	}
}

// Windows 11 draws overlay scrollbars, style 5; Windows 10 classic ones, style 4.
func TestWindowsScrollbarFollowsOverlay(t *testing.T) {
	for overlay, want := range map[any]int{1: 5, true: 5, float64(1): 5, 0: 4, float64(0): 4, false: 4} {
		prefs := map[string]any{"ui.useOverlayScrollbars": overlay}
		setWindowsIdentity(prefs, "windows", "linux")
		if prefs["widget.non-native-theme.scrollbar.style"] != want {
			t.Errorf("overlay %#v: style %v, want %d", overlay, prefs["widget.non-native-theme.scrollbar.style"], want)
		}
	}
	prefs := map[string]any{"widget.non-native-theme.scrollbar.style": 1}
	setWindowsIdentity(prefs, "windows", "linux")
	if prefs["widget.non-native-theme.scrollbar.style"] != 1 {
		t.Error("a caller's scrollbar style was replaced")
	}
}

// launchPrefs calls setWindowsIdentity, which acts only off a Windows host.
func TestLaunchPrefsCarryTheWindowsIdentity(t *testing.T) {
	prefs := launchPrefs(&launchConfig{}, generatedConfig(t, "windows"), config.HostOS())
	want := any(true)
	if config.HostOS() == "windows" {
		want = nil
	}
	if prefs["javascript.options.use_ucrt_math"] != want {
		t.Errorf("use_ucrt_math = %v on a %s host, want %v", prefs["javascript.options.use_ucrt_math"], config.HostOS(), want)
	}
}

// Another OS's identity on a Windows host lost it before #345.
func TestEveryLaunchKeepsFirefoxSiteIsolation(t *testing.T) {
	for _, osDir := range []string{"windows", "macos", "linux"} {
		for _, host := range []string{"windows", "macos", "linux"} {
			prefs := launchPrefs(&launchConfig{}, generatedConfig(t, osDir), host)
			if got, set := prefs["fission.webContentIsolationStrategy"]; set {
				t.Errorf("%s on %s sets it to %v", osDir, host, got)
			}
		}
	}
}
