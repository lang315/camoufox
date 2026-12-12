package camoufox

import (
	_ "embed"
	"encoding/json"
	"errors"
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
			printLeak(w, strings.NewReplacer("{keys}", keys, "{detail}", v.Detail).
				Replace(leakWarning("caller_value_incoherent").text()))
		}
	}
}

// leakWarning is a warnings.yml key.
type leakWarning string

// unsilenced are the warnings WithIKnowWhatImDoing does not silence. Every
// other one ends with how to silence it: launch_options passes its
// i_know_what_im_doing, False by default, and LeakWarning.warn then adds the hint.
var unsilenced = map[leakWarning]bool{"proxy_without_geoip": true, "caller_value_incoherent": true}

// goapiNames turns the Python keyword arguments warnings.yml names into
// goapi's options.
var goapiNames = strings.NewReplacer(
	"`i_know_what_im_doing=True`", "`WithIKnowWhatImDoing()`",
	"i_know_what_im_doing", "WithIKnowWhatImDoing()",
	"`geoip=True`", "`WithGeoIP(true)`",
	"`geoip=False`", "`WithGeoIP(false)`",
	"`canvas_noise=False`", "`WithCanvasPlaceholder(false)`",
	"`os`", "`WithOS`",
	"exclude_addons", "`WithExcludeAddons`",
)

// goapiTexts replace the warnings.yml texts whose advice names an option
// goapi does not have: a locale parameter or screen constraints.
var goapiTexts = map[leakWarning]string{
	"locale": "Setting the locale in the config by hand is not recommended. A locale that does not " +
		"match your IP can lead to detection; `WithGeoIP(true)` draws one from your IP's country.",
	"geolocation": "Please use `WithGeoIP(true)` instead of setting your geolocation or timezone manually. " +
		"This can lead to detection if your target geolocation does not match your IP. " +
		"Pass `WithGeoIP(true)` or `WithGeoIPAddress(\"123.45.67.89\")` to let Camoufox populate this data for you.",
	"viewport": "Manually setting screen & window properties is not recommended. Screen dimensions are " +
		"randomly generated within Camoufox based on the provided `WithOS` and `WithDisplay`.",
	"custom_fingerprint": "Passing your own fingerprint is not recommended. Fingerprints are automatically " +
		"generated within Camoufox based on the provided `WithOS` and `WithDisplay`.",
}

// text is the warning as goapi prints it, after its "LeakWarning: " prefix.
func (l leakWarning) text() string {
	text, ok := goapiTexts[l]
	if !ok {
		text = goapiNames.Replace(warningTexts[string(l)])
	}
	if !unsilenced[l] {
		text += goapiNames.Replace("\nIf this is intentional, pass `i_know_what_im_doing=True`.")
	}
	return text
}

// manualConfigWarnings is utils.py warn_manual_config: the values the caller
// set in cfg that Camoufox draws itself.
func manualConfigWarnings(cfg *config.Config) ([]leakWarning, error) {
	var w []leakWarning
	var err error
	add := func(key leakWarning, names ...string) {
		set, e := fingerprint.DomainSet(cfg, names...)
		err = errors.Join(err, e)
		if set {
			w = append(w, key)
		}
	}
	add("locale", "navigator.language", "headers.Accept-Language", "locale:")
	add("geolocation", "geolocation:", "timezone")
	add("header-ua", "headers.User-Agent")
	add("navigator", "navigator.")
	add("max_touch_points", "navigator.maxTouchPoints")
	if cfg.InstantAnimations != nil && *cfg.InstantAnimations || cfg.Extra["instantAnimations"] == true {
		w = append(w, "instant_animations")
	}
	add("viewport", "screen.", "window.", "document.body.")
	return w, err
}

// blockingWarnings is what launch_options warns about for the blocking options.
func blockingWarnings(lc *launchConfig) []leakWarning {
	var w []leakWarning
	if lc.blockImages {
		w = append(w, "block_images")
	}
	if lc.disableCOOP {
		w = append(w, "disable_coop")
	}
	if lc.blockWebGL {
		w = append(w, "block_webgl")
	}
	return w
}

// launchWarnings is the rest of what launch_options warns about once the
// identity is drawn. A proxy with no spoofed position leaks the host's
// timezone and locale against the proxy's region; Python skips a proxy on
// localhost.
func launchWarnings(cfg *config.Config, p *proxy.Proxy, canvasCovered bool) []leakWarning {
	var w []leakWarning
	located := cfg.GeolocationLatitude != nil && cfg.GeolocationLongitude != nil
	if p != nil && !located && !strings.Contains(p.Server, "localhost") {
		w = append(w, "proxy_without_geoip")
	}
	if canvasCovered {
		w = append(w, "canvas_noise")
	}
	return w
}

// emitLeakWarnings writes each warning to w. Warnings are always surfaced: a
// leak warning suppressed by default is useless.
func emitLeakWarnings(w io.Writer, warnings ...leakWarning) {
	for _, l := range warnings {
		printLeak(w, l.text())
	}
}

// leakPrefix starts each warning, as Python's warnings name LeakWarning.
const leakPrefix = "camoufox: LeakWarning: "

func printLeak(w io.Writer, text string) { fmt.Fprint(w, leakPrefix, text, "\n") }
