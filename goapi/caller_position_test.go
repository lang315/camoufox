package camoufox

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// #793: under geoip, one coordinate alone is refused before any lookup. The
// port of python/tests/test_geoip_merge.py's cases.
func TestOneCoordinateUnderGeoIP(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("", ""))
	t.Cleanup(SetHostIPv6Location(func(context.Context, string, time.Duration) (*proxy.GeoInfo, error) { return nil, nil }))
	looked := 0
	t.Cleanup(SetGeoLookup(func(context.Context, *proxy.Proxy, string, time.Duration, io.Writer) (*proxy.GeoInfo, error) {
		looked++
		return &proxy.GeoInfo{IP: "203.0.113.7", Timezone: "America/Chicago", CountryISO: "US", Latitude: 41.9, Longitude: -87.6}, nil
	}))
	plan := func(cfg *config.Config, opts ...Option) error {
		lc := &launchConfig{geoIPTimeout: time.Second}
		for _, o := range append([]Option{WithExecutablePath(exe), WithHeadless(true), WithOS("windows"),
			WithEnv("PATH=/usr/bin"), WithConfig(cfg)}, opts...) {
			o(lc)
		}
		_, err := planLaunch(context.Background(), lc, "macos", io.Discard)
		return err
	}
	for missing, cfg := range map[string]config.Config{
		"geolocation:longitude": {GeolocationLatitude: config.Float64(1)},
		"geolocation:latitude":  {GeolocationLongitude: config.Float64(1)},
	} {
		for name, how := range map[string]Option{
			"geoip":   WithGeoIP(true),
			"a proxy": WithProxy(proxy.Proxy{Server: "http://proxy.example:8080"}),
		} {
			c := cfg
			looked = 0
			err := plan(&c, how)
			if !errors.Is(err, ErrInvalidPropertyType) || !strings.Contains(err.Error(), missing) || looked != 0 {
				t.Errorf("%s without %s: error %v after %d lookups; want ErrInvalidPropertyType naming it, before any", name, missing, err, looked)
			}
		}
		c := cfg
		if err := plan(&c, WithGeoIP(false)); err != nil {
			t.Errorf("WithGeoIP(false) without %s: %v", missing, err)
		}
	}
}
