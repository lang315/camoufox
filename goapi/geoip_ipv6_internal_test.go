package camoufox

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/geoip"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// keepsIPv6 keeps IPv6 only when both the timezone and the country match the
// IPv4 identity's, and warns when the host's IPv6 address is elsewhere or
// cannot be placed, as utils.py _keeps_ipv6 does with UnknownIPLocation.
func TestKeepsIPv6(t *testing.T) {
	v4 := &proxy.GeoInfo{IP: "203.0.113.7", Timezone: "America/Los_Angeles", CountryISO: "US"}
	unknown := fmt.Errorf("%w: reserved range", geoip.ErrUnknownLocation)
	for _, c := range []struct {
		name  string
		v6    *proxy.GeoInfo
		err   error
		keep  bool
		warns bool
	}{
		{"no IPv6", nil, nil, false, false},
		{"same place", &proxy.GeoInfo{Timezone: "America/Los_Angeles", CountryISO: "us"}, nil, true, false},
		{"other timezone, same country", &proxy.GeoInfo{Timezone: "America/New_York", CountryISO: "US"}, nil, false, true},
		{"same timezone, other country", &proxy.GeoInfo{Timezone: "America/Los_Angeles", CountryISO: "MX"}, nil, false, true},
		{"cannot be placed", nil, unknown, false, true},
	} {
		orig := hostIPv6Location
		hostIPv6Location = func(context.Context, string, time.Duration) (*proxy.GeoInfo, error) { return c.v6, c.err }
		var w bytes.Buffer
		keep, err := keepsIPv6(context.Background(), v4, "", time.Second, &w)
		hostIPv6Location = orig
		if err != nil || keep != c.keep {
			t.Errorf("%s: keepsIPv6 = %v, %v; want %v, nil", c.name, keep, err, c.keep)
		}
		if got := strings.Contains(w.String(), "IPv6 address geolocates somewhere other"); got != c.warns {
			t.Errorf("%s: ipv6_elsewhere warning %v, want %v; got %q", c.name, got, c.warns, w.String())
		}
	}
}
