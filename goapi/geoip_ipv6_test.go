package camoufox_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

var berlin = proxy.GeoInfo{IP: "203.0.113.7", Timezone: "Europe/Berlin", CountryISO: "DE", Latitude: 52.52, Longitude: 13.405, Status: "success"}

func geoLookupOf(ip string) func(context.Context, *proxy.Proxy, string, time.Duration, io.Writer) (*proxy.GeoInfo, error) {
	return func(context.Context, *proxy.Proxy, string, time.Duration, io.Writer) (*proxy.GeoInfo, error) {
		g := berlin
		g.IP = ip
		return &g, nil
	}
}

// #600: with no proxy, a site that has an IPv6 address sees this host's, not
// the IPv4 address the identity was drawn from. As utils.py's _keeps_ipv6 does,
// IPv6 stays only when it geolocates where the IPv4 identity does; otherwise the
// browser runs IPv4-only. keepsIPv6's own cases and warning are in geoip_ipv6_internal_test.go.
func TestGeoIPWithoutAProxyDropsIPv6ThatGeolocatesElsewhere(t *testing.T) {
	t.Cleanup(camoufox.SetGeoLookup(geoLookupOf(berlin.IP)))
	exe := fakeBuild(t, "159.0")
	same := proxy.GeoInfo{IP: "2001:db8::2", Timezone: "Europe/Berlin", CountryISO: "DE", Status: "success"}
	elsewhere := proxy.GeoInfo{IP: "2001:db8::1", Timezone: "America/New_York", CountryISO: "US", Status: "success"}
	for _, c := range []struct {
		name     string
		v6       *proxy.GeoInfo
		ipv4Only bool
	}{
		{"no IPv6", nil, true},
		{"IPv6 in the same place", &same, false},
		{"IPv6 elsewhere", &elsewhere, true},
	} {
		lookups := 0
		t.Cleanup(camoufox.SetHostIPv6Location(func(context.Context, string, time.Duration) (*proxy.GeoInfo, error) {
			lookups++
			return c.v6, nil
		}))
		cfg := drawnConfig(t, exe, camoufox.WithOS("windows"), camoufox.WithGeoIP(true))
		if lookups != 1 {
			t.Errorf("%s: %d IPv6 lookups, want 1", c.name, lookups)
		}
		if got := cfg.NetworkIPv4Only != nil && *cfg.NetworkIPv4Only; got != c.ipv4Only {
			t.Errorf("%s: network:ipv4Only %v, want %v", c.name, got, c.ipv4Only)
		}
	}
}

// A lookup that fails fails the launch, as the IPv4 lookup does: it says
// nothing about where the address is.
func TestGeoIPFailedIPv6LookupFailsTheLaunch(t *testing.T) {
	t.Cleanup(camoufox.SetGeoLookup(geoLookupOf(berlin.IP)))
	t.Cleanup(camoufox.SetHostIPv6Location(func(context.Context, string, time.Duration) (*proxy.GeoInfo, error) {
		return nil, errors.New("proxy: resolve: status 429")
	}))
	_, err := camoufox.Launch(context.Background(), camoufox.WithExecutablePath(fakeBuild(t, "159.0")), camoufox.WithGeoIP(true))
	if err == nil || !strings.Contains(err.Error(), "locate this host's IPv6 address") {
		t.Errorf("Launch error = %v, want the IPv6 lookup's", err)
	}
}

// The check is the no-proxy IPv4 path's alone: behind a proxy the site sees the
// proxy, and an identity drawn from an IPv6 address has nothing to compare.
func TestGeoIPIPv6CheckOnlyWithoutAProxyAndForIPv4(t *testing.T) {
	exe := fakeBuild(t, "159.0")
	lookups := 0
	t.Cleanup(camoufox.SetHostIPv6Location(func(context.Context, string, time.Duration) (*proxy.GeoInfo, error) {
		lookups++
		return nil, nil
	}))
	for name, tc := range map[string]struct {
		ip   string
		opts []camoufox.Option
	}{
		"behind a proxy": {berlin.IP, []camoufox.Option{camoufox.WithProxy(proxy.Proxy{Server: "http://127.0.0.1:9"})}},
		"IPv6 identity":  {"2001:db8::7", nil},
		"no IP":          {"", nil},
	} {
		t.Cleanup(camoufox.SetGeoLookup(geoLookupOf(tc.ip)))
		lookups = 0
		cfg := drawnConfig(t, exe, append(tc.opts, camoufox.WithOS("windows"), camoufox.WithGeoIP(true))...)
		if lookups != 0 || cfg.NetworkIPv4Only != nil {
			t.Errorf("%s: %d IPv6 lookups, network:ipv4Only %v; want none", name, lookups, cfg.NetworkIPv4Only)
		}
	}
}
