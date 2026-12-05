package camoufox_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	camoufox "github.com/lang315/camoufox/goapi"
	"github.com/lang315/camoufox/goapi/pkg/config"
)

// The page's own script asks, because evaluate is not the page's call (#385),
// and writes the first answer into the DOM, which the isolated world can read.
const positionPage = `<!doctype html><title></title><p id="position"></p><script>
const done = v => { document.getElementById("position").textContent ||= v; };
setTimeout(done, 15000, "no callback");
navigator.geolocation.getCurrentPosition(
  p => done(p.coords.latitude + "," + p.coords.longitude),
  e => done("error " + e.code + " " + e.message),
  {timeout: 10000});
</script>`

// #552, end to end: a spoofed position makes permissions.query say "granted",
// and doNotTrack / globalPrivacyControl set in the config reach the getters and
// the DNT and Sec-GPC headers. Without the prefs the browser answers "prompt",
// "unspecified" and sends neither header. The GPC getter answers from the config
// key itself (navigator-spoofing.patch), so only Sec-GPC proves its pref.
// #572: the page also gets that position, on a host that denies location too.
func TestConfigPrefsReachThePageAndTheServer(t *testing.T) {
	exe := browserBinary(t)
	var (
		mu      sync.Mutex
		headers http.Header
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			mu.Lock()
			headers = r.Header.Clone()
			mu.Unlock()
		}
		if r.URL.Path == "/position" {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, positionPage)
			return
		}
		fmt.Fprint(w, "<!doctype html><title></title>")
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	b, err := camoufox.Launch(ctx,
		camoufox.WithExecutablePath(exe),
		camoufox.WithHeadless(true),
		camoufox.WithConfig(&config.Config{
			GeolocationLatitude:           config.Float64(52.52),
			GeolocationLongitude:          config.Float64(13.4),
			NavigatorDoNotTrack:           "1",
			NavigatorGlobalPrivacyControl: config.Bool(true),
		}),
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
	if err := p.Goto(ctx, srv.URL+"/"); err != nil {
		t.Fatal(err)
	}

	state := evalString(t, ctx, p, `navigator.permissions.query({name: "geolocation"}).then(s => s.state)`)
	if state != "granted" {
		t.Errorf(`permissions.query({name: "geolocation"}) = %q, want "granted"`, state)
	}
	if got := evalString(t, ctx, p, "String(navigator.doNotTrack)"); got != "1" {
		t.Errorf("navigator.doNotTrack = %q, want \"1\"", got)
	}
	if !evalBool(t, ctx, p, "navigator.globalPrivacyControl === true") {
		t.Error("navigator.globalPrivacyControl is not true")
	}
	mu.Lock()
	if headers.Get("DNT") != "1" || headers.Get("Sec-GPC") != "1" {
		t.Errorf("DNT = %q, Sec-GPC = %q; want both \"1\"", headers.Get("DNT"), headers.Get("Sec-GPC"))
	}
	mu.Unlock()

	if err := p.Goto(ctx, srv.URL+"/position"); err != nil {
		t.Fatal(err)
	}
	// The deadline is the test's own: where the OS denies location the page's
	// timer did not fire either (#572).
	if _, err := p.WaitFor(ctx, "#position:not(:empty)", camoufox.WaitForOptions{Timeout: 20 * time.Second}); err != nil {
		t.Fatalf("the page wrote no answer to getCurrentPosition: %v", err)
	}
	if got := evalString(t, ctx, p, `document.getElementById("position").textContent`); got != "52.52,13.4" {
		t.Errorf("getCurrentPosition = %q, want \"52.52,13.4\"", got)
	}
}
