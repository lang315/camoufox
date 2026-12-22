package camoufox

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/juggler"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// #803: a context has one zone, in its options and in its init script, and the
// proxy exit's wins over the preset's.
func TestAContextHasOneZone(t *testing.T) {
	defer SetHostGPU("", "")()
	t.Cleanup(SetProxyExitGeo(func(context.Context, *proxy.Proxy, time.Duration) (*proxy.GeoInfo, error) {
		return &proxy.GeoInfo{IP: "203.0.113.9", Timezone: "Europe/Berlin", CountryISO: "DE"}, nil
	}))
	b := &Browser{info: juggler.BrowserGetInfoResult{Version: "Firefox/152.0"}, window: launchWindow{outer: [2]uint32{1280, 1040}}}
	preset := fingerprint.Preset{
		Navigator: fingerprint.PresetNavigator{UserAgent: mozillaUA, Platform: "Linux x86_64"},
		Screen:    fingerprint.PresetScreen{Width: 1920, Height: 1080, ColorDepth: 24},
		Timezone:  "UTC",
	}
	unknown := preset
	unknown.Timezone = "Mars/Olympus_Mons"
	planOf(t, b, WithContextPreset(unknown), WithContextProxy(proxy.Proxy{Server: "http://127.0.0.1:1"}))
	for zone, opts := range map[string][]ContextOption{
		"UTC":           {WithContextPreset(preset)},
		"Europe/Berlin": {WithContextPreset(preset), WithContextProxy(proxy.Proxy{Server: "http://127.0.0.1:1"})},
	} {
		plan := planOf(t, b, opts...)
		if plan.timezone != zone || !strings.Contains(plan.initScript, `setTimezone("`+zone+`")`) {
			t.Errorf("zone %q, script %s: want %s in both", plan.timezone, plan.initScript, zone)
		}
	}
}
