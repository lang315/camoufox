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

// #552, end to end: a spoofed position makes permissions.query say "granted",
// and doNotTrack / globalPrivacyControl set in the config reach the getters and
// the DNT and Sec-GPC headers. Stock Firefox answers "prompt", "unspecified",
// false and sends neither header, so each check differs without the prefs.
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

	// Evaluate does not await a promise: the query's answer goes to the title.
	if _, err := p.Evaluate(ctx, `navigator.permissions.query({name: "geolocation"}).then(s => { document.title = s.state; }), 0`); err != nil {
		t.Fatal(err)
	}
	state := ""
	for deadline := time.Now().Add(10 * time.Second); state == "" && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		state = evalString(t, ctx, p, "document.title")
	}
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
	defer mu.Unlock()
	if headers.Get("DNT") != "1" || headers.Get("Sec-GPC") != "1" {
		t.Errorf("DNT = %q, Sec-GPC = %q; want both \"1\"", headers.Get("DNT"), headers.Get("Sec-GPC"))
	}
}
