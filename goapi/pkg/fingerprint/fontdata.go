package fingerprint

import (
	_ "embed"
	"encoding/json"
	"maps"
	"slices"
)

// Copies of pythonlib's data files, kept byte-identical by data_drift_test.go,
// so the two launchers draw from one source (#185).
var (
	//go:embed data/font-bases.json
	rawFontBases []byte
	//go:embed data/font-groups.json
	rawFontGroups []byte
	//go:embed data/essential-fonts.json
	rawEssentialFonts []byte
	//go:embed data/launcher-constants.json
	rawLauncherConstants []byte
)

// fontBase is one OS version's whole default font set, drawn by weight.
type fontBase struct {
	ID     string   `json:"id"`
	Weight float64  `json:"weight"`
	Fonts  []string `json:"fonts"`
}

// drawSize is one count an a-la-carte unit contributes, with its weight.
type drawSize struct {
	N int     `json:"n"`
	W float64 `json:"w"`
}

// fontUnit is one addition (an Office install, a language pack), drawn at its
// own measured probability. An "alacarte" unit contributes Sizes of its members.
type fontUnit struct {
	Kind           string     `json:"kind"`
	Prob           float64    `json:"prob"`
	Fonts          []string   `json:"fonts"`
	RequiresLocale string     `json:"requiresLocale"`
	Sizes          []drawSize `json:"sizes"`
}

// The embedded files are part of the build; one that does not parse is a
// defect the drift tests catch, not a runtime condition.
var (
	fontBases      = mustParse[map[string][]fontBase](rawFontBases)
	fontUnits      = mustParse[map[string][]fontUnit](rawFontGroups)
	essentialFonts = mustParse[map[string][]string](rawEssentialFonts)
	launcher       = mustParse[struct {
		MarkerFonts              map[string][]string            `json:"markerFonts"`
		Windows11MarkerFonts     []string                       `json:"windows11MarkerFonts"`
		BaselineTaskbarHeight    map[string]uint32              `json:"baselineTaskbarHeight"`
		BaselineMultiTouchPoints uint32                         `json:"baselineMultiTouchPoints"`
		WindowFrame              windowFrames                   `json:"windowFrame"`
		MacNoveltyVoices         []string                       `json:"macNoveltyVoices"`
		MacEloquenceVoices       []string                       `json:"macEloquenceVoices"`
		CachePrefs               map[string]any                 `json:"cachePrefs"`
		WindowsBehaviourPrefs    map[string]any                 `json:"windowsBehaviourPrefs"`
		PlausibleCoreCounts      []uint32                       `json:"plausibleCoreCounts"`
		MinDesktopScreenWidth    uint32                         `json:"minDesktopScreenWidth"`
		AppleSiliconCores        []float64                      `json:"appleSiliconCores"`
		AppleSiliconPanels       map[string][][2]float64        `json:"appleSiliconPanels"`
		IntelMacIgpCores         []float64                      `json:"intelMacIgpCores"`
		IntelMacDgpuExtraCores   []float64                      `json:"intelMacDgpuExtraCores"`
		PlausibleDpr             map[string][]float64           `json:"plausibleDpr"`
		CPUManufacturers         map[string]map[string][]string `json:"cpuManufacturers"`
		IntelOnlyCoreCounts      []float64                      `json:"intelOnlyCoreCounts"`
		X86IntelShare            float64                        `json:"x86IntelShare"`
		CPUIdentityPref          map[string]uint32              `json:"cpuIdentityPref"`
	}](rawLauncherConstants)
)

// PresentsWindows11 reports whether a Windows font list presents Windows 11: it
// holds one of launcher-constants.json's windows11MarkerFonts, or is empty, as
// utils.py decides it.
func PresentsWindows11(fonts []string) bool {
	return len(fonts) == 0 || slices.ContainsFunc(fonts, func(f string) bool {
		return slices.Contains(launcher.Windows11MarkerFonts, f)
	})
}

// CachePrefs is launcher-constants.json's cachePrefs: what keeps previous pages
// and requests cached.
func CachePrefs() map[string]any { return maps.Clone(launcher.CachePrefs) }

// WindowsBehaviourPrefs is launcher-constants.json's windowsBehaviourPrefs: what
// stock Windows Firefox answers where another host's build answers its own way.
func WindowsBehaviourPrefs() map[string]any { return maps.Clone(launcher.WindowsBehaviourPrefs) }

func mustParse[T any](raw []byte) T {
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		panic("fingerprint: embedded data: " + err.Error())
	}
	return v
}
