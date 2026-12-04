package camoufox_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// #551, end to end: a geoip launch through a proxy whose exit IP is in Germany
// draws a German locale, and the page and the server both see it. The proxy is
// local: it answers the ip-api lookup that proxy.Resolve sends through it, and
// serves the page. Without the geoip locale the browser reports en-US, so the
// region DE cannot come from anywhere else.
func TestGeoIPLocaleReachesThePageAndTheServer(t *testing.T) {
	exe := browserBinary(t)
	var (
		mu             sync.Mutex
		acceptLanguage string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Host {
		case "ip-api.com":
			fmt.Fprint(w, `{"status":"success","countryCode":"DE","timezone":"Europe/Berlin","lat":52.52,"lon":13.4,"query":"203.0.113.7"}`)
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

	const seed1, seed2 = 1, 2
	language, _, region, err := fingerprint.TerritoryLocale("DE", rand.New(rand.NewPCG(seed1, seed2)).Float64())
	if err != nil {
		t.Fatal(err)
	}
	want := language + "-" + region

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	b, err := camoufox.Launch(ctx,
		camoufox.WithExecutablePath(exe),
		camoufox.WithHeadless(os.Getenv("CAMOUFOX_HEADLESS") == "1"),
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

	if region != "DE" {
		t.Fatalf("the draw for DE gave region %q", region)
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
