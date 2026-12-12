package camoufox_test

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// #551, end to end: a geoip launch through a proxy whose exit IP is in Germany
// draws a German locale, and the page and the server both see it. The lookup is
// stubbed to place the exit in Germany; the local proxy serves the page. Without
// the geoip locale the browser reports en-US, so the region DE cannot come from
// anywhere else.
func TestGeoIPLocaleReachesThePageAndTheServer(t *testing.T) {
	exe := browserBinary(t)
	var (
		mu             sync.Mutex
		acceptLanguage string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Host {
		case "camoufox.test":
			mu.Lock()
			acceptLanguage = r.Header.Get("Accept-Language")
			mu.Unlock()
			fmt.Fprint(w, "<!doctype html><title>geo</title>")
		default:
			http.Error(w, "unexpected host "+r.URL.Host, http.StatusBadGateway)
		}
	}))
	defer srv.Close()
	t.Cleanup(camoufox.SetGeoLookup(func(_ context.Context, p *proxy.Proxy, _ string, _ time.Duration, _ io.Writer) (*proxy.GeoInfo, error) {
		if p == nil || p.Server != srv.URL {
			return nil, fmt.Errorf("looked up through %v, want the proxy %s", p, srv.URL)
		}
		return &proxy.GeoInfo{IP: "203.0.113.7", CountryISO: "DE", Timezone: "Europe/Berlin", Latitude: 52.52, Longitude: 13.4}, nil
	}))

	const seed1, seed2 = 1, 2
	language, _, region, err := fingerprint.TerritoryLocale("DE", rand.New(rand.NewPCG(seed1, seed2)).Float64())
	if err != nil {
		t.Fatal(err)
	}
	if region != "DE" {
		t.Fatalf("the draw for DE gave region %q", region)
	}
	want := language + "-" + region

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	b, err := camoufox.Launch(ctx,
		camoufox.WithExecutablePath(exe),
		camoufox.WithHeadless(true),
		camoufox.WithProxy(proxy.Proxy{Server: srv.URL}),
		camoufox.WithGeoIP(true),
		camoufox.WithRand(rand.New(rand.NewPCG(seed1, seed2))), // the locale is the first draw
	)
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	defer b.Close()
	bc, err := b.NewContext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p, err := bc.NewPage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Goto(ctx, "http://camoufox.test/"); err != nil {
		t.Fatal(err)
	}

	if got := evalString(t, ctx, p, "navigator.language"); got != want {
		t.Errorf("navigator.language = %q, want %q", got, want)
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.HasPrefix(acceptLanguage, want) {
		t.Errorf("Accept-Language = %q, want it to start with %q", acceptLanguage, want)
	}
}
