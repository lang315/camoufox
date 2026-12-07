package camoufox

import (
	"bytes"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// TestProxyWarnsUnlessPositioned is launch_options' proxy_without_geoip
// condition: a proxy off localhost with no spoofed position.
func TestProxyWarnsUnlessPositioned(t *testing.T) {
	remote := &proxy.Proxy{Server: "http://proxy.example:8080"}
	positioned := &config.Config{GeolocationLatitude: config.Float64(10.5), GeolocationLongitude: config.Float64(20.25)}
	for _, c := range []struct {
		name  string
		cfg   *config.Config
		proxy *proxy.Proxy
		warns bool
	}{
		{"proxy, nothing spoofed", &config.Config{}, remote, true},
		{"proxy, only a timezone", &config.Config{Timezone: "Europe/Paris"}, remote, true},
		{"proxy, a position", positioned, remote, false},
		{"proxy on localhost", &config.Config{}, &proxy.Proxy{Server: "http://localhost:8080"}, false},
		{"no proxy", &config.Config{}, nil, false},
	} {
		w := launchWarnings(c.cfg, c.proxy, false)
		if got := len(w) == 1 && w[0].key == "proxy_without_geoip"; got != c.warns {
			t.Errorf("%s: warnings %v, want proxy_without_geoip %v", c.name, w, c.warns)
		}
	}
}

func TestEmitLeakWarnings(t *testing.T) {
	var buf bytes.Buffer
	emitLeakWarnings(&buf, leakWarning{"header-ua", true})
	want := "camoufox: LeakWarning: Do not set the header.User-Agent manually. Camoufox will generate a " +
		"User-Agent for you.\nIf this is intentional, pass `WithIKnowWhatImDoing()`.\n"
	if got := buf.String(); got != want {
		t.Errorf("emitted %q, want %q", got, want)
	}
}
