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
	//go:embed data/font-lists.json
	rawFontLists []byte
	//go:embed data/essential-fonts.json
	rawEssentialFonts []byte
	//go:embed data/launcher-constants.json
	rawLauncherConstants []byte
)

// fontList is one recorded Firefox font list with its weight. Release, on Linux
// only, is the Ubuntu release whose voices go with it.
type fontList struct {
	P       float64  `json:"p"`
	Release string   `json:"release"`
	Fonts   []string `json:"fonts"`
}

// drawSize is one count an a-la-carte unit contributes, with its weight.
type drawSize struct {
	N int     `json:"n"`
	W float64 `json:"w"`
}

// The embedded files are part of the build; one that does not parse is a
// defect the drift tests catch, not a runtime condition.
var (
	fontLists      = mustParse[map[string][]fontList](rawFontLists)
	essentialFonts = mustParse[map[string][]string](rawEssentialFonts)
	launcher       = mustParse[struct {
		Windows11MarkerFonts     []string                       `json:"windows11MarkerFonts"`
		BaselineTaskbarHeight    map[string]uint32              `json:"baselineTaskbarHeight"`
		BaselineMultiTouchPoints uint32                         `json:"baselineMultiTouchPoints"`
		WindowFrame              windowFrames                   `json:"windowFrame"`
		MacNoveltyVoices         []string                       `json:"macNoveltyVoices"`
		MacEloquenceVoices       []string                       `json:"macEloquenceVoices"`
		CachePrefs               map[string]any                 `json:"cachePrefs"`
		WindowsBehaviourPrefs    map[string]any                 `json:"windowsBehaviourPrefs"`
		GnomeLook                gnomeLook                      `json:"gnomeLook"`
		FontSizes                fontSizes                      `json:"fontSizes"`
		WindowsLook              windowsLook                    `json:"windowsLook"`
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

type gnomeLook struct {
	Prefs map[string]any `json:"prefs"`
}

// GnomeLookPrefs is launcher-constants.json's gnomeLook: what stock Firefox reads
// on Ubuntu GNOME where headless Firefox answers from stand-ins.
func GnomeLookPrefs() map[string]any { return maps.Clone(launcher.GnomeLook.Prefs) }

type fontSizes struct {
	Prefs map[string]map[string]any `json:"prefs"`
}

// FontSizePrefs is launcher-constants.json's fontSizes: the default monospace and
// Thai minimum sizes the claimed OS's build has.
func FontSizePrefs(targetOS string) map[string]any {
	return maps.Clone(launcher.FontSizes.Prefs[osKey(targetOS)])
}

type windowsLook struct {
	Prefs          map[string]any `json:"prefs"`
	Windows10Prefs map[string]any `json:"windows10Prefs"`
}

// WindowsLookPrefs is launcher-constants.json's windowsLook: what stock Firefox
// reads on Windows 11, or on Windows 10, where a Linux host answers its own way.
func WindowsLookPrefs(windows11 bool) map[string]any {
	prefs := maps.Clone(launcher.WindowsLook.Prefs)
	if !windows11 {
		maps.Copy(prefs, launcher.WindowsLook.Windows10Prefs)
	}
	return prefs
}

func mustParse[T any](raw []byte) T {
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		panic("fingerprint: embedded data: " + err.Error())
	}
	return v
}
