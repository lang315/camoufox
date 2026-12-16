package camoufox

import (
	"context"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/config"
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
		name, key, json string
		named           *config.Config // nil where the field cannot hold the empty value
		opts            []Option
		absent          []string // keys the browser must not be sent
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
		{"WebRTC address", "webrtc:ipv4", `""`, nil, geo, nil},
		{"timezone", "timezone", `""`, nil, geo, nil},
		{"locale", "locale:language", `""`, nil, geo, []string{"locale:region", "locale:script"}},
	} {
		viaExtra := &config.Config{Extra: map[string]any{c.key: json.RawMessage(c.json)}}
		viaJSON := &config.Config{}
		if err := json.Unmarshal([]byte(`{"`+c.key+`":`+c.json+`}`), viaJSON); err != nil {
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
			if got := string(sent[c.key]); got != c.json {
				t.Errorf("%s via %s: %s sent as %q, want the caller's %s", c.name, route, c.key, got, c.json)
			}
			for _, key := range c.absent {
				if v, ok := sent[key]; ok {
					t.Errorf("%s via %s: %s drawn as %s over the caller's empty value", c.name, route, key, v)
				}
			}
		}
	}
}
