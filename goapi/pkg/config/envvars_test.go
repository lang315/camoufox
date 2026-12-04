package config

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestEnvVarsChunking(t *testing.T) {
	c := &Config{
		NavigatorUserAgent: "Mozilla/5.0 (X11; Linux x86_64; rv:134.0) Gecko/20100101 Firefox/134.0",
		ScreenWidth:        Uint32(1920),
		ScreenHeight:       Uint32(1080),
		CanvasSeed:         Uint32(42),
	}
	vars, err := c.EnvVars("linux")
	if err != nil {
		t.Fatal(err)
	}
	if len(vars) != 1 {
		t.Fatalf("expected 1 chunk for small config, got %d", len(vars))
	}
	if !strings.HasPrefix(vars[0], "CAMOU_CONFIG_1=") {
		t.Fatalf("bad prefix: %q", vars[0])
	}
	payload := strings.TrimPrefix(vars[0], "CAMOU_CONFIG_1=")
	var got map[string]any
	if err := json.Unmarshal([]byte(payload), &got); err != nil {
		t.Fatalf("payload not JSON: %v (payload=%q)", err, payload)
	}
	if got["navigator.userAgent"] != c.NavigatorUserAgent {
		t.Fatalf("UA mismatch: %v", got["navigator.userAgent"])
	}
	if got["screen.width"].(float64) != 1920 {
		t.Fatalf("width mismatch: %v", got["screen.width"])
	}
	if got["canvas:seed"].(float64) != 42 {
		t.Fatalf("canvas seed mismatch: %v", got["canvas:seed"])
	}
}

func TestEnvVarsCanvasNoiseKeys(t *testing.T) {
	c := &Config{
		CanvasSeed:          Uint32(7),
		CanvasNoiseDensity:  Float64(0.0005),
		CanvasNoiseStrength: Uint32(1),
	}
	vars, err := c.EnvVars("linux")
	if err != nil {
		t.Fatal(err)
	}
	payload := strings.TrimPrefix(strings.Join(vars, ""), "CAMOU_CONFIG_1=")
	for _, k := range []string{`"canvas:seed":7`, `"canvas:noiseDensity":0.0005`, `"canvas:noiseStrength":1`} {
		if !strings.Contains(payload, k) {
			t.Fatalf("missing %s in %s", k, payload)
		}
	}
}

func TestEnvVarsWebRTCLocalIP(t *testing.T) {
	c := &Config{
		WebRTCIPv4:      "203.0.113.1",
		WebRTCLocalIPv4: "10.0.0.42",
		WebRTCLocalIPv6: "fd00::42",
	}
	vars, err := c.EnvVars("linux")
	if err != nil {
		t.Fatal(err)
	}
	payload := strings.TrimPrefix(strings.Join(vars, ""), "CAMOU_CONFIG_1=")
	for _, k := range []string{`"webrtc:ipv4":"203.0.113.1"`, `"webrtc:localipv4":"10.0.0.42"`, `"webrtc:localipv6":"fd00::42"`} {
		if !strings.Contains(payload, k) {
			t.Fatalf("missing %s in %s", k, payload)
		}
	}
}

func TestEnvVarsExtraMerge(t *testing.T) {
	c := &Config{
		NavigatorPlatform: "Win32",
		Extra: map[string]any{
			"custom:experimental": true,
		},
	}
	vars, err := c.EnvVars("linux")
	if err != nil {
		t.Fatal(err)
	}
	payload := strings.TrimPrefix(strings.Join(vars, ""), "CAMOU_CONFIG_1=")
	if !strings.Contains(payload, `"custom:experimental":true`) {
		t.Fatalf("extra key missing in payload: %s", payload)
	}
	if !strings.Contains(payload, `"navigator.platform":"Win32"`) {
		t.Fatalf("named key missing in payload: %s", payload)
	}
}

func TestEnvVarsWindowsChunking(t *testing.T) {
	// Build a payload larger than the Windows 2047-byte cap.
	big := strings.Repeat("x", 5000)
	c := &Config{NavigatorUserAgent: big}
	vars, err := c.EnvVars("windows")
	if err != nil {
		t.Fatal(err)
	}
	if len(vars) < 2 {
		t.Fatalf("expected multiple chunks for large payload on windows, got %d", len(vars))
	}
	for i, v := range vars {
		expectedPrefix := "CAMOU_CONFIG_" + itoa(i+1) + "="
		if !strings.HasPrefix(v, expectedPrefix) {
			t.Fatalf("chunk %d has bad prefix: %q", i, v[:32])
		}
		body := strings.TrimPrefix(v, expectedPrefix)
		if len(body) > chunkSizeWindows {
			t.Fatalf("chunk %d exceeds windows budget: len=%d", i, len(body))
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// #559: browser/settings/camoufox.cfg joins CAMOU_PREFS_1..N and applies them at
// startup. On Windows its getenv() reads through the ANSI code page, so the JSON
// must be ASCII, as utils.get_pref_env_vars writes it.
func TestPrefsEnvVarsChunkASCIIJSON(t *testing.T) {
	prefs := map[string]any{"intl.locale.requested": "fr-FR", "a.string": "Zoë 😀", "an.int": 50, "a.bool": false}
	for i := range 300 {
		prefs[fmt.Sprintf("pad.%03d", i)] = "padding"
	}
	vars, err := PrefsEnvVars(prefs, "windows")
	if err != nil {
		t.Fatal(err)
	}
	if len(vars) < 2 {
		t.Fatalf("want several chunks on Windows, got %d", len(vars))
	}
	var raw strings.Builder
	for i, v := range vars {
		name, value, _ := strings.Cut(v, "=")
		if name != fmt.Sprintf("CAMOU_PREFS_%d", i+1) {
			t.Fatalf("chunk %d named %s", i, name)
		}
		if len(value) > chunkSizeWindows {
			t.Fatalf("%s is %d bytes", name, len(value))
		}
		for _, r := range value {
			if r > 127 {
				t.Fatalf("%s holds non-ASCII %q", name, r)
			}
		}
		raw.WriteString(value)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(raw.String()), &got); err != nil {
		t.Fatal(err)
	}
	if got["a.string"] != "Zoë 😀" || got["an.int"] != float64(50) || got["a.bool"] != false || len(got) != len(prefs) {
		t.Fatalf("round trip lost prefs: %v", got["a.string"])
	}
}

func TestPrefsEnvVarsSetNothingWithoutPrefs(t *testing.T) {
	if vars, err := PrefsEnvVars(nil, "linux"); err != nil || vars != nil {
		t.Fatalf("got %v, %v", vars, err)
	}
}

// camoufox.cfg quits the browser on a pref it cannot apply, and goapi discards the
// browser's stderr, so a bad value must fail here with the pref's name instead.
func TestPrefsEnvVarsRefuseWhatCamoufoxCfgCannotApply(t *testing.T) {
	for _, bad := range []any{0.5, nil, map[string]any{"a": 1}, []int{1}} {
		_, err := PrefsEnvVars(map[string]any{"ok.pref": 1, "bad.pref": bad}, "linux")
		if err == nil || !strings.Contains(err.Error(), `"bad.pref"`) {
			t.Errorf("%v: got %v, want an error naming bad.pref", bad, err)
		}
	}
	if _, err := PrefsEnvVars(map[string]any{"i": int64(-1), "f": 2.0, "s": "x", "b": true}, "linux"); err != nil {
		t.Errorf("valid prefs refused: %v", err)
	}
}
