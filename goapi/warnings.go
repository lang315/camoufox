package camoufox

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// warningTexts are python/src/camoufox/warnings.yml's leak warnings, as JSON:
// generated from it and checked by ci/tests/test_goapi_warnings_data.py.
//
//go:embed data/warnings.json
var rawWarningTexts []byte

var warningTexts = func() map[string]string {
	var texts map[string]string
	if err := json.Unmarshal(rawWarningTexts, &texts); err != nil {
		panic(err) // part of the build, checked by its drift test
	}
	return texts
}()

// warnKeptIncoherent is utils.py warn_kept_incoherent: a warning for each
// coherence violation the launch left in place because the caller set the
// values involved. WithIKnowWhatImDoing does not silence it.
func warnKeptIncoherent(w io.Writer, found []fingerprint.Violation) {
	for _, v := range found {
		if len(v.Kept) > 0 {
			keys := strings.Join(v.Kept, ", ")
			emitLeakWarnings(w, []string{strings.NewReplacer("{keys}", keys, "{detail}", v.Detail).
				Replace(warningTexts["caller_value_incoherent"])})
		}
	}
}

// leakWarnings returns detection-risk warnings for the resolved launch
// configuration. It mirrors the LeakWarning surface in python/src/camoufox
// (_warnings.py). The one goapi currently lacked: a proxy set without
// geolocation spoofing leaks the host timezone and locale, which a site can
// cross-check against the proxy's egress region and flag as inconsistent.
//
// Presets carry no timezone, so the generator cannot supply one as a default
// without fabricating a value that may contradict the proxy — the correct fix
// is to warn, not to guess. Callers close the leak with WithGeoIP(true) or by
// setting Config.Timezone / Config.Locale* explicitly.
func leakWarnings(cfg *config.Config, hasProxy, geoIPEnabled, canvasCovered bool) []string {
	var w []string
	if cfg == nil {
		return w
	}
	noTZ := cfg.Timezone == ""
	noLocale := cfg.LocaleAll == "" && cfg.LocaleLanguage == ""
	if hasProxy && !geoIPEnabled && noTZ && noLocale {
		w = append(w, "proxy set without geolocation spoofing: the host timezone and locale "+
			"leak and can be cross-checked against the proxy's egress region. Enable "+
			"WithGeoIP(true) or set Config.Timezone / Config.Locale* explicitly.")
	}
	if canvasCovered {
		w = append(w, "canvas and WebGL readback return random data, as privacy.resistFingerprinting "+
			"does in LibreWolf, Tor Browser and Mullvad Browser. Stock Firefox does not do this, so "+
			"the browser reads as a privacy-hardened Firefox. It is on because the identity claims "+
			"another OS or GPU than this machine's, whose canvas would show the real one. Pass "+
			"WithCanvasPlaceholder(false) to read the host's canvas with the fork's seeded noise instead.")
	}
	return w
}

// firefoxVersionWarning is Python's ff_version LeakWarning, for a version the
// caller pinned with WithFirefoxVersion instead of the build's own.
const firefoxVersionWarning = "spoofing the Firefox version will likely lead to detection: the " +
	"browser's engine still answers as its own version. Leave WithFirefoxVersion unset to claim " +
	"the launched build's version, or launch an older Camoufox build instead."

// customFingerprintWarning is Python's custom_fingerprint LeakWarning, for an
// identity the caller built with WithFingerprint.
const customFingerprintWarning = "passing your own fingerprint is not recommended: identities are " +
	"generated within Camoufox from WithOS and the display."

// ipv6ElsewhereWarning is Python's ipv6_elsewhere LeakWarning.
const ipv6ElsewhereWarning = "this machine's IPv6 address geolocates somewhere other than the IPv4 address " +
	"the identity was drawn from, so the browser behaves as on an IPv4-only network and sites that only " +
	"have an IPv6 address will not load. A VPN that tunnels only IPv4 is the usual cause. Use a proxy, or " +
	"route IPv6 through the VPN as well."

// emitLeakWarnings writes each warning to w. Warnings are always surfaced —
// a leak warning suppressed by default is useless.
func emitLeakWarnings(w io.Writer, warnings []string) {
	for _, msg := range warnings {
		fmt.Fprintf(w, "camoufox: LEAK WARNING: %s\n", msg)
	}
}
