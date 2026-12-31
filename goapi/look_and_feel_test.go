package camoufox

import (
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// #552: utils.py pins the look-and-feel to the claimed OS, so headless, headed and
// stock agree: overlay scrollbars everywhere but a Windows 10 font draw (Windows 11
// fonts with classic scrollbars is a pair no machine produces), and the wheel's
// doubled lines everywhere but macOS. A caller's value is kept.
func TestLookAndFeelFollowsTheClaimedOS(t *testing.T) {
	for _, c := range []struct {
		name    string
		osDir   string
		fonts   []string
		overlay int
		wheel   bool
	}{
		{"windows 11 draw", "windows", []string{"Arial", "Segoe UI Variable"}, 1, true},
		{"windows 10 draw", "windows", []string{"Arial", "Segoe UI"}, 0, true},
		{"windows, no fonts", "windows", nil, 1, true},
		{"macos", "macos", []string{"Helvetica"}, 1, false},
		{"linux", "linux", nil, 1, true},
	} {
		prefs := map[string]any{}
		setLookAndFeel(prefs, c.osDir, c.fonts)
		if prefs["ui.useOverlayScrollbars"] != c.overlay || prefs["mousewheel.system_scroll_override.enabled"] != c.wheel {
			t.Errorf("%s: overlay %v, wheel %v; want %d, %v", c.name, prefs["ui.useOverlayScrollbars"], prefs["mousewheel.system_scroll_override.enabled"], c.overlay, c.wheel)
		}
	}
	prefs := map[string]any{"ui.useOverlayScrollbars": "caller", "mousewheel.system_scroll_override.enabled": "caller"}
	setLookAndFeel(prefs, "windows", nil)
	if prefs["ui.useOverlayScrollbars"] != "caller" || prefs["mousewheel.system_scroll_override.enabled"] != "caller" {
		t.Errorf("a caller's prefs were replaced: %v", prefs)
	}
}

// Only macOS's build has -moz-osx-font-smoothing, so the pref is set both ways on
// every host, and a caller's value is kept (#884).
func TestLaunchPrefsSetTheFontSmoothingPropertyByClaimedOS(t *testing.T) {
	const pref = "layout.css.osx-font-smoothing.enabled"
	for _, osDir := range []string{"windows", "macos", "linux"} {
		for _, host := range []string{"windows", "macos", "linux"} {
			got := launchPrefs(&launchConfig{}, generatedConfig(t, osDir), host)[pref]
			if got != (osDir == "macos") {
				t.Errorf("%s on %s: %s = %v", osDir, host, pref, got)
			}
		}
	}
	prefs := map[string]any{pref: "caller"}
	setLookAndFeel(prefs, "macos", nil)
	if prefs[pref] != "caller" {
		t.Errorf("a caller's pref was replaced: %v", prefs[pref])
	}
}

// all.js sets these by build platform, so they are set for every claim on every
// host, and a caller's value is kept (#899).
func TestLaunchPrefsSetTheDefaultFontSizesByClaimedOS(t *testing.T) {
	for osDir, want := range map[string]struct{ monospace, thMinimum float64 }{
		"windows": {13, 10}, "macos": {13, 10}, "linux": {12, 13},
	} {
		for _, host := range []string{"windows", "macos", "linux"} {
			got := launchPrefs(&launchConfig{}, generatedConfig(t, osDir), host)
			for _, lang := range []string{"x-western", "x-cyrillic", "x-unicode", "el", "ar", "he"} {
				if v := got["font.size.monospace."+lang]; v != want.monospace {
					t.Errorf("%s on %s: monospace %s = %v", osDir, host, lang, v)
				}
			}
			if v := got["font.minimum-size.th"]; v != want.thMinimum {
				t.Errorf("%s on %s: th minimum = %v", osDir, host, v)
			}
		}
	}
	const pref = "font.size.monospace.x-western"
	prefs := map[string]any{pref: "caller"}
	setLookAndFeel(prefs, "windows", nil)
	if prefs[pref] != "caller" {
		t.Errorf("a caller's pref was replaced: %v", prefs[pref])
	}
}

// launchPrefs sets the look-and-feel before the Windows identity reads the
// overlay pref, so a Windows 10 draw gets classic scrollbars (style 4) and a
// Windows 11 one overlay scrollbars (style 5) on another host.
func TestLaunchPrefsPairTheScrollbarsWithTheFontDraw(t *testing.T) {
	for fonts, style := range map[string]any{"Segoe UI Variable": 5, "Segoe UI": 4} {
		if config.HostOS() == "windows" {
			style = nil // a Windows host draws its own scrollbars
		}
		cfg := generatedConfig(t, "windows")
		cfg.Fonts = []string{"Arial", fonts}
		prefs := launchPrefs(&launchConfig{}, cfg, config.HostOS())
		if prefs["widget.non-native-theme.scrollbar.style"] != style {
			t.Errorf("fonts %v: scrollbar style %v, want %v", cfg.Fonts, prefs["widget.non-native-theme.scrollbar.style"], style)
		}
	}
}
