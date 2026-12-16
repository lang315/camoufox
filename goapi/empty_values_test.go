package camoufox

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// #728: an empty value the caller sets is kept, as Python keeps every key the
// caller sets: its draws test for the key (is_domain_set, setdefault, a key
// already in the config), not for a value that reads empty. A string cannot be
// set empty through its named field, so those cases come as Extra or JSON; a
// list or map comes through the field too.
func TestPlanLaunchKeepsACallersEmptyValue(t *testing.T) {
	t.Cleanup(SetLocate(func(_ context.Context, ip, _ string, _ io.Writer) (*proxy.GeoInfo, error) {
		return &proxy.GeoInfo{IP: ip, Timezone: "America/Chicago", CountryISO: "US", Latitude: 37.751, Longitude: -97.822}, nil
	}))
	t.Cleanup(SetHostIPv6Location(func(context.Context, string, time.Duration) (*proxy.GeoInfo, error) { return nil, nil }))
	geo := []Option{WithGeoIPAddress("8.8.8.8")}
	for _, c := range []struct {
		name, key, value string
		named            *config.Config // nil where the field cannot hold the empty value
		opts             []Option
		absent           []string // keys the browser must not be sent
	}{
		{"voices", "voices", "[]", &config.Config{Voices: []config.Voice{}}, nil, nil},
		{"voices on linux", "voices", "[]", &config.Config{Voices: []config.Voice{}}, []Option{WithOS("linux")}, []string{"voices:speechd"}},
		{"microphone labels", "mediaDevices:microphoneLabels", "[]", &config.Config{MediaDevicesMicrophoneLabels: []string{}}, nil,
			[]string{"mediaDevices:micros", "mediaDevices:webcams", "mediaDevices:speakers"}},
		{"app version", "navigator.appVersion", `""`, nil, nil, nil},
		{"color gamut", "cssMedia:colorGamut", `""`, nil, nil, nil},
		{"orientation", "screen:orientation", `""`, nil, nil, nil},
		{"codecs", "mediaCapabilities:canPlayType", `{}`, &config.Config{MediaCanPlayType: map[string]string{}}, nil, nil},
		{"WebGL vendor", "webGl:vendor", `""`, nil, nil, nil},
		{"WebGL extensions", "webGl:supportedExtensions", `[]`, &config.Config{WebGLSupportedExtensions: []string{}}, nil, nil},
		{"WebGL parameters", "webGl:parameters", `{}`, &config.Config{WebGLParameters: map[string]any{}}, nil, nil},
		{"dynamic range", "cssMedia:dynamicRange", `""`, nil, nil, nil},
		{"decoding info", "mediaCapabilities:decodingInfo", `{}`, &config.Config{MediaDecodingInfo: map[string]config.MediaDecodeInfo{}}, nil, nil},
		{"WebGL renderer", "webGl:renderer", `""`, nil, nil, nil},
		{"WebGL precision", "webGl:shaderPrecisionFormats", `{}`, &config.Config{WebGLShaderPrecisionFormats: map[string]any{}}, nil, nil},
		{"WebRTC address", "webrtc:ipv4", `""`, nil, geo, nil},
		{"WebRTC IPv6 address", "webrtc:ipv6", `""`, nil, []Option{WithGeoIPAddress("2a01:4f8::1")}, nil},
		{"navigator language", "navigator.language", `""`, nil, geo, []string{"locale:language", "locale:region"}},
		{"accept language", "headers.Accept-Language", `""`, nil, geo, []string{"locale:language", "locale:region"}},
		{"timezone", "timezone", `""`, nil, geo, nil},
		{"locale", "locale:language", `""`, nil, geo, []string{"locale:region", "locale:script"}},
	} {
		viaExtra := &config.Config{Extra: map[string]any{c.key: json.RawMessage(c.value)}}
		viaJSON := &config.Config{}
		if err := json.Unmarshal([]byte(`{"`+c.key+`":`+c.value+`}`), viaJSON); err != nil {
			t.Fatal(err)
		}
		routes := map[string]*config.Config{"Extra": viaExtra, "JSON": viaJSON}
		if c.named != nil {
			routes["named field"] = c.named
		}
		for route, cfg := range routes {
			p, err := planExtra(t, cfg, c.opts...)
			if err != nil {
				t.Fatalf("%s via %s: %v", c.name, route, err)
			}
			raw, err := p.cfg.Marshal()
			if err != nil {
				t.Fatal(err)
			}
			var sent map[string]json.RawMessage
			if err := json.Unmarshal(raw, &sent); err != nil {
				t.Fatal(err)
			}
			if got := string(sent[c.key]); got != c.value {
				t.Errorf("%s via %s: %s sent as %q, want the caller's %s", c.name, route, c.key, got, c.value)
			}
			for _, key := range c.absent {
				if v, ok := sent[key]; ok {
					t.Errorf("%s via %s: %s drawn as %s over the caller's empty value", c.name, route, key, v)
				}
			}
		}
	}
}

