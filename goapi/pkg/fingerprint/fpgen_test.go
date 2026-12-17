package fingerprint

import (
	"encoding/json"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

const linuxFirefoxUA = "Mozilla/5.0 (X11; Linux x86_64; rv:135.0) Gecko/20100101 Firefox/135.0"

// fpgenFixture decodes an fpgen fingerprint from JSON, as a caller hands it over.
func fpgenFixture(t *testing.T, ua string) Fingerprint {
	t.Helper()
	var fp Fingerprint
	raw := `{
		"navigator": {"userAgent": "` + ua + `", "platform": "Linux x86_64", "oscpu": "Linux x86_64",
			"hardwareConcurrency": 8, "maxTouchPoints": 0, "deviceMemory": "undefined"},
		"screen": {"width": 1920, "height": 1080, "availWidth": 1920, "availHeight": 1050,
			"availLeft": 0, "availTop": -3, "colorDepth": 24, "pixelDepth": 24},
		"window": {"outerWidth": 1600, "outerHeight": 900, "screenX": 12, "innerWidth": 1600},
		"headers": {"accept-encoding": ["gzip, deflate, br, zstd"], "user-agent": ["` + ua + `"]}
	}`
	if err := json.Unmarshal([]byte(raw), &fp); err != nil {
		t.Fatal(err)
	}
	return fp
}

func TestCastToPropertiesFollowsFpgenYml(t *testing.T) {
	var mapping map[string]any
	if err := json.Unmarshal(rawFpgenMap, &mapping); err != nil {
		t.Fatal(err)
	}
	out := map[string]any{}
	castToProperties(out, mapping, fpgenFixture(t, linuxFirefoxUA), "152")
	want := map[string]any{
		"navigator.userAgent":           "Mozilla/5.0 (X11; Linux x86_64; rv:152.0) Gecko/20100101 Firefox/152.0",
		"navigator.platform":            "Linux x86_64",
		"navigator.oscpu":               "Linux x86_64",
		"navigator.hardwareConcurrency": 8.0,
		"screen.width":                  1920.0,
		"screen.height":                 1080.0,
		"screen.availWidth":             1920.0,
		"screen.availHeight":            1050.0,
		"screen.availTop":               0.0, // negative screen values are out of bounds
		"screen.colorDepth":             24.0,
		"screen.pixelDepth":             24.0,
		"window.outerWidth":             1600.0,
		"window.outerHeight":            900.0,
		"window.screenX":                12.0,
		"headers.Accept-Encoding":       "gzip, deflate, br, zstd",
	}
	// maxTouchPoints 0 and availLeft 0 are falsy, so skipped; deviceMemory,
	// innerWidth and user-agent are not mapped.
	if len(out) != len(want) {
		t.Errorf("got %d keys %v, want %d", len(out), out, len(want))
	}
	for k, v := range want {
		if out[k] != v {
			t.Errorf("%s = %#v, want %#v", k, out[k], v)
		}
	}
}

func TestCastToPropertiesDropsAnAmbiguousHeader(t *testing.T) {
	out := map[string]any{}
	castToProperties(out, map[string]any{"headers": map[string]any{"accept-encoding": "headers.Accept-Encoding"}},
		map[string]any{"headers": map[string]any{"accept-encoding": []any{"gzip", "br"}}}, "")
	if len(out) != 0 {
		t.Errorf("two values seen for a header: got %v, want none", out)
	}
}

func TestRewriteFirefoxVersionKeepsDigitBoundaries(t *testing.T) {
	for in, want := range map[string]string{
		"Firefox/115.0":           "Firefox/152.0",
		"rv:115.0) Firefox/115.0": "rv:152.0) Firefox/152.0",
		"1115.0":                  "1115.0",
		"115.01":                  "115.01",
		"Firefox/115.0.1":         "Firefox/152.0.1",
		"99.0":                    "99.0",
	} {
		if got := rewriteFirefoxVersion(in, "152"); got != want {
			t.Errorf("rewriteFirefoxVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSetScreenYFollowsHandleScreenXY(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	screenY := func(window map[string]any, availHeight float64) any {
		keys := map[string]any{}
		setScreenY(keys, Fingerprint{"window": window, "screen": map[string]any{"availHeight": availHeight}}, rng)
		return keys["window.screenY"]
	}
	if got := screenY(map[string]any{}, 1050); got != 0.0 {
		t.Errorf("no screenX: screenY %v, want 0", got)
	}
	if got := screenY(map[string]any{"screenX": -8.0}, 1050); got != -8.0 {
		t.Errorf("screenX -8: screenY %v, want -8", got)
	}
	for i := 0; i < 50; i++ {
		y := screenY(map[string]any{"screenX": 300.0, "outerHeight": 900.0}, 1050).(float64)
		if y < 0 || y >= 150 {
			t.Fatalf("windowed, 150 px free: screenY %v, want in [0, 150)", y)
		}
		y = screenY(map[string]any{"screenX": 300.0, "outerHeight": 1100.0}, 1050).(float64)
		if y < -50 || y >= 0 {
			t.Fatalf("windowed, 50 px too tall: screenY %v, want in [-50, 0)", y)
		}
	}
}

// A key fpgen.yml maps that no Config field carries would be dropped silently.
func TestEveryFpgenKeyIsAConfigField(t *testing.T) {
	var mapping map[string]map[string]string
	if err := json.Unmarshal(rawFpgenMap, &mapping); err != nil {
		t.Fatal(err)
	}
	for _, group := range mapping {
		for _, key := range group {
			var cfg config.Config
			if json.Unmarshal([]byte(`{"`+key+`": 1}`), &cfg) != nil {
				if err := json.Unmarshal([]byte(`{"`+key+`": "x"}`), &cfg); err != nil {
					t.Fatalf("%s: %v", key, err)
				}
			}
			raw, err := cfg.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), `"`+key+`"`) {
				t.Errorf("fpgen.yml maps %s, which config.Config does not carry", key)
			}
		}
	}
}

func TestCheckFirefoxRefusesAnotherBrowser(t *testing.T) {
	if err := fpgenFixture(t, linuxFirefoxUA).CheckFirefox(); err != nil {
		t.Errorf("desktop Firefox refused: %v", err)
	}
	for _, ua := range []string{
		"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
		"Mozilla/5.0 (Android 14; Mobile; rv:135.0) Gecko/135.0 Firefox/135.0",
		"Mozilla/5.0 (X11; Linux x86_64; rv:115.0) Gecko/20100101 Firefox/115.0 Waterfox/G6.0.5",
		"",
	} {
		if fpgenFixture(t, ua).CheckFirefox() == nil {
			t.Errorf("%q accepted as desktop Firefox", ua)
		}
	}
}

// The identity is the fingerprint's: its OS, and no GPU, which fpgen.yml does
// not map and DrawGPU draws once the identity is final.
func TestGenerateFromAFingerprint(t *testing.T) {
	cfg := &config.Config{}
	err := Generate(cfg, Options{OS: "windows", FirefoxVersion: "152", Rand: rand.New(rand.NewPCG(3, 4)),
		HostOS: "macos", Fingerprint: fpgenFixture(t, linuxFirefoxUA)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cfg.NavigatorUserAgent, "Linux x86_64; rv:152.0") || cfg.NavigatorPlatform != "Linux x86_64" {
		t.Errorf("UA %q platform %q, want the fingerprint's at 152", cfg.NavigatorUserAgent, cfg.NavigatorPlatform)
	}
	if cfg.NavigatorAppVersion != "5.0 (X11)" {
		t.Errorf("appVersion %q, want the fingerprint user agent's 5.0 (X11)", cfg.NavigatorAppVersion)
	}
	if cfg.NavigatorMaxTouchPoints != nil {
		t.Errorf("maxTouchPoints %d, want unset: the fingerprint's 0 is skipped and no preset fills it", *cfg.NavigatorMaxTouchPoints)
	}
	if *cfg.ScreenWidth != 1920 || *cfg.ScreenHeight != 1080 || *cfg.WindowScreenX != 12 {
		t.Errorf("screen %dx%d screenX %d, want the fingerprint's 1920x1080 at 12", *cfg.ScreenWidth, *cfg.ScreenHeight, *cfg.WindowScreenX)
	}
	if cfg.WebGLVendor != "" || cfg.WebGLRenderer != "" {
		t.Errorf("WebGL %q / %q, want none", cfg.WebGLVendor, cfg.WebGLRenderer)
	}
	if len(cfg.Fonts) == 0 || cfg.VoicesSpeechd == nil {
		t.Errorf("fonts %d, speechd grid %v: want a Linux identity's", len(cfg.Fonts), cfg.VoicesSpeechd)
	}
}

func TestGenerateKeepsTheCallersKeysOverAFingerprint(t *testing.T) {
	cfg := &config.Config{ScreenWidth: config.Uint32(2560), NavigatorPlatform: "Linux armv8l"}
	if err := Generate(cfg, Options{Rand: rand.New(rand.NewPCG(5, 6)), Fingerprint: fpgenFixture(t, linuxFirefoxUA)}); err != nil {
		t.Fatal(err)
	}
	if *cfg.ScreenWidth != 2560 || cfg.NavigatorPlatform != "Linux armv8l" {
		t.Errorf("screen.width %d platform %q, want the caller's", *cfg.ScreenWidth, cfg.NavigatorPlatform)
	}
}

func TestGenerateUsesTheGivenPreset(t *testing.T) {
	pf, err := loadPresets("152")
	if err != nil {
		t.Fatal(err)
	}
	p := pf.Presets[presetKey("macos")][0]
	cfg := &config.Config{}
	if err := Generate(cfg, Options{OS: "windows", FirefoxVersion: "152", Rand: rand.New(rand.NewPCG(7, 8)), Preset: &p}); err != nil {
		t.Fatal(err)
	}
	if cfg.NavigatorPlatform != p.Navigator.Platform || cfg.WebGLRenderer != p.WebGL.UnmaskedRenderer {
		t.Errorf("platform %q renderer %q, want the given preset's %q %q",
			cfg.NavigatorPlatform, cfg.WebGLRenderer, p.Navigator.Platform, p.WebGL.UnmaskedRenderer)
	}
}

// fpgen now and then pairs a Linux user agent with Windows' platform and oscpu;
// the identity takes both from the user agent's arch, as fix_navigator_arch,
// unless the caller set either.
func TestALinuxFingerprintTakesItsArchFromTheUserAgent(t *testing.T) {
	fp := fpgenFixture(t, linuxFirefoxUA)
	nav := fp["navigator"].(map[string]any)
	nav["platform"], nav["oscpu"] = "Win32", "Windows NT 10.0; Win64; x64"
	cfg := &config.Config{}
	if err := Generate(cfg, Options{Rand: rand.New(rand.NewPCG(1, 2)), Fingerprint: fp}); err != nil {
		t.Fatal(err)
	}
	if cfg.NavigatorPlatform != "Linux x86_64" || cfg.NavigatorOscpu != "Linux x86_64" {
		t.Errorf("platform %q oscpu %q, want the user agent's Linux x86_64", cfg.NavigatorPlatform, cfg.NavigatorOscpu)
	}
	cfg = &config.Config{NavigatorPlatform: "Win32"}
	if err := Generate(cfg, Options{Rand: rand.New(rand.NewPCG(1, 2)), Fingerprint: fp}); err != nil {
		t.Fatal(err)
	}
	if cfg.NavigatorPlatform != "Win32" {
		t.Errorf("platform %q, want the caller's Win32", cfg.NavigatorPlatform)
	}
}

// #758: fpgen pairs some Linux user agents with "5.0 (Windows)", which only an
// extension produces; from_fpgen derives appVersion from the fingerprint's own
// user agent instead, and so does applyFingerprint here; a drawn identity
// reaches the same function.
func TestGenerateDerivesTheAppVersionOfAFingerprint(t *testing.T) {
	fp := fpgenFixture(t, linuxFirefoxUA)
	fp["navigator"].(map[string]any)["appVersion"] = "5.0 (Windows)"
	cfg := &config.Config{}
	err := Generate(cfg, Options{OS: "linux", FirefoxVersion: "152", Rand: rand.New(rand.NewPCG(3, 4)),
		HostOS: "linux", Fingerprint: fp})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.NavigatorAppVersion != "5.0 (X11)" {
		t.Errorf("appVersion %q, want 5.0 (X11) from the fingerprint's user agent", cfg.NavigatorAppVersion)
	}
}
