package camoufox_test

import (
	"context"
	"io"
	"testing"
	"time"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// #564: WithGeoIP(true) with no proxy looks up the host's own public IP and
// takes the identity's location from it, as Python's geoip=True does with
// public_ip(). The lookup is replaced, so the test needs no network.
func TestGeoIPWithoutAProxyUsesTheHostsConnection(t *testing.T) {
	lookups := 0
	t.Cleanup(camoufox.SetGeoLookup(func(_ context.Context, p *proxy.Proxy, _ string, _ time.Duration, _ io.Writer) (*proxy.GeoInfo, error) {
		lookups++
		if p != nil {
			t.Errorf("lookup went through proxy %v, want the host's own connection", p)
		}
		return &proxy.GeoInfo{IP: "203.0.113.7", Timezone: "Europe/Berlin", CountryISO: "DE", Latitude: 52.52, Longitude: 13.405, Status: "success"}, nil
	}))
	t.Cleanup(camoufox.SetHostIPv6Location(func(context.Context, string, time.Duration) (*proxy.GeoInfo, error) { return nil, nil }))
	exe := fakeBuild(t, "159.0")

	c := drawnConfig(t, exe, camoufox.WithOS("windows"), camoufox.WithGeoIP(true))
	if lookups != 1 {
		t.Fatalf("geoip on, no proxy: %d lookups, want 1", lookups)
	}
	if c.Timezone != "Europe/Berlin" || c.WebRTCIPv4 != "203.0.113.7" || c.LocaleRegion == "" ||
		c.GeolocationLatitude == nil || *c.GeolocationLatitude != 52.52 {
		t.Errorf("geoip on, no proxy: timezone %q, webrtc %q, region %q, latitude %v; want the host IP's", c.Timezone, c.WebRTCIPv4, c.LocaleRegion, c.GeolocationLatitude)
	}

	lookups = 0
	c = drawnConfig(t, exe, camoufox.WithOS("windows"))
	if lookups != 0 || c.Timezone != "" {
		t.Errorf("geoip off: %d lookups, timezone %q; want none", lookups, c.Timezone)
	}
}