// #728: a preset fills only the keys the caller left out (utils.py merges it with
// merge_into), so an empty value the caller set is not replaced by the preset's.
func TestPlanLaunchKeepsACallersEmptyValueOverAPreset(t *testing.T) {
	t.Cleanup(SetHostGPU("", ""))
	preset := fingerprint.Preset{
		Navigator: fingerprint.PresetNavigator{
			UserAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:135.0) Gecko/20100101 Firefox/135.0",
			Platform:  "MacIntel", Oscpu: "Intel Mac OS X 10.15", HardwareConcurrency: 8,
		},
		Screen:   fingerprint.PresetScreen{Width: 1920, Height: 1080, ColorDepth: 24},
		WebGL:    fingerprint.PresetWebGL{UnmaskedVendor: "Apple", UnmaskedRenderer: "Apple M1, or similar"},
		Timezone: "Asia/Tokyo",
	}
	for _, key := range []string{
		"navigator.userAgent", "navigator.platform", "navigator.oscpu", "webGl:vendor", "webGl:renderer", "timezone",
	} {
		p, err := planExtra(t, &config.Config{Extra: map[string]any{key: ""}}, WithOS("macos"), WithPreset(preset))
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		raw, err := p.cfg.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		var sent map[string]json.RawMessage
		if err := json.Unmarshal(raw, &sent); err != nil {
			t.Fatal(err)
		}
		if got := string(sent[key]); got != `""` {
			t.Errorf("%s sent as %q, want the caller's empty value over the preset's", key, got)
		}
	}
}

// handle_locales pops locale:script before it writes the locale option's keys, so
// a language with no default script never keeps the caller's, empty or not.
func TestPlanLaunchLocaleOptionDropsACallersEmptyScript(t *testing.T) {
	for _, value := range []string{`""`, `"Latn"`} {
		p, err := planExtra(t, &config.Config{Extra: map[string]any{"locale:script": json.RawMessage(value)}}, WithLocale("zh-CN"))
		if err != nil {
			t.Fatal(err)
		}
		raw, err := p.cfg.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		var sent map[string]json.RawMessage
		if err := json.Unmarshal(raw, &sent); err != nil {
			t.Fatal(err)
		}
		if got, ok := sent["locale:script"]; ok {
			t.Errorf("locale:script %s sent as %s beside WithLocale(\"zh-CN\"), want it dropped as Python's handle_locales pops it", value, got)
		}
	}
}

// utils.py sets webgl.force-enabled whenever it merges a WebGL identity, whatever
// the vendor reads, so a caller's empty vendor or renderer leaves it set; a launch
// that blocks WebGL, or whose prefs turn it off, leaves it unset.
func TestPlanLaunchForcesWebGLOnForACallersEmptyVendor(t *testing.T) {
	for _, c := range []struct {
		name string
		keys []string
	}{
		{"vendor and renderer", []string{"webGl:vendor", "webGl:renderer"}},
		{"vendor alone", []string{"webGl:vendor"}},
		{"renderer alone", []string{"webGl:renderer"}},
	} {
		extra := map[string]any{}
		for _, k := range c.keys {
			extra[k] = ""
		}
		p, err := planExtra(t, &config.Config{Extra: maps.Clone(extra)})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if p.prefs["webgl.force-enabled"] != true {
			t.Errorf("%s empty: webgl.force-enabled = %v, want true as Python sets it", c.name, p.prefs["webgl.force-enabled"])
		}
		for how, off := range map[string]Option{"blocked": WithBlockWebGL(), "off by the caller's pref": WithFirefoxUserPref("webgl.disabled", true)} {
			p, err := planExtra(t, &config.Config{Extra: maps.Clone(extra)}, off)
			if err != nil {
				t.Fatalf("%s, WebGL %s: %v", c.name, how, err)
			}
			if v, set := p.prefs["webgl.force-enabled"]; set {
				t.Errorf("%s empty with WebGL %s: webgl.force-enabled = %v, want unset", c.name, how, v)
			}
		}
	}
}
