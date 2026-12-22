package fingerprint

import (
	"regexp"
	"strings"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

var uaOSBlock = regexp.MustCompile(`^Mozilla/5\.0 \(([^)]*)\)`)

// appVersionFromUserAgent is the appVersion Firefox reports for a browser
// sending this user agent: "5.0 (<OS tokens>)", without the architecture, the
// Gecko revision or the Windows build number. Empty when the UA is unreadable.
// Mirrors _app_version_from_user_agent in python/src/camoufox/fingerprints.py.
func appVersionFromUserAgent(ua string) string {
	m := uaOSBlock.FindStringSubmatch(ua)
	if m == nil {
		return ""
	}
	var kept []string
	for _, tok := range strings.Split(m[1], ";") {
		tok = strings.TrimSpace(tok)
		switch {
		case strings.HasPrefix(tok, "rv:"),
			tok == "Win64", tok == "x64", tok == "Mobile", tok == "Tablet",
			strings.HasPrefix(tok, "Linux "),
			strings.HasPrefix(tok, "Intel Mac OS X"):
			continue
		case strings.HasPrefix(tok, "Windows"):
			tok = "Windows"
		}
		kept = append(kept, tok)
	}
	if len(kept) == 0 {
		return ""
	}
	return "5.0 (" + strings.Join(kept, "; ") + ")"
}

// setAppVersion derives navigator.appVersion from the user agent of the source
// that brought it: left unset it falls through to the host's value and
// contradicts the identity's OS.
func setAppVersion(cfg *config.Config, ua string) {
	if cfg.NavigatorAppVersion == "" && !cfg.Has("navigator.appVersion") {
		cfg.NavigatorAppVersion = appVersionFromUserAgent(ua)
	}
}

// PresentUbuntuFirefox makes a drawn Linux identity Ubuntu's Firefox, whose
// fonts and voices it has: fingerprints.py present_ubuntu_firefox. Call it after
// every seeded draw, because IdentitySeed hashes the user agent.
func PresentUbuntuFirefox(cfg *config.Config) {
	ua := strings.Replace(cfg.NavigatorUserAgent, "(X11; Linux x86_64;", "(X11; Ubuntu; Linux x86_64;", 1)
	if ua != cfg.NavigatorUserAgent {
		cfg.NavigatorUserAgent = ua
		cfg.NavigatorAppVersion = appVersionFromUserAgent(ua)
	}
}
