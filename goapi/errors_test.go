package camoufox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"path/filepath"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/geoip"
	"github.com/lang315/camoufox/goapi/pkg/juggler"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// #591: a caller tells Python's exceptions apart with errors.Is, as with
// except InvalidIP; each launch failure below is the Python exception of the
// same condition, and the hierarchy (UnknownIPLocation is a LocaleError) holds.
func TestLaunchErrorsMatchPythonsExceptions(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("", ""))
	chrome := fingerprint.Fingerprint{"navigator": map[string]any{
		"userAgent": "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
		"platform":  "Linux x86_64",
	}}
	placed := func(country string) func(context.Context, *proxy.Proxy, string, time.Duration, io.Writer) (*proxy.GeoInfo, error) {
		return func(context.Context, *proxy.Proxy, string, time.Duration, io.Writer) (*proxy.GeoInfo, error) {
			return &proxy.GeoInfo{IP: "203.0.113.7", Timezone: "America/Chicago", CountryISO: country}, nil
		}
	}
	failing := func(err error) func(context.Context, *proxy.Proxy, string, time.Duration, io.Writer) (*proxy.GeoInfo, error) {
		return func(context.Context, *proxy.Proxy, string, time.Duration, io.Writer) (*proxy.GeoInfo, error) { return nil, err }
	}
	locating := func(ip string) func(context.Context, *proxy.Proxy, string, time.Duration, io.Writer) (*proxy.GeoInfo, error) {
		return func(ctx context.Context, _ *proxy.Proxy, _ string, _ time.Duration, _ io.Writer) (*proxy.GeoInfo, error) {
			_, _, err := geoip.Locate(ctx, ip)
			return nil, err
		}
	}

	for name, tc := range map[string]struct {
		opts   []Option
		lookup func(context.Context, *proxy.Proxy, string, time.Duration, io.Writer) (*proxy.GeoInfo, error)
		want   []error
		not    []error
	}{
		"an unknown OS":             {opts: []Option{WithOS("beos")}, want: []error{ErrInvalidOS}},
		"an OS not lowercase":       {opts: []Option{WithOS("Linux"), WithNoFingerprint()}, want: []error{ErrInvalidOS}},
		"an unknown OS, no draw":    {opts: []Option{WithOS("beos"), WithNoFingerprint()}, want: []error{ErrInvalidOS}},
		"an addon that is no dir":   {opts: []Option{WithAddons(filepath.Join(t.TempDir(), "absent"))}, want: []error{ErrInvalidAddonPath}},
		"an addon with no manifest": {opts: []Option{WithAddons(t.TempDir())}, want: []error{ErrInvalidAddonPath}},
		"a Chrome fingerprint":      {opts: []Option{WithFingerprint(chrome)}, want: []error{ErrNonFirefoxFingerprint}},
		"a malformed proxy":         {opts: []Option{WithProxy(proxy.Proxy{Server: "http://[::1"}), WithGeoIP(true)}, want: []error{ErrInvalidProxy}},
		"an IP that is no address":  {opts: []Option{WithGeoIP(true)}, lookup: locating("not-an-ip"), want: []error{ErrInvalidIP}},
		"an IP geoip cannot place": {
			opts:   []Option{WithGeoIP(true)},
			lookup: failing(fmt.Errorf("lookup: %w", geoip.ErrUnknownLocation)),
			want:   []error{ErrUnknownIPLocation, ErrLocale, geoip.ErrUnknownLocation},
		},
		"an IP ip-api refuses": {
			opts:   []Option{WithGeoIP(true)},
			lookup: failing(fmt.Errorf("lookup: %w", proxy.ErrUnknownLocation)),
			want:   []error{ErrInvalidIP, proxy.ErrUnknownLocation},
			not:    []error{ErrUnknownIPLocation, ErrLocale},
		},
		"a country with no locale": {
			opts:   []Option{WithGeoIP(true)},
			lookup: placed("ZZ"),
			want:   []error{ErrUnknownTerritory, ErrInvalidLocale, ErrLocale},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.lookup != nil {
				t.Cleanup(SetGeoLookup(tc.lookup))
			}
			lc := &launchConfig{geoIPTimeout: time.Second}
			base := []Option{WithExecutablePath(exe), WithHeadless(true), WithEnv("PATH=/usr/bin"), WithRand(rand.New(rand.NewPCG(1, 2)))}
			for _, o := range append(base, tc.opts...) {
				o(lc)
			}
			_, err := planLaunch(context.Background(), lc, "linux", io.Discard)
			if err == nil {
				t.Fatal("the launch plan succeeded")
			}
			for _, want := range tc.want {
				if !errors.Is(err, want) {
					t.Errorf("error %q does not match %q", err, want)
				}
			}
			for _, not := range tc.not {
				if errors.Is(err, not) {
					t.Errorf("error %q matches %q", err, not)
				}
			}
		})
	}
}

// A context's WebRTC IP that is no address is Python's InvalidIP.
func TestContextErrorsMatchPythonsExceptions(t *testing.T) {
	b := &Browser{info: juggler.BrowserGetInfoResult{Version: "Firefox/152.0"}}
	_, err := b.planContext(context.Background(), contextConfig{webrtcIP: "not-an-ip"})
	if !errors.Is(err, ErrInvalidIP) {
		t.Errorf("WithContextWebRTCIP: error %v, want ErrInvalidIP", err)
	}
}

// Two sibling exceptions are not each other: matching one never matches the other.
func TestPythonsExceptionsAreDistinct(t *testing.T) {
	if errors.Is(ErrUnknownIPLocation, ErrInvalidLocale) || errors.Is(ErrInvalidLocale, ErrUnknownIPLocation) ||
		errors.Is(ErrLocale, ErrUnknownIPLocation) || errors.Is(ErrInvalidIP, ErrInvalidProxy) {
		t.Error("an exception matched one that is not its ancestor")
	}
}

// Python raises CamoufoxNotInstalled when there is no browser to start; goapi has
// no installed one, so a launch with no executable path is that failure.
func TestLaunchWithoutABrowserMatchesPythonsException(t *testing.T) {
	t.Setenv("CAMOUFOX_EXECUTABLE_PATH", "")
	_, err := launch(context.Background())
	if !errors.Is(err, ErrCamoufoxNotInstalled) {
		t.Errorf("launch with no executable path: error %v, want ErrCamoufoxNotInstalled", err)
	}
}
