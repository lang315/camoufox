package camoufox

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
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
			fmt.Fprint(w, leakPrefix, strings.NewReplacer("{keys}", keys, "{detail}", v.Detail).
				Replace(leakWarning{key: "caller_value_incoherent"}.text()), "\n")
		}
	}
}

// leakWarning is a warnings.yml key. hint adds how to silence it, as Python's
// LeakWarning.warn(key, False) does; LeakWarning.warn(key) does not.
type leakWarning struct {
	key  string
	hint bool
}

// goapiNames turns the Python keyword arguments warnings.yml names into
// goapi's options.
var goapiNames = strings.NewReplacer(
	"`i_know_what_im_doing=True`", "`WithIKnowWhatImDoing()`",
	"i_know_what_im_doing", "WithIKnowWhatImDoing()",
	"`geoip=True`", "`WithGeoIP(true)`",
	"`canvas_noise=False`", "`WithCanvasPlaceholder(false)`",
	"`os`", "`WithOS`",
)

// goapiTexts replace the warnings.yml texts whose advice names an option
// goapi does not have: a locale parameter, a target IP for geoip, or screen
// constraints.
var goapiTexts = map[string]string{
	"locale": "Setting the locale in the config by hand is not recommended. A locale that does not " +
		"match your IP can lead to detection; `WithGeoIP(true)` draws one from your IP's country.",
	"geolocation": "Please use `WithGeoIP(true)` instead of setting your geolocation or timezone manually. " +
		"This can lead to detection if your target geolocation does not match your IP.",
	"viewport": "Manually setting screen & window properties is not recommended. Screen dimensions are " +
		"randomly generated within Camoufox based on the provided `WithOS` and `WithDisplay`.",
	"custom_fingerprint": "Passing your own fingerprint is not recommended. Fingerprints are automatically " +
		"generated within Camoufox based on the provided `WithOS` and `WithDisplay`.",
}

// text is the warning as goapi prints it, after its "LeakWarning: " prefix.
func (l leakWarning) text() string {
	text, ok := goapiTexts[l.key]
	if !ok {
		text = goapiNames.Replace(warningTexts[l.key])
	}
	if l.hint {
		text += goapiNames.Replace("\nIf this is intentional, pass `i_know_what_im_doing=True`.")
	}
	return text
}

// manualConfigWarnings is utils.py warn_manual_config: the values the caller
// set in cfg that Camoufox draws itself.
func manualConfigWarnings(cfg *config.Config) ([]leakWarning, error) {
	keys, err := fingerprint.CallerKeys(cfg)
	if err != nil {
		return nil, err
	}
	set := func(names ...string) bool {
		for _, name := range names {
			if strings.HasSuffix(name, ".") || strings.HasSuffix(name, ":") {
				for k := range keys {
					if strings.HasPrefix(k, name) {
						return true
					}
				}
			} else if keys[name] {
				return true
			}
		}
		return false
	}
	var w []leakWarning
	add := func(on bool, key string) {
		if on {
			w = append(w, leakWarning{key, true})
		}
	}
	add(set("navigator.language", "headers.Accept-Language", "locale:"), "locale")
	add(set("geolocation:", "timezone"), "geolocation")
	add(set("headers.User-Agent"), "header-ua")
	add(set("navigator."), "navigator")
	add(set("navigator.maxTouchPoints"), "max_touch_points")
	add(cfg.InstantAnimations != nil && *cfg.InstantAnimations || cfg.Extra["instantAnimations"] == true, "instant_animations")
	add(set("screen.", "window.", "document.body."), "viewport")
	return w, nil
}

// launchWarnings is the rest of what launch_options warns about once the
// identity is drawn. A proxy with no spoofed position leaks the host's
// timezone and locale against the proxy's region; Python skips a proxy on
// localhost, and i_know_what_im_doing does not silence it.
func launchWarnings(cfg *config.Config, p *proxy.Proxy, canvasCovered bool) []leakWarning {
	var w []leakWarning
	located := cfg.GeolocationLatitude != nil && cfg.GeolocationLongitude != nil
	if p != nil && !located && !strings.Contains(p.Server, "localhost") {
		w = append(w, leakWarning{key: "proxy_without_geoip"})
	}
	if canvasCovered {
		w = append(w, leakWarning{key: "canvas_noise"})
	}
	return w
}

// leakPrefix starts each warning, as Python's warnings name LeakWarning.
const leakPrefix = "camoufox: LeakWarning: "

// emitLeakWarnings writes each warning to w, as Python's LeakWarning reads.
// Warnings are always surfaced: a leak warning suppressed by default is useless.
func emitLeakWarnings(w io.Writer, warnings ...leakWarning) {
	for _, l := range warnings {
		fmt.Fprint(w, leakPrefix, l.text(), "\n")
	}
}
