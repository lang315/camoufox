package fingerprint

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"regexp"
	"strings"

	"github.com/lang315/camoufox/goapi/internal/errs"
	"github.com/lang315/camoufox/goapi/pkg/config"
)

// fpgen.json is pythonlib's fpgen.yml as JSON, checked against it by
// ci/tests/test_goapi_fpgen_map.py.
//
//go:embed data/fpgen.json
var rawFpgenMap []byte

// Fingerprint is an fpgen fingerprint, what Python's launch_options takes as
// `fingerprint`: the navigator, screen, window and headers objects fpgen
// generates, as decoded from JSON.
type Fingerprint map[string]any

var fpgenFirefoxVersionRE = regexp.MustCompile(`1[0-9]{2}\.0`)

// desktopFirefoxUA is the user agent desktop Firefox sends. It stands in for
// Python's ua-parser check that the family is "Firefox": Firefox for Android
// sends its version as the Gecko token, and a fork appends its own product.
var desktopFirefoxUA = regexp.MustCompile(`^Mozilla/5\.0 \([^()]*\) Gecko/20100101 Firefox/\d+\.\d+$`)

// CheckFirefox is utils.py check_custom_fingerprint's refusal: an identity
// from another browser contradicts the engine that answers the page.
func (fp Fingerprint) CheckFirefox() error {
	nav, _ := fp["navigator"].(map[string]any)
	ua, _ := nav["userAgent"].(string)
	if !desktopFirefoxUA.MatchString(ua) || strings.Contains(ua, "Android") || strings.Contains(ua, "Mobile") {
		return errs.Tag(errs.NonFirefoxFingerprint, fmt.Errorf("fingerprint: user agent %q is not desktop Firefox; a fingerprint from another "+
			"browser WILL lead to detection. If this is intentional, pass WithIKnowWhatImDoing", ua))
	}
	return nil
}

// applyFingerprint is fingerprints.py from_fpgen merged into cfg: the keys
// fpgen.yml maps, then window.screenY. A key the caller set is kept, as
// merge_into does.
func applyFingerprint(cfg *config.Config, fp Fingerprint, ffVersion string, rng *rand.Rand) error {
	var mapping map[string]any
	if err := json.Unmarshal(rawFpgenMap, &mapping); err != nil {
		return fmt.Errorf("fingerprint: parse fpgen.json: %w", err)
	}
	keys := map[string]any{}
	castToProperties(keys, mapping, fp, ffVersion)
	setScreenY(keys, fp, rng)
	// from_fpgen: appVersion comes from the fingerprint's own user agent, not
	// from the value fpgen recorded beside it.
	if ua, _ := keys["navigator.userAgent"].(string); appVersionFromUserAgent(ua) != "" {
		keys["navigator.appVersion"] = appVersionFromUserAgent(ua)
	}

	raw, err := cfg.Marshal()
	if err != nil {
		return err
	}
	var set map[string]json.RawMessage
	if err := json.Unmarshal(raw, &set); err != nil {
		return err
	}
	for k := range set {
		delete(keys, k)
	}
	add, err := json.Marshal(keys)
	if err != nil {
		return err
	}
	// Unmarshalling into cfg writes only the keys present, so the rest stays.
	if err := config.Overlay(add, cfg); err != nil {
		return fmt.Errorf("fingerprint: fpgen fingerprint: %w", err)
	}
	return nil
}

// castToProperties is fingerprints.py _cast_to_properties.
func castToProperties(out map[string]any, mapping map[string]any, fp map[string]any, ffVersion string) {
	for key, data := range fp {
		if falsy(data) {
			continue
		}
		switch target := mapping[key].(type) {
		case map[string]any:
			if sub, ok := data.(map[string]any); ok {
				castToProperties(out, target, sub, ffVersion)
			}
		case string:
			if _, ok := data.(map[string]any); ok {
				continue
			}
			// fpgen carries a header as the list of values seen for it: one is
			// the header itself, more than one is ambiguous.
			if list, ok := data.([]any); ok {
				s, isString := list[0].(string)
				if len(list) != 1 || !isString {
					continue
				}
				data = s
			}
			if n, ok := data.(float64); ok && strings.HasPrefix(target, "screen.") && n < 0 && n == math.Trunc(n) {
				data = 0.0
			}
			if s, ok := data.(string); ok && ffVersion != "" {
				data = rewriteFirefoxVersion(s, ffVersion)
			}
			out[target] = data
		}
	}
}

