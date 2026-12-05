package camoufox_test

import (
	"context"
	"regexp"
	"testing"
	"time"

	camoufox "github.com/lang315/camoufox/goapi"
)

// #574, end to end: a launch with default options claims the Firefox it runs.
// getInfo's version is the build's own ("Firefox/" + AppConstants.MOZ_APP_VERSION_DISPLAY),
// which the identity's config cannot reach.
func TestUserAgentClaimsTheBrowsersFirefoxVersion(t *testing.T) {
	exe := browserBinary(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	b, err := camoufox.Launch(ctx, camoufox.WithExecutablePath(exe), camoufox.WithHeadless(true))
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	defer b.Close()
	firefox := regexp.MustCompile(`Firefox/(\d+)`)
	info := firefox.FindStringSubmatch(b.Info().Version) // "Firefox/" + MOZ_APP_VERSION_DISPLAY
	if info == nil {
		t.Fatalf("getInfo version %q names no Firefox major version", b.Info().Version)
	}
	want := info[1]
	bc, err := b.NewContext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	p, err := bc.NewPage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ua, err := p.Evaluate(ctx, "navigator.userAgent")
	if err != nil {
		t.Fatal(err)
	}
	s, ok := ua.(string)
	if !ok {
		t.Fatalf("navigator.userAgent = %#v, want a string", ua)
	}
	if m := firefox.FindStringSubmatch(s); m == nil || m[1] != want {
		t.Errorf("navigator.userAgent %q, want Firefox/%s.0 (getInfo version %q)", ua, want, b.Info().Version)
	}
}
