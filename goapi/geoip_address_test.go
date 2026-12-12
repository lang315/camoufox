package camoufox_test

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/geoip"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// #621: WithGeoIPAddress places the given IP, as geoip="<ip>" does, and
// WithGeoIPDatabase names the database, as geoip_db= does. The lookups are
// replaced, so the tests need no network.
type geoCalls struct{ located, dbs []string }

func stubGeo(t *testing.T) *geoCalls {
	t.Helper()
	calls := &geoCalls{}
	t.Cleanup(camoufox.SetGeoLookup(func(_ context.Context, _ *proxy.Proxy, db string, _ time.Duration, _ io.Writer) (*proxy.GeoInfo, error) {
		calls.located, calls.dbs = append(calls.located, "203.0.113.7"), append(calls.dbs, db)
		return &proxy.GeoInfo{IP: "203.0.113.7", Timezone: "Asia/Tokyo", CountryISO: "JP", Latitude: 35.7, Longitude: 139.7}, nil
	}))
	t.Cleanup(camoufox.SetLocate(func(_ context.Context, ip, db string, _ io.Writer) (*proxy.GeoInfo, error) {
		calls.located, calls.dbs = append(calls.located, ip), append(calls.dbs, db)
		if ip == "192.0.2.1" {
			return nil, geoip.ErrUnknownLocation
		}
		return &proxy.GeoInfo{IP: ip, Timezone: "America/Chicago", CountryISO: "US", Latitude: 37.751, Longitude: -97.822}, nil
	}))
	t.Cleanup(camoufox.SetHostIPv6Location(func(context.Context, string, time.Duration) (*proxy.GeoInfo, error) { return nil, nil }))
	return calls
}

func TestGeoIPAddressPlacesTheGivenIP(t *testing.T) {
	calls := stubGeo(t)
	exe := fakeBuild(t, "159.0")

	for _, ip := range []string{"8.8.8.8", "2a01:4f8::1"} {
		*calls = geoCalls{}
		c := drawnConfig(t, exe, camoufox.WithOS("windows"), camoufox.WithGeoIPAddress(ip))
		if len(calls.located) != 1 || calls.located[0] != ip {
			t.Fatalf("%s: located %v, want only the given IP (no public-IP lookup)", ip, calls.located)
		}
		webrtc := c.WebRTCIPv4
		if ip[0] == '2' {
			webrtc = c.WebRTCIPv6
		}
		if c.Timezone != "America/Chicago" || webrtc != ip || c.GeolocationLatitude == nil || *c.GeolocationLatitude != 37.751 {
			t.Errorf("%s: timezone %q, webrtc %q, latitude %v; want the given IP's place", ip, c.Timezone, webrtc, c.GeolocationLatitude)
		}
	}
}

func TestGeoIPDatabaseReachesEveryLookup(t *testing.T) {
	calls := stubGeo(t)
	exe := fakeBuild(t, "159.0")

	drawnConfig(t, exe, camoufox.WithOS("windows"), camoufox.WithGeoIPAddress("8.8.8.8"), camoufox.WithGeoIPDatabase("MaxMind GeoLite2"))
	drawnConfig(t, exe, camoufox.WithOS("windows"), camoufox.WithGeoIP(true), camoufox.WithGeoIPDatabase("MaxMind GeoLite2"))
	if len(calls.dbs) != 2 || calls.dbs[0] != "MaxMind GeoLite2" || calls.dbs[1] != "MaxMind GeoLite2" {
		t.Errorf("databases asked %q, want the named one for the given IP and the host's", calls.dbs)
	}
}

func TestGeoIPAddressErrors(t *testing.T) {
	calls := stubGeo(t)
	exe := fakeBuild(t, "159.0")
	launch := func(ip string) error {
		_, err := camoufox.Launch(context.Background(), camoufox.WithOS("windows"), camoufox.WithGeoIPAddress(ip), camoufox.WithExecutablePath(exe))
		return err
	}
	if err := launch("not-an-ip"); !errors.Is(err, camoufox.ErrInvalidIP) || len(calls.located) != 0 {
		t.Errorf("an IP that is no address: %v after %d lookups, want ErrInvalidIP and none", err, len(calls.located))
	}
	if err := launch("192.0.2.1"); !errors.Is(err, camoufox.ErrUnknownIPLocation) {
		t.Errorf("an IP the database lacks: %v, want ErrUnknownIPLocation", err)
	}
}
