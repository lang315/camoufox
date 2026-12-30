package camoufox

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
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

var firefoxMajor = regexp.MustCompile(`Firefox/(\d+)`)

// warnOtherFirefox is utils.py warn_other_firefox: a user agent the caller set
// that names another Firefox than the one that runs. Not a coherence rule:
// WithFirefoxVersion rewrites the drawn user agent on purpose, so only the
// caller's own keys are read (#885).
func warnOtherFirefox(w io.Writer, cfg *config.Config, caller map[string]bool, exe string) {
	var keys, majors []string
	for _, ua := range [][2]string{{"navigator.userAgent", cfg.NavigatorUserAgent}, {"headers.User-Agent", cfg.HeadersUserAgent}} {
		if m := firefoxMajor.FindStringSubmatch(ua[1]); m != nil && caller[ua[0]] {
			keys, majors = append(keys, ua[0]), append(majors, m[1])
		}
	}
	if keys == nil {
		return
	}
	running, err := buildFirefoxVersion(exe)
	if err != nil {
		return // WithFirefoxVersion launches a build whose version cannot be read.
	}
	var kept, claimed []string
	for i, key := range keys {
		if majors[i] != running {
			kept, claimed = append(kept, key), append(claimed, majors[i])
		}
	}
	slices.Sort(claimed)
	warnKeptIncoherent(w, []fingerprint.Violation{{
		Rule: "firefox-version",
		Detail: fmt.Sprintf("the user agent claims Firefox %s, and the browser that runs is Firefox %s",
			strings.Join(slices.Compact(claimed), ", "), running),
		Kept: kept,
	}})
}

// warnAppleSiliconOverHost is fingerprints.warn_apple_silicon_over_host: an
// Apple Silicon Mac has 8 cores at the least, so on a smaller host it claims
// more than a page measures (#711). gpuDrawn: nothing named or claimed the
// identity's GPU, so an x86 CPU can still be asked for.
func warnAppleSiliconOverHost(w io.Writer, cfg *config.Config, targetOS string, caller map[string]bool, gpuDrawn bool, usable int) {
	claimed := cfg.NavigatorHardwareConcurrency
	if fingerprint.OSKey(targetOS) != "mac" || cfg.CPUArch != "arm" || caller["navigator.hardwareConcurrency"] ||
		claimed == nil || usable < 1 || int(*claimed) <= usable {
		return
	}
	hint := ""
	// Below the table's floor an x86 identity claims more than the host has too.
	if gpuDrawn && usable >= fingerprint.LowestCoreCount() {
		hint = " " + goapiNames.Replace(warningTexts["apple_silicon_cores_x86"])
	}
	printLeak(w, strings.NewReplacer("{claimed}", fmt.Sprint(*claimed), "{usable}", fmt.Sprint(usable), "{hint}", hint).
		Replace(leakWarning("apple_silicon_cores").text()))
}

// leakWarning is a warnings.yml key.
type leakWarning string

// unsilenced are the warnings WithIKnowWhatImDoing does not silence. Every
// other one ends with how to silence it: launch_options passes its
// i_know_what_im_doing, False by default, and LeakWarning.warn then adds the hint.
var unsilenced = map[leakWarning]bool{"proxy_without_geoip": true, "caller_value_incoherent": true, "no_region": true, "gpu_software_rendering": true, "headless_gpu_not_named": true, "headless_gpu_draws_in_software": true, "cpu_pin_failed": true}

// goapiNames turns the Python keyword arguments warnings.yml names into
// goapi's options.
var goapiNames = strings.NewReplacer(
	"headless=\"virtual-gpu\"", "WithVirtualGPU",
	"`require_gpu=True`", "`WithRequireGPU(true)`",
	"`i_know_what_im_doing=True`", "`WithIKnowWhatImDoing()`",
	"i_know_what_im_doing", "WithIKnowWhatImDoing()",
	"`geoip=True`", "`WithGeoIP(true)`",
	"`geoip=False`", "`WithGeoIP(false)`",
	"`canvas_noise=False`", "`WithCanvasPlaceholder(false)`",
	"`cpu={'arch': 'x86'}`", "`WithCPU(fingerprint.CPU{Arch: \"x86\"})`",
	"`gpu`", "`WithGPU`",
	"`os`", "`WithOS`",
	"`screen`", "`WithScreen`",
	"`ublock=True`", "`WithUBlock()`",
	"the `locale` parameter in Camoufox", "`WithLocale`",
)

// goapiTexts replace the warnings.yml texts that goapiNames cannot turn into
// goapi's options.
var goapiTexts = map[leakWarning]string{
	"geolocation": "Please use `WithGeoIP(true)` instead of setting your geolocation or timezone manually. " +
		"This can lead to detection if your target geolocation does not match your IP. " +
		"Pass `WithGeoIP(true)` or `WithGeoIPAddress(\"123.45.67.89\")` to let Camoufox populate this data for you.",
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
	if cfg.InstantAnimations != nil && *cfg.InstantAnimations {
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
