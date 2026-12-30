package camoufox

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// #885: a caller's user agent naming another Firefox than the build's is kept,
// with a warning naming both. A drawn one, WithFirefoxVersion's included, and a
// build whose version cannot be read print nothing.
func TestCallerUserAgentOfAnotherFirefox(t *testing.T) {
	t.Cleanup(SetHostGPU("", ""))
	ua := func(major string) string {
		return "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:" + major + ".0) Gecko/20100101 Firefox/" + major + ".0"
	}
	build := plannedBuild(t) // Version=159.0
	unversioned := plannedBuild(t)
	if err := os.Remove(filepath.Join(filepath.Dir(unversioned), "application.ini")); err != nil {
		t.Fatal(err)
	}
	const ffWarning = "Spoofing the Firefox version"
	plan := func(exe string, opts ...Option) (*launchPlan, string) {
		lc := newLaunchConfig(append([]Option{WithExecutablePath(exe), WithHeadless(true), WithEnv("PATH=/usr/bin"),
			WithOS("macos")}, opts...)...)
		var warn strings.Builder
		p, err := planLaunch(context.Background(), lc, "macos", &warn)
		if err != nil {
			t.Fatal(err)
		}
		return p, warn.String()
	}
	for key, cfg := range map[string]*config.Config{
		"navigator.userAgent": {NavigatorUserAgent: ua("150")},
		"headers.User-Agent":  {HeadersUserAgent: ua("150")},
	} {
		p, warn := plan(build, WithConfig(cfg), WithIKnowWhatImDoing())
		if got := p.cfg.NavigatorUserAgent + p.cfg.HeadersUserAgent; !strings.Contains(got, "Firefox/150.0") {
			t.Errorf("%s: not kept: %q", key, got)
		}
		for _, want := range []string{"LEAK: config sets " + key, "Firefox 150", "Firefox 159"} {
			if !strings.Contains(warn, want) {
				t.Errorf("%s: warnings lack %q:\n%s", key, want, warn)
			}
		}
	}
	silent := func(name, warn string) {
		if strings.Contains(warn, "the user agent claims Firefox") {
			t.Errorf("%s: warned:\n%s", name, warn)
		}
	}
	_, warn := plan(build, WithConfig(&config.Config{NavigatorUserAgent: ua("159"), HeadersUserAgent: ua("159")}))
	silent("the build's Firefox", warn)
	_, warn = plan(build)
	silent("a drawn launch", warn)
	p, warn := plan(build, WithFirefoxVersion("150"))
	silent("WithFirefoxVersion", warn)
	if !strings.Contains(p.cfg.NavigatorUserAgent, "Firefox/150.0") || !strings.Contains(warn, ffWarning) {
		t.Errorf("WithFirefoxVersion: userAgent %q, warnings:\n%s", p.cfg.NavigatorUserAgent, warn)
	}
	p, warn = plan(unversioned, WithFirefoxVersion("159"), WithConfig(&config.Config{NavigatorUserAgent: ua("150")}))
	silent("an unreadable version", warn)
	if p.cfg.NavigatorUserAgent != ua("150") {
		t.Errorf("unreadable version: userAgent %q", p.cfg.NavigatorUserAgent)
	}
}
