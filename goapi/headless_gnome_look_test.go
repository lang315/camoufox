package camoufox

import (
	"maps"
	"testing"
)

// #883: a Linux identity on a launch with no real desktop (headless, or a virtual
// display) reads Ubuntu GNOME's look; a headful launch keeps the host's theme, and
// another OS's claim gets none of it. The colours are spot values from stock Firefox
// 159 in a GNOME session; launcher-constants.json names the run.
func TestGnomeLookFollowsTheClaimAndTheDisplay(t *testing.T) {
	spot := map[string]any{
		"ui.accentcolor":                           "rgb(233, 84, 32)",
		"ui.-moz_menuhover":                        "rgb(221, 221, 221)",
		"ui.-moz-dialog.dark":                      "rgb(44, 44, 44)",
		"ui.dragThresholdX":                        float64(8),
		"ui.scrollToClick":                         float64(1),
		"ui.scrollbarFadeBeginDelay":               float64(1000),
		"widget.non-native-theme.use-theme-accent": true,
	}
	modes := map[string]launchConfig{
		"headless": {headless: true},
		"virtual":  {virtualDisplay: ":99"},
		"headful":  {},
	}
	for _, os := range []string{"linux", "windows", "macos"} {
		cfg := generatedConfig(t, os)
		for mode, lc := range modes {
			for _, host := range []string{"linux", "windows"} {
				prefs := launchPrefs(&lc, cfg, host)
				applies := os == "linux" && mode != "headful"
				for k, v := range spot {
					// By value: a Windows claim sets ui.scrollToClick itself, to 0.
					if (prefs[k] == v) != applies {
						t.Errorf("%s claim, %s, %s host: %s = %v", os, mode, host, k, prefs[k])
					}
				}
			}
		}
	}
	lc := &launchConfig{headless: true, firefoxUserPrefs: map[string]any{"ui.accentcolor": "#000000"}}
	if got := launchPrefs(lc, generatedConfig(t, "linux"), "linux")["ui.accentcolor"]; got != "#000000" {
		t.Errorf("a caller's pref was replaced: %v", got)
	}
}

// #898: a Windows identity on a Linux host without a desktop reads Windows' look,
// Windows 10's where its fonts present Windows 10. A Windows host reads its own.
func TestWindowsLookFollowsTheHostAndTheDisplay(t *testing.T) {
	windows11 := map[string]any{
		"ui.highlight":           "rgb(0, 120, 212)",
		"ui.selecteditem":        "rgb(0, 120, 212)",
		"ui.-moz_menuhover":      "rgba(0, 0, 0, 0.118)",
		"ui.-moz_menuhover.dark": "rgba(255, 255, 255, 0.118)",
		"ui.-moz-dialog.dark":    "rgb(35, 34, 43)",
		// NS_SAME_AS_FOREGROUND_COLOR, which a page reads as currentcolor.
		"ui.highlighttext.dark":                    "rgba(2, 0, 0, 0)",
		"ui.dragThresholdX":                        float64(3),
		"ui.dragThresholdY":                        float64(3),
		"ui.scrollbarFadeBeginDelay":               float64(2500),
		"widget.non-native-theme.use-theme-accent": false,
	}
	windows10 := maps.Clone(windows11)
	windows10["ui.highlight"] = "rgb(0, 120, 215)"
	windows10["ui.selecteditem"] = "rgb(0, 120, 215)"
	windows10["ui.-moz_menuhover"] = "rgb(224, 224, 230)"
	windows10["ui.-moz_menuhover.dark"] = "rgb(82, 82, 94)"
	versions := []struct {
		fonts []string
		look  map[string]any
	}{
		// Segoe Fluent Icons is one of windows11MarkerFonts.
		{[]string{"Arial", "Segoe Fluent Icons"}, windows11},
		{[]string{"Arial"}, windows10},
	}
	modes := map[string]launchConfig{
		"headless": {headless: true},
		"virtual":  {virtualDisplay: ":99"},
		"headful":  {},
	}
	cfg := generatedConfig(t, "windows")
	for _, v := range versions {
		cfg.Fonts = v.fonts
		for mode, lc := range modes {
			for _, host := range []string{"linux", "windows"} {
				prefs := launchPrefs(&lc, cfg, host)
				applies := host == "linux" && mode != "headful"
				for k, want := range v.look {
					got, set := prefs[k]
					if set != applies || (applies && got != want) {
						t.Errorf("%v, %s, %s host: %s = %v", v.fonts, mode, host, k, got)
					}
				}
			}
		}
	}
	lc := &launchConfig{headless: true, firefoxUserPrefs: map[string]any{"ui.highlight": "#000000"}}
	if got := launchPrefs(lc, cfg, "linux")["ui.highlight"]; got != "#000000" {
		t.Errorf("a caller's pref was replaced: %v", got)
	}
}
