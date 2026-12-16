// Package fingerprint generates Firefox fingerprints for Camoufox.
// It is a focused port of python/src/camoufox/fingerprints.py covering
// the subset Camoufox actually uses: preset selection, font/voice
// subset sampling, and seed generation. Its data files are embedded so the
// binary is self-contained; the ones pythonlib also ships are byte-identical
// copies (data_drift_test.go).
package fingerprint

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

//go:embed data/fingerprint-presets.json
var rawPresets []byte

// The presets recorded on Firefox 150, which fingerprints.py draws from for
// Firefox PRESETS_V150_MIN_FF and later (_select_presets_file).
//
//go:embed data/fingerprint-presets-v150.json
var rawPresetsV150 []byte

const presetsV150MinFirefox = 149

//go:embed data/fonts.json
var rawFonts []byte

// Preset is a real fingerprint sample bundled with the library.
// Shape mirrors fingerprint-presets.json entries.
type Preset struct {
	Navigator    PresetNavigator `json:"navigator"`
	Screen       PresetScreen    `json:"screen"`
	WebGL        PresetWebGL     `json:"webgl"`
	Timezone     string          `json:"timezone,omitempty"`
	Fonts        []string        `json:"fonts,omitempty"`
	SpeechVoices []string        `json:"speechVoices,omitempty"`
}

type PresetNavigator struct {
	UserAgent           string `json:"userAgent,omitempty"`
	Platform            string `json:"platform,omitempty"`
	Oscpu               string `json:"oscpu,omitempty"`
	HardwareConcurrency int    `json:"hardwareConcurrency,omitempty"`
	MaxTouchPoints      *int   `json:"maxTouchPoints,omitempty"`
	emptyUserAgent      bool
}

// UnmarshalJSON notes a userAgent the preset sets to "", which the field alone
// reads as unset.
func (n *PresetNavigator) UnmarshalJSON(data []byte) error {
	type plain PresetNavigator
	var p struct {
		plain
		UserAgent *string `json:"userAgent"`
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	*n = PresetNavigator(p.plain)
	if p.UserAgent != nil {
		n.UserAgent, n.emptyUserAgent = *p.UserAgent, *p.UserAgent == ""
	}
	return nil
}

type PresetScreen struct {
	Width       int `json:"width,omitempty"`
	Height      int `json:"height,omitempty"`
	AvailWidth  int `json:"availWidth,omitempty"`
	AvailHeight int `json:"availHeight,omitempty"`
	ColorDepth  int `json:"colorDepth,omitempty"`
	PixelDepth  int `json:"pixelDepth,omitempty"`
	// The ratio the screen size is CSS pixels for.
	DevicePixelRatio float64 `json:"devicePixelRatio,omitempty"`
}

type PresetWebGL struct {
	UnmaskedVendor   string `json:"unmaskedVendor,omitempty"`
	UnmaskedRenderer string `json:"unmaskedRenderer,omitempty"`
}

type presetsFile struct {
	GeneratedAt string              `json:"generated_at"`
	Version     json.RawMessage     `json:"version"`
	Presets     map[string][]Preset `json:"presets"`
}

var cachedFonts map[string][]string

func parsePresets(raw []byte) func() (*presetsFile, error) {
	return sync.OnceValues(func() (*presetsFile, error) {
		var p presetsFile
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("fingerprint: parse presets: %w", err)
		}
		return &p, nil
	})
}

var originalPresets, v150Presets = parsePresets(rawPresets), parsePresets(rawPresetsV150)

// loadPresets returns the bundle for Firefox ffVersion, as _select_presets_file
// picks it: the v150 one from presetsV150MinFirefox, the original below and for
// a version it cannot read.
func loadPresets(ffVersion string) (*presetsFile, error) {
	major, _, _ := strings.Cut(ffVersion, ".")
	if n, _ := strconv.Atoi(strings.TrimSpace(major)); n >= presetsV150MinFirefox {
		return v150Presets()
	}
	return originalPresets()
}

func loadFonts() (map[string][]string, error) {
	if cachedFonts != nil {
		return cachedFonts, nil
	}
	var f map[string][]string
	if err := json.Unmarshal(rawFonts, &f); err != nil {
		return nil, fmt.Errorf("fingerprint: parse fonts: %w", err)
	}
	cachedFonts = f
	return cachedFonts, nil
}

// osKey converts long OS names to the short keys used in fonts.json
// and voices.json ("mac"/"win"/"lin").
func osKey(targetOS string) string {
	switch targetOS {
	case "macos", "mac":
		return "mac"
	case "windows", "win":
		return "win"
	case "linux", "lin":
		return "lin"
	default:
		return "mac"
	}
}

// OSKey is the short name ("mac", "win", "lin") fpgen's GPU records and
// Python's OS_KEYS use for an OS.
func OSKey(targetOS string) string { return osKey(targetOS) }

// presetKey converts short OS keys to the long form used in
// fingerprint-presets.json ("macos"/"windows"/"linux").
func presetKey(targetOS string) string {
	switch targetOS {
	case "macos", "mac":
		return "macos"
	case "windows", "win":
		return "windows"
	case "linux", "lin":
		return "linux"
	default:
		return "macos"
	}
}