// rewriteFirefoxVersion replaces each "1NN.0" not touching another digit, as
// the (?<!\d)(1[0-9]{2})(\.0)(?!\d) substitution in _cast_to_properties does.
func rewriteFirefoxVersion(s, ffVersion string) string {
	var b strings.Builder
	last := 0
	for _, m := range fpgenFirefoxVersionRE.FindAllStringIndex(s, -1) {
		if (m[0] > 0 && isDigit(s[m[0]-1])) || (m[1] < len(s) && isDigit(s[m[1]])) {
			continue
		}
		b.WriteString(s[last:m[0]])
		b.WriteString(ffVersion + ".0")
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

// falsy is Python's `not data` for a value decoded from JSON.
func falsy(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case bool:
		return !x
	case float64:
		return x == 0
	case string:
		return x == ""
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

// setScreenY is fingerprints.py handle_screenXY.
func setScreenY(keys map[string]any, fp Fingerprint, rng *rand.Rand) {
	if _, ok := keys["window.screenY"]; ok {
		return
	}
	screen, _ := fp["screen"].(map[string]any)
	window, _ := fp["window"].(map[string]any)
	screenX, _ := window["screenX"].(float64)
	if screenX == 0 {
		keys["window.screenX"], keys["window.screenY"] = 0.0, 0.0
		return
	}
	if screenX >= -50 && screenX <= 50 && screenX == math.Trunc(screenX) {
		keys["window.screenY"] = screenX
		return
	}
	availHeight, _ := screen["availHeight"].(float64)
	outerHeight, _ := window["outerHeight"].(float64)
	switch y := int(availHeight) - int(outerHeight); {
	case y == 0:
		keys["window.screenY"] = 0.0
	case y > 0:
		keys["window.screenY"] = float64(rng.IntN(y))
	default:
		keys["window.screenY"] = float64(y + rng.IntN(-y))
	}
}

// fingerprintOS is utils.py determine_ua_os for the fingerprint's user agent,
// in the vocabulary of Options.OS.
func fingerprintOS(ua string) (string, error) {
	switch {
	case strings.Contains(ua, "Macintosh"):
		return "macos", nil
	case strings.Contains(ua, "Windows"):
		return "windows", nil
	case strings.Contains(ua, "Linux") || strings.Contains(ua, "X11"):
		return "linux", nil
	}
	return "", fmt.Errorf("fingerprint: could not determine the OS from user agent %q", ua)
}

// TargetOS is utils.py get_target_os: the OS of the user agent the identity
// ends up with, whatever the source's platform says. Like determine_ua_os,
// anything that is neither Windows nor Macintosh is Linux; an empty user agent
// is the host's.
func TargetOS(ua, hostOS string) string {
	switch {
	case ua == "":
		return hostOS
	case strings.Contains(ua, "Windows"):
		return "windows"
	case strings.Contains(ua, "Macintosh"):
		return "macos"
	default:
		return "linux"
	}
}

// applySource writes the identity's device onto cfg: the fingerprint, the
// caller's preset, or a drawn preset. It returns the identity's OS and the
// devicePixelRatio its screen size is CSS pixels for (0: not recorded). A
// fingerprint brings no GPU: fpgen.yml maps none, and DrawGPU draws it.
func applySource(cfg *config.Config, pf *presetsFile, opts Options, rng *rand.Rand) (string, float64, error) {
	if opts.Fingerprint == nil {
		preset := opts.Preset
		if preset == nil {
			var err error
			if preset, err = pickPreset(pf, opts.OS, rng, opts.OneOf); err != nil {
				return "", 0, err
			}
		}
		if preset.Navigator.emptyUserAgent {
			return "", 0, errEmptyUserAgent
		}
		applyPreset(cfg, preset, opts.FirefoxVersion)
		return TargetOS(cfg.NavigatorUserAgent, opts.HostOS), preset.Screen.DevicePixelRatio, nil
	}
	if err := applyFingerprint(cfg, opts.Fingerprint, opts.FirefoxVersion, rng); err != nil {
		return "", 0, err
	}
	targetOS := opts.HostOS // utils.py get_target_os: no user agent is the host's OS
	if cfg.NavigatorUserAgent != "" {
		var err error
		if targetOS, err = fingerprintOS(cfg.NavigatorUserAgent); err != nil {
			return "", 0, err
		}
	}
	return targetOS, 0, nil
}
