package fingerprint

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

func TestAppVersionFromUserAgent(t *testing.T) {
	cases := []struct{ ua, want string }{
		{"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:152.0) Gecko/20100101 Firefox/152.0", "5.0 (Windows)"},
		{"Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:152.0) Gecko/20100101 Firefox/152.0", "5.0 (Macintosh)"},
		{"Mozilla/5.0 (X11; Linux x86_64; rv:152.0) Gecko/20100101 Firefox/152.0", "5.0 (X11)"},
		{"Mozilla/5.0 (X11; Ubuntu; Linux x86_64; rv:152.0) Gecko/20100101 Firefox/152.0", "5.0 (X11; Ubuntu)"},
		{"Mozilla/5.0 (Android 16; Mobile; rv:152.0) Gecko/152.0 Firefox/152.0", "5.0 (Android 16)"},
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) Gecko/20100101", "5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X)"},
		{"not a user agent", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := appVersionFromUserAgent(c.ua); got != c.want {
			t.Errorf("appVersionFromUserAgent(%q) = %q, want %q", c.ua, got, c.want)
		}
	}
}

func TestGenerateSetsAppVersionFromUserAgent(t *testing.T) {
	for _, osName := range []string{"windows", "macos", "linux"} {
		cfg := &config.Config{}
		if err := Generate(cfg, Options{OS: osName, Rand: rand.New(rand.NewPCG(1, 2))}); err != nil {
			t.Fatalf("%s: generate: %v", osName, err)
		}
		want := appVersionFromUserAgent(cfg.NavigatorUserAgent)
		if want == "" || cfg.NavigatorAppVersion != want {
			t.Errorf("%s: appVersion %q, want %q from UA %q", osName, cfg.NavigatorAppVersion, want, cfg.NavigatorUserAgent)
		}
	}
}

func TestGenerateKeepsACallersAppVersion(t *testing.T) {
	cfg := &config.Config{NavigatorAppVersion: "5.0 (Mine)"}
	if err := Generate(cfg, Options{OS: "linux", Rand: rand.New(rand.NewPCG(1, 2))}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cfg.NavigatorAppVersion, "5.0 (Mine") {
		t.Errorf("caller's appVersion overwritten: %q", cfg.NavigatorAppVersion)
	}
}
