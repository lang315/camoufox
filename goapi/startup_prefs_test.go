package camoufox

import (
	"encoding/json"
	"strings"
	"testing"
)

// #559: the prefs launchEnv returns for Browser.enable also reach the browser's
// environment, so camoufox.cfg applies them at startup.
func TestLaunchEnvCarriesTheLaunchPrefs(t *testing.T) {
	exe, _ := fakeBundle(t)
	// An env of its own, so a CAMOU_PREFS_N exported by the test runner cannot join in.
	lc := &launchConfig{executablePath: exe, env: []string{"A=1"}, firefoxUserPrefs: map[string]any{"caller.pref": "kept"}}
	cfg := generatedConfig(t, "windows")
	cfg.LocaleLanguage, cfg.LocaleScript, cfg.LocaleRegion = "fr", "", "FR"
	env, prefs, err := launchEnv(lc, cfg, nil, "windows")
	if err != nil {
		t.Fatal(err)
	}
	var raw strings.Builder
	for _, e := range env {
		if name, value, _ := strings.Cut(e, "="); strings.HasPrefix(name, "CAMOU_PREFS_") {
			raw.WriteString(value)
		}
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(raw.String()), &got); err != nil {
		t.Fatalf("CAMOU_PREFS is not JSON: %v", err)
	}
	if got["intl.locale.requested"] != "fr-FR" || got["caller.pref"] != "kept" || len(got) != len(prefs) {
		t.Fatalf("CAMOU_PREFS = %v, want the %d launch prefs", got, len(prefs))
	}
}
