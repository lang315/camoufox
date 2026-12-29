package camoufox

import "testing"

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
