package fingerprint

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/lang315/camoufox/goapi/pkg/config"
)

// The whole-identity checks of python/src/camoufox/coherence.py, rule for rule:
// an identity assembled from separately drawn parts can be a machine that never
// existed, so every identity is checked, repaired where a correct value is
// determined, and reported where none is. The rules run on the config as the
// browser receives it, a map, as Python's do, so each one reads like its
// original; ci/tests/test_goapi_coherence_vectors.py holds the two to the same
// results.

// Violation is an invariant the identity breaks.
type Violation struct {
	Rule   string
	Detail string
	// Kept are the caller's own keys the repair would have changed, and which
	// were kept as passed instead. Empty when nothing of the caller's is involved.
	Kept []string
}

type identity map[string]any

var (
	appleSiliconCores  = sortedCopy(launcher.AppleSiliconCores)
	intelMacIgpCores   = launcher.IntelMacIgpCores
	intelMacDgpuCores  = append(slices.Clone(intelMacIgpCores), launcher.IntelMacDgpuExtraCores...)
	appleSiliconPanels = panels(launcher.AppleSiliconPanels)
)

// Constants coherence.py states in code rather than in launcher-constants.json.
const (
	maxPlausibleTouchPoints = 10
	browserChromeHeight     = 86
	modernFloorWidth        = 1366 // fingerprints.py MODERN_SCREEN_FLOOR
	modernFloorHeight       = 768
	macFloorWidth           = 1280 // fingerprints.py MAC_SCREEN_FLOOR
	macFloorHeight          = 800
)

var (
	plausibleColorDepth = []float64{24, 30}
	notAMacGPU          = []string{"ANGLE", "llvmpipe"}
	cpuArches           = []string{"x86", "arm"}
	intelIGPUs          = []string{"Intel(R) HD Graphics, or similar", "Intel(R) HD Graphics 400, or similar",
		"Intel(R) HD Graphics Direct3D11", "Intel(R) HD Graphics 400 Direct3D11"}
	amdIGPUs = []string{"Radeon HD 3200 Graphics"}
	// ARM GPUs and the SoC makers that ship them.
	armGPUs = []struct {
		marker string
		makers []string
	}{
		{"Apple M", []string{"apple"}},
		{"Apple GPU", []string{"apple"}},
		{"Adreno", []string{"qualcomm"}},
		{"V3D", []string{"broadcom"}},
		{"VideoCore", []string{"broadcom"}},
		{"Mali", []string{"rockchip", "mediatek", "amlogic", "allwinner"}},
		{"Immortalis", []string{"mediatek"}},
		{"Tegra", []string{"nvidia"}},
	}
	// The CSS geometry a ratio scales: device pixels / devicePixelRatio.
	cssGeometryKeys = []string{
		"screen.width", "screen.height", "screen.availWidth", "screen.availHeight",
		"screen.availLeft", "screen.availTop",
		"window.outerWidth", "window.outerHeight", "window.innerWidth", "window.innerHeight",
		"window.screenX", "window.screenY",
	}
)

type rule struct {
	name    string
	check   func(c identity, targetOS string) string // "" when the identity holds
	repair  func(c identity, targetOS string)        // nil where no correct value is determined
	adjusts []string                                 // keys the repair only keeps consistent
	names   []string                                 // with no repair: the caller's keys among these are reported
}

var rules = []rule{
	{name: "apple-silicon-cores", check: checkAppleSiliconCores, repair: repairAppleSiliconCores},
	{name: "gpu-matches-os", check: checkGPUMatchesOS},
	{name: "intel-mac-hardware", check: checkIntelMacHardware},
	{name: "color-depth", check: checkColorDepth, repair: repairColorDepth},
	{name: "pixel-depth", check: checkPixelDepth, repair: repairPixelDepth},
	{name: "touch-points", check: checkTouchPoints, repair: repairTouchPoints},
	{name: "device-pixel-ratio", check: checkDevicePixelRatio, repair: func(c identity, os string) { repairDevicePixelRatio(c, os, 0) }, adjusts: cssGeometryKeys},
	{name: "window-chrome", check: checkWindowChrome, repair: repairWindowChrome},
	{name: "screen-shape", check: checkScreenShape},
	{name: "avail-bounds", check: checkAvailBounds, repair: repairAvailBounds},
	{name: "arch-agreement", check: checkArchAgreement},
	{name: "ua-matches-platform", check: checkUAPlatform, names: []string{"navigator.platform", "navigator.userAgent"}},
	{name: "cpu-matches-hardware", check: checkCPU, repair: repairCPU},
}

// ValidateCoherence is coherence.validate: every invariant the identity breaks.
// targetOS is "macos", "windows" or "linux".
func ValidateCoherence(cfg *config.Config, targetOS string) ([]Violation, error) {
	c, err := identityOf(cfg)
	if err != nil {
		return nil, err
	}
	return validate(c, osKey(targetOS)), nil
}

// ApplyCoherence is coherence.apply: it repairs what is determined and returns
// what is left. A repair that would change a key in keep, the keys the caller
// set, is not made; its violation names those keys in Kept.
func ApplyCoherence(cfg *config.Config, targetOS string, keep map[string]bool) ([]Violation, error) {
	return edit(cfg, func(c identity) []Violation { return apply(c, osKey(targetOS), keep) })
}

// DropIncoherentSourceValues is coherence.drop_incoherent_source_values: it
// discards a GPU the source supplied that this identity cannot have, so another
// can be drawn. A GPU the caller set (a key in keep) is reported instead.
func DropIncoherentSourceValues(cfg *config.Config, targetOS string, keep map[string]bool) ([]Violation, error) {
	return edit(cfg, func(c identity) []Violation { return dropIncoherentSourceValues(c, osKey(targetOS), keep) })
}

// CallerKeys are the keys a config sets, as utils.py's _caller_keys.
func CallerKeys(cfg *config.Config) (map[string]bool, error) {
	c, err := identityOf(cfg)
	if err != nil {
		return nil, err
	}
	keys := make(map[string]bool, len(c))
	for k := range c {
		keys[k] = true
	}
	return keys, nil
}

// repairSourceScreen is launch_options' repair of the screen a source brought,
// before the identity is bounded: a fingerprint's devicePixelRatio that no
// display mode of the OS offers is a browser zoom folded into the ratio, which
// shrank every CSS size, so it moves to opts.DevPixelsPerPx or else the nearest
// display mode with the geometry rescaled (a pref that is no display mode is not
// claimed: the browser reports its own); a screen no desktop reports
// (portrait, or a phone's) turns landscape and is lifted to the modern floor,
// as a drawn fingerprint's netbook-era screen is. A preset's screen is
// otherwise a real device's. The caller's own screen is never passed here.
func repairSourceScreen(cfg *config.Config, opts Options, targetOS string) error {
	osName := osKey(targetOS)
	_, err := edit(cfg, func(c identity) []Violation {
		if opts.Fingerprint != nil {
			window, _ := opts.Fingerprint["window"].(map[string]any)
			drawn := window["devicePixelRatio"]
			if _, set := c["window.devicePixelRatio"]; !set && isZoomedRatio(drawn, osName) {
				c["window.devicePixelRatio"], _ = number(drawn)
				repairDevicePixelRatio(c, osName, opts.DevPixelsPerPx)
			}
		}
		if checkScreenShape(c, "") != "" {
			repairScreenOrientation(c)
			raiseScreenToModernFloor(c, osName)
		} else if opts.Fingerprint != nil {
			raiseScreenToModernFloor(c, osName)
		}
		return nil
	})
	return err
}

// identityOf is the config as the browser receives it.
func identityOf(cfg *config.Config) (identity, error) {
	raw, err := cfg.Marshal()
	if err != nil {
		return nil, err
	}
	var c identity
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	return c, nil
}

// edit runs f on cfg's identity and writes the keys it changed back to cfg.
func edit(cfg *config.Config, f func(identity) []Violation) ([]Violation, error) {
	c, err := identityOf(cfg)
	if err != nil {
		return nil, err
	}
	before := maps.Clone(c)
	found := f(c)
	changed := map[string]any{}
	for k := range keysOf(before, c) {
		after, set := c[k]
		if _, was := before[k]; was == set && reflect.DeepEqual(before[k], after) {
			continue
		}
		switch _, text := before[k].(string); {
		case set:
			changed[k] = after
		case text:
			changed[k] = ""
		default:
			changed[k] = nil
		}
		delete(cfg.Extra, k)
	}
	if len(changed) == 0 {
		return found, nil
	}
	raw, err := json.Marshal(changed)
	if err == nil {
		err = config.Overlay(raw, cfg)
	}
	if err != nil {
		return nil, fmt.Errorf("fingerprint: write the coherent identity back: %w", err)
	}
	if got, err := identityOf(cfg); err != nil || !reflect.DeepEqual(got, c) {
		return nil, fmt.Errorf("fingerprint: config cannot hold the coherent identity %v", changed)
	}
	return found, nil
}

func validate(c identity, targetOS string) []Violation {
	var found []Violation
	for _, r := range rules {
		if detail := r.check(c, targetOS); detail != "" {
			found = append(found, Violation{Rule: r.name, Detail: detail})
		}
	}
	return found
}

func apply(c identity, targetOS string, keep map[string]bool) []Violation {
	kept := map[string][]string{}
	for _, r := range rules {
		if r.check(c, targetOS) == "" {
			continue
		}
		if r.repair == nil {
			for _, k := range r.names {
				if keep[k] {
					kept[r.name] = append(kept[r.name], k)
				}
			}
			continue
		}
		repaired := maps.Clone(c)
		r.repair(repaired, targetOS)
		if slices.ContainsFunc(r.adjusts, func(k string) bool { return keep[k] }) {
			for _, k := range r.adjusts {
				if v, ok := c[k]; ok {
					repaired[k] = v
				} else {
					delete(repaired, k)
				}
			}
		}
		if blocked := changedKeys(c, repaired, keep); len(blocked) > 0 {
			kept[r.name] = blocked
			continue
		}
		clear(c)
		maps.Copy(c, repaired)
	}
	found := validate(c, targetOS)
	for i := range found {
		found[i].Kept = kept[found[i].Rule]
	}
	return found
}

func dropIncoherentSourceValues(c identity, targetOS string, keep map[string]bool) []Violation {
	renderer := rendererOf(c)
	if renderer == "" {
		return nil
	}
	var name string
	switch {
	case !gpuFitsOS(renderer, targetOS):
		name = "gpu-matches-os"
	case checkIntelMacHardware(c, targetOS) != "":
		name = "intel-mac-hardware"
	case gpuCoresMisfit(renderer, targetOS, c["navigator.hardwareConcurrency"]) != "":
		name = "cpu-matches-hardware"
	default:
		return nil
	}
	gpuKeys := map[string]bool{"webGl:renderer": keep["webGl:renderer"], "webGl:vendor": keep["webGl:vendor"]}
	if kept := changedKeys(c, identity{}, gpuKeys); len(kept) > 0 {
		return []Violation{{name, fmt.Sprintf("%s does not fit this %s identity", PyRepr(renderer), targetOS), kept}}
	}
	delete(c, "webGl:renderer")
	delete(c, "webGl:vendor")
	return []Violation{{Rule: name, Detail: fmt.Sprintf("dropped %s for a %s identity", PyRepr(renderer), targetOS)}}
}

// changedKeys are the keys in keep whose presence or value differs, sorted.
func changedKeys(before, after identity, keep map[string]bool) []string {
	var out []string
	for k, on := range keep {
		_, was := before[k]
		_, is := after[k]
		if on && (was != is || !reflect.DeepEqual(before[k], after[k])) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func rendererOf(c identity) string {
	r, _ := c["webGl:renderer"].(string)
	return r
}

func isAppleSilicon(c identity) bool { return strings.Contains(rendererOf(c), "Apple M") }

func checkAppleSiliconCores(c identity, _ string) string {
	if !isAppleSilicon(c) {
		return ""
	}
	if cores, ok := integer(c["navigator.hardwareConcurrency"]); ok && !slices.Contains(appleSiliconCores, cores) {
		return fmt.Sprintf("%s with hardwareConcurrency %s; Apple Silicon starts at 8", PyRepr(rendererOf(c)), pyStr(cores))
	}
	return ""
}

func repairAppleSiliconCores(c identity, _ string) {
	cores, ok := integer(c["navigator.hardwareConcurrency"])
	if !ok {
		return
	}
	// Snap DOWN to a count Apple ships: a page times workers and measures the
	// cores, and the browser can be pinned below the host's count, never above.
	// Below 8 there is no lower Apple count.
	c["navigator.hardwareConcurrency"] = float64(FitCoreCount(uint32(cores), "mac", "", "arm"))
}

// coresFitOS is coherence.cores_fit_os: whether some machine running targetOS
// reports this count. A Mac is Apple Silicon or one of Intel's.
func coresFitOS(cores int, targetOS string) bool {
	n := float64(cores)
	return osKey(targetOS) != "mac" || slices.Contains(appleSiliconCores, n) || slices.Contains(intelMacDgpuCores, n)
}

// FitCoreCount is coherence.fit_core_count: cores, or the next lower count this
// machine has (#717), and its lowest where it has none as low: Apple Silicon
// starts at 8. renderer and arch are "" while unknown.
func FitCoreCount(cores uint32, targetOS, renderer, arch string) uint32 {
	key := osKey(targetOS)
	apple := strings.Contains(renderer, "Apple M") || (key == "mac" && arch == "arm")
	has := func(count int) bool {
		n := float64(count)
		switch {
		case apple:
			return slices.Contains(appleSiliconCores, n)
		case key == "mac" && arch == "x86" && renderer == "":
			return slices.Contains(intelMacDgpuCores, n)
		}
		return coresFitOS(count, key) && gpuFitsMachine(renderer, key, n, nil, nil)
	}
	// A lower count is one the Mac tables hold, never 21 because 22 is Intel's alone.
	var lower, lowest int
	counts := append(append([]float64{float64(cores)}, appleSiliconCores...), intelMacDgpuCores...)
	for _, c := range counts {
		n := int(c)
		if !has(n) {
			continue
		}
		if n <= int(cores) {
			lower = max(lower, n)
		}
		if lowest == 0 || n < lowest {
			lowest = n
		}
	}
	if lower == 0 {
		return uint32(lowest)
	}
	return uint32(lower)
}

// gpuFitsOS is coherence.gpu_fits_os: whether the OS can report this renderer.
func gpuFitsOS(renderer, targetOS string) bool {
	switch {
	case renderer == "":
		return true
	case targetOS == "mac":
		return !slices.ContainsFunc(notAMacGPU, func(bad string) bool { return strings.Contains(renderer, bad) })
	case targetOS == "win":
		return strings.HasPrefix(renderer, "ANGLE")
	case targetOS == "lin":
		return !strings.Contains(renderer, "ANGLE") && !strings.Contains(renderer, "Apple M")
	}
	return true
}

func intelMacMisfit(renderer string, cores, width, height any) string {
	if renderer == "" || strings.Contains(renderer, "Apple M") {
		return ""
	}
	allowed := intelMacDgpuCores
	if strings.Contains(renderer, "Intel") {
		allowed = intelMacIgpCores
	}
	if n, ok := integer(cores); ok && !slices.Contains(allowed, n) {
		return fmt.Sprintf("%s with hardwareConcurrency %s; no Intel Mac with that GPU reports it", PyRepr(renderer), pyStr(n))
	}
	w, wok := number(width)
	h, hok := number(height)
	if wok && hok && slices.Contains(appleSiliconPanels, [2]float64{w, h}) {
		return fmt.Sprintf("%s behind a %sx%s panel, which only Apple Silicon Macs have", PyRepr(renderer), pyStr(w), pyStr(h))
	}
	return ""
}

func gpuCoresMisfit(renderer, targetOS string, cores any) string {
	vendor := gpuCPUVendor(renderer, targetOS)
	if by := coresCPUVendor(cores); vendor != "" && by != "" && by != vendor {
		return fmt.Sprintf("%s with hardwareConcurrency %s, which only an Intel CPU reports", PyRepr(renderer), pyStr(cores))
	}
	return ""
}

// gpuFitsMachine is coherence.gpu_fits_machine: whether a machine with this
// GPU has these cores and this screen.
func gpuFitsMachine(renderer, targetOS string, cores, width, height any) bool {
	return gpuCoresMisfit(renderer, targetOS, cores) == "" &&
		(targetOS != "mac" || intelMacMisfit(renderer, cores, width, height) == "")
}

func checkIntelMacHardware(c identity, targetOS string) string {
	if targetOS != "mac" {
		return ""
	}
	return intelMacMisfit(rendererOf(c), c["navigator.hardwareConcurrency"], c["screen.width"], c["screen.height"])
}

func checkGPUMatchesOS(c identity, targetOS string) string {
	renderer := rendererOf(c)
	if renderer == "" || gpuFitsOS(renderer, targetOS) {
		return ""
	}
	switch targetOS {
	case "mac":
		return fmt.Sprintf("macOS identity with %s, which no Mac reports", PyRepr(renderer))
	case "win":
		return fmt.Sprintf("Windows identity with %s; Firefox on Windows renders through ANGLE", PyRepr(renderer))
	}
	return fmt.Sprintf("Linux identity with %s", PyRepr(renderer))
}

func checkColorDepth(c identity, targetOS string) string {
	depth, set := c["screen.colorDepth"]
	if !set || depth == nil {
		return ""
	}
	if n, ok := number(depth); !ok || !slices.Contains(plausibleColorDepth, n) {
		return fmt.Sprintf("screen.colorDepth %s; Firefox reports 24 or 30", pyStr(depth))
	}
	if n, _ := number(depth); targetOS == "mac" && isAppleSilicon(c) && n != 30 {
		return fmt.Sprintf("Apple Silicon Mac with colorDepth %s; deep colour is the macOS default", pyStr(depth))
	}
	return ""
}

func repairColorDepth(c identity, targetOS string) {
	if targetOS == "mac" && isAppleSilicon(c) {
		c["screen.colorDepth"] = 30.0
	} else if n, ok := number(c["screen.colorDepth"]); !ok || !slices.Contains(plausibleColorDepth, n) {
		c["screen.colorDepth"] = 24.0
	}
	if _, set := c["screen.pixelDepth"]; !set {
		c["screen.pixelDepth"] = c["screen.colorDepth"]
	}
}

func colorDepthOf(c identity) any {
	if v, set := c["screen.colorDepth"]; set {
		return v
	}
	return 24.0
}

func checkPixelDepth(c identity, _ string) string {
	// pixelDepth is the same number in every browser that reports both.
	pixel := c["screen.pixelDepth"]
	color := colorDepthOf(c)
	if pixel != nil && !reflect.DeepEqual(pixel, color) {
		return fmt.Sprintf("screen.pixelDepth %s differs from colorDepth %s", pyStr(pixel), pyStr(color))
	}
	return ""
}

func repairPixelDepth(c identity, _ string) { c["screen.pixelDepth"] = colorDepthOf(c) }

func checkTouchPoints(c identity, targetOS string) string {
	touch := c["navigator.maxTouchPoints"]
	if touch == nil {
		return ""
	}
	if n, ok := integer(touch); !ok || n < 0 || n > maxPlausibleTouchPoints {
		return fmt.Sprintf("navigator.maxTouchPoints %s; a digitiser reports at most %d", pyStr(touch), maxPlausibleTouchPoints)
	}
	if n, _ := integer(touch); targetOS == "mac" && n != 0 {
		return fmt.Sprintf("macOS identity with maxTouchPoints %s; no Mac has a touchscreen", pyStr(touch))
	}
	return ""
}

func repairTouchPoints(c identity, targetOS string) {
	touch := c["navigator.maxTouchPoints"]
	n, ok := integer(touch)
	if targetOS == "mac" || (ok && n > maxPlausibleTouchPoints) || (touch != nil && !ok) {
		// A machine claiming 256 contacts is not a machine with a better
		// touchscreen; the value is noise, so the identity has no digitiser.
		c["navigator.maxTouchPoints"] = 0.0
	}
}

// RenderedScale is coherence.rendered_scale, the scale Gecko renders a positive
// layout.css.devPixelsPerPx at: 60 app units per CSS pixel divided by it, as
// float32, rounds to a whole number per device pixel (#749).
func RenderedScale(pref float64) float64 {
	return 60 / max(1, math.Round(float64(float32(60)/float32(pref))))
}

// displayModes are the ratios Firefox reports at each OS's display modes: 175%
// reports 60/34 (#762).
var displayModes = func() map[string][]float64 {
	modes := map[string][]float64{}
	for os, steps := range launcher.PlausibleDpr {
		for _, v := range steps {
			modes[os] = append(modes[os], RenderedScale(v))
		}
	}
	return modes
}()

// isDisplayMode reports whether a ratio renders at the scale of one of the OS's
// display modes.
func isDisplayMode(dpr float64, targetOS string) bool {
	return dpr > 0 && slices.Contains(displayModes[targetOS], RenderedScale(dpr))
}

func checkDevicePixelRatio(c identity, targetOS string) string {
	dpr := c["window.devicePixelRatio"]
	if dpr == nil {
		return ""
	}
	if len(displayModes[targetOS]) == 0 {
		return ""
	}
	n, _ := number(dpr)
	if !isDisplayMode(n, targetOS) {
		return fmt.Sprintf("window.devicePixelRatio %s is not a display mode %s offers", pyStr(dpr), targetOS)
	}
	if RenderedScale(n) != n {
		return fmt.Sprintf("window.devicePixelRatio %s is not the ratio Firefox reports for a display mode %s offers, %s",
			pyStr(dpr), targetOS, pyStr(RenderedScale(n)))
	}
	return ""
}

// isZoomedRatio is a devicePixelRatio Firefox would not report: a browser zoom,
// or a mode's nominal step (1.75) or truncated value, which renders at another
// ratio (60/34, #762).
func isZoomedRatio(dpr any, targetOS string) bool {
	n, ok := number(dpr)
	return len(displayModes[targetOS]) > 0 && ok && n > 0 &&
		!(isDisplayMode(n, targetOS) && RenderedScale(n) == n)
}

// repairDevicePixelRatio moves the ratio to target, or else the nearest display
// mode, rescaling the CSS geometry so the screen stays the display behind it. A
// target no display mode offers is left out of the config: the browser reports
// the ratio it renders at.
func repairDevicePixelRatio(c identity, targetOS string, target float64) {
	dpr, ok := number(c["window.devicePixelRatio"])
	allowed := displayModes[targetOS]
	if !ok || len(allowed) == 0 {
		return
	}
	// Nearest real scaling step, the first of two equally near: 1.818 becomes
	// 60/34 on Windows, 2 on macOS.
	step := target
	if step == 0 {
		step = allowed[0]
		for _, v := range allowed[1:] {
			if math.Abs(v-dpr) < math.Abs(step-dpr) {
				step = v
			}
		}
	}
	c["window.devicePixelRatio"] = step
	// The scraped ratio has a browser zoom folded in, which shrank every CSS
	// size by it; the display behind it keeps its device pixels.
	zoom := dpr / step
	for _, k := range cssGeometryKeys {
		if v, ok := number(c[k]); ok {
			c[k] = math.RoundToEven(v * zoom)
		}
	}
	// A ratio no display mode offers would be moved again by the device-pixel-ratio rule,
	// after the window was fitted, and grow it (#725): leave it to the browser
	if isZoomedRatio(step, targetOS) {
		delete(c, "window.devicePixelRatio")
	}
}

func checkWindowChrome(c identity, _ string) string {
	inner, _ := number(c["window.innerHeight"])
	outer, _ := number(c["window.outerHeight"])
	if inner == 0 || outer == 0 || outer-inner >= browserChromeHeight {
		return ""
	}
	return fmt.Sprintf("window.outerHeight %s - innerHeight %s = %s, less than the %dpx of chrome the window actually has; "+
		"the bottom %spx of the claimed viewport cannot receive input",
		pyStr(outer), pyStr(inner), pyStr(outer-inner), browserChromeHeight, pyStr(browserChromeHeight-(outer-inner)))
}

func repairWindowChrome(c identity, _ string) {
	inner, _ := number(c["window.innerHeight"])
	outer, _ := number(c["window.outerHeight"])
	if inner == 0 || outer == 0 {
		return
	}
	avail, _ := number(c["screen.availHeight"])
	if avail == 0 {
		avail, _ = number(c["screen.height"])
	}
	// Prefer growing the window, which keeps the viewport the identity drew.
	if avail == 0 || inner+browserChromeHeight <= avail {
		c["window.outerHeight"] = inner + browserChromeHeight
		return
	}
	// No room on the claimed screen: shrink the viewport to what the window can hold.
	c["window.innerHeight"] = max(outer-browserChromeHeight, 1)
}

func checkScreenShape(c identity, _ string) string {
	width, _ := number(c["screen.width"])
	height, _ := number(c["screen.height"])
	switch {
	case width == 0 || height == 0:
		return ""
	case height > width:
		return fmt.Sprintf("portrait screen %sx%s; desktop panels are landscape", pyStr(width), pyStr(height))
	case width < float64(launcher.MinDesktopScreenWidth):
		return fmt.Sprintf("screen %sx%s is smaller than any current desktop panel", pyStr(width), pyStr(height))
	}
	return ""
}

func checkAvailBounds(c identity, _ string) string {
	width, _ := number(c["screen.width"])
	height, _ := number(c["screen.height"])
	availW, _ := number(c["screen.availWidth"])
	availH, _ := number(c["screen.availHeight"])
	if width != 0 && availW != 0 && availW > width {
		return fmt.Sprintf("screen.availWidth %s exceeds screen.width %s", pyStr(availW), pyStr(width))
	}
	if height != 0 && availH != 0 && availH > height {
		return fmt.Sprintf("screen.availHeight %s exceeds screen.height %s", pyStr(availH), pyStr(height))
	}
	for _, e := range availEdges(c) {
		if start, extent, ok := e.runsPast(c); ok {
			return fmt.Sprintf("screen.avail%s %s + avail%s %s runs past screen.%s %s",
				e.edge, pyStr(start), e.size, pyStr(extent), strings.ToLower(e.size), pyStr(e.total))
		}
	}
	return ""
}

func repairAvailBounds(c identity, _ string) {
	width, _ := number(c["screen.width"])
	height, _ := number(c["screen.height"])
	if availW, _ := number(c["screen.availWidth"]); width != 0 && availW > width {
		c["screen.availWidth"] = width
	}
	if availH, _ := number(c["screen.availHeight"]); height != 0 && availH > height {
		c["screen.availHeight"] = height
	}
	// The area keeps its size, so its inset is a primary monitor's.
	for _, e := range availEdges(c) {
		if _, extent, ok := e.runsPast(c); ok {
			c["screen.avail"+e.edge] = e.total - extent
		}
	}
}

// availEdge is one axis of the available area against the screen's.
type availEdge struct {
	edge, size string
	total      float64
}

func availEdges(c identity) []availEdge {
	width, _ := number(c["screen.width"])
	height, _ := number(c["screen.height"])
	return []availEdge{{"Left", "Width", width}, {"Top", "Height", height}}
}

// runsPast reports whether the area ends beyond the screen, which starts at 0,0.
// A recording from a second monitor starts it at that monitor's desktop offset.
func (e availEdge) runsPast(c identity) (start, extent float64, ok bool) {
	start, _ = number(c["screen.avail"+e.edge])
	extent, _ = number(c["screen.avail"+e.size])
	return start, extent, e.total != 0 && start != 0 && extent != 0 && start+extent > e.total
}

func checkArchAgreement(c identity, _ string) string {
	ua, _ := c["navigator.userAgent"].(string)
	platform, _ := c["navigator.platform"].(string)
	oscpu, _ := c["navigator.oscpu"].(string)
	if strings.Contains(ua, "x86_64") && (strings.Contains(platform, "armv") || strings.Contains(oscpu, "armv")) {
		return fmt.Sprintf("user agent claims x86_64 while platform/oscpu say %s/%s", PyRepr(platform), PyRepr(oscpu))
	}
	return ""
}

func checkUAPlatform(c identity, _ string) string {
	ua, _ := c["navigator.userAgent"].(string)
	platform, _ := c["navigator.platform"].(string)
	if ua == "" || platform == "" || TargetOS(ua, "") == OSFromPlatform(platform) {
		return ""
	}
	return fmt.Sprintf("user agent %s beside navigator.platform %s", PyRepr(ua), PyRepr(platform))
}

// cpuOS is coherence.cpu_os: the cpuManufacturers key for an OS.
func cpuOS(targetOS string) string {
	switch targetOS {
	case "win", "windows":
		return "windows"
	case "mac", "macos":
		return "mac"
	}
	return "linux"
}

func cpuManufacturers(targetOS, arch string) []string {
	return launcher.CPUManufacturers[cpuOS(targetOS)][arch]
}

// cpuRefusal is the ValueError coherence.resolve_cpu raises for a CPU no real
// machine running targetOS has, or "".
func cpuRefusal(arch, maker *string, targetOS string) string {
	if arch != nil && !slices.Contains(cpuArches, *arch) {
		return fmt.Sprintf("cpu arch must be one of ('x86', 'arm'), not %s", PyRepr(*arch))
	}
	osName := cpuOS(targetOS)
	table := launcher.CPUManufacturers[osName]
	switch {
	case maker != nil:
		var arches []string
		for _, a := range cpuArches {
			if slices.Contains(table[a], *maker) {
				arches = append(arches, a)
			}
		}
		if len(arches) == 0 {
			var known []string
			for _, makers := range table {
				known = append(known, makers...)
			}
			slices.Sort(known)
			return fmt.Sprintf("no %s machine has a CPU made by %s; on %s it is one of %s",
				osName, PyRepr(*maker), osName, strings.Join(slices.Compact(known), ", "))
		}
		if arch != nil && !slices.Contains(arches, *arch) {
			makers := strings.Join(table[*arch], ", ")
			if makers == "" {
				makers = "nobody"
			}
			return fmt.Sprintf("no %s machine has an %s CPU made by %s; %s %s CPUs are made by %s",
				osName, *arch, PyRepr(*maker), osName, *arch, makers)
		}
	case arch != nil && len(table[*arch]) == 0:
		return fmt.Sprintf("no %s machine has an %s CPU", osName, *arch)
	}
	return ""
}

var errEmptyUserAgent = errors.New("navigator.userAgent must be a user agent string, not ''")

// RefuseEmptyIdentity is coherence.refuse_empty_identity: no browser reports an
// empty CPU architecture, maker or user agent. An unset Config field is not one;
// an empty value the caller set stays in Extra (#728).
func RefuseEmptyIdentity(cfg *config.Config) error {
	c, err := identityOf(cfg)
	if err != nil {
		return err
	}
	if c["cpu:arch"] == "" {
		return errors.New("cpu:arch must be one of ('x86', 'arm'), not ''")
	}
	if c["cpu:manufacturer"] == "" {
		return errors.New("cpu:manufacturer must name a CPU maker, not ''")
	}
	if c["navigator.userAgent"] == "" {
		return errEmptyUserAgent
	}
	return nil
}

// gpuCPU is coherence.gpu_cpu: the CPU architecture this GPU implies and the
// manufacturers it allows; "" and none when it leaves both open.
func gpuCPU(renderer, targetOS string) (string, []string) {
	if renderer == "" {
		return "", nil
	}
	for _, g := range armGPUs {
		if strings.Contains(renderer, g.marker) {
			return "arm", g.makers
		}
	}
	contains := func(names []string) bool {
		return slices.ContainsFunc(names, func(n string) bool { return strings.Contains(renderer, n) })
	}
	switch {
	case cpuOS(targetOS) == "mac", contains(intelIGPUs):
		return "x86", []string{"intel"}
	case contains(amdIGPUs):
		return "x86", []string{"amd"}
	}
	return "", nil
}

// gpuFitsCPU is coherence.gpu_fits_cpu: whether a machine with this GPU can
// have this CPU ("" for an architecture or maker left open).
func gpuFitsCPU(renderer, targetOS, arch, maker string) bool {
	byGPU, makers := gpuCPU(renderer, targetOS)
	if arch == "" && maker != "" {
		for _, a := range cpuArches {
			if slices.Contains(cpuManufacturers(targetOS, a), maker) {
				arch = a
				break
			}
		}
	}
	switch {
	case arch == "" || strings.Contains(renderer, "llvmpipe"):
		// Mesa's software renderer draws on whatever CPU the machine has.
		return true
	case byGPU == "":
		// A discrete card or an open bucket: an x86 machine.
		return arch == "x86" && cpuOS(targetOS) != "mac"
	case byGPU != arch:
		return false
	}
	return maker == "" || len(makers) == 0 || slices.Contains(makers, maker)
}

func gpuCPUVendor(renderer, targetOS string) string {
	if arch, makers := gpuCPU(renderer, targetOS); arch == "x86" && len(makers) == 1 {
		return makers[0]
	}
	return ""
}

func coresCPUVendor(cores any) string {
	if n, ok := number(cores); ok && slices.Contains(launcher.IntelOnlyCoreCounts, n) {
		return "intel"
	}
	return ""
}

func coresFitCPU(cores any, arch, maker string) bool {
	vendor := coresCPUVendor(cores)
	return !((arch == "" || arch == "x86") && maker != "" && vendor != "" && maker != vendor)
}

// hardwareCPU is coherence.hardware_cpu: the (arch, manufacturer) the GPU or,
// failing that, the core count implies.
func hardwareCPU(c identity, targetOS string) (string, string) {
	arch, makers := gpuCPU(rendererOf(c), targetOS)
	if arch == "arm" {
		if len(makers) == 1 {
			return arch, makers[0]
		}
		return arch, ""
	}
	vendor := ""
	if len(makers) > 0 {
		vendor = makers[0]
	} else if claimed, _ := c["cpu:arch"].(string); claimed != "arm" {
		// A count says nothing about an ARM CPU, so it never turns a claimed one into x86.
		vendor = coresCPUVendor(c["navigator.hardwareConcurrency"])
	}
	if vendor != "" || arch != "" {
		return "x86", vendor
	}
	return "", ""
}

func optionalString(c identity, key string) *string {
	if v, ok := c[key].(string); ok {
		return &v
	}
	return nil
}

// cpuConflict is coherence.cpu_conflict: why the claimed CPU cannot sit in this
// machine, or "". coresNote says where a contradicting core count came from.
func cpuConflict(c identity, targetOS, coresNote string) string {
	arch, maker := optionalString(c, "cpu:arch"), optionalString(c, "cpu:manufacturer")
	if arch == nil && maker == nil {
		return ""
	}
	if refusal := cpuRefusal(arch, maker, targetOS); refusal != "" {
		return refusal
	}
	a, m := "", ""
	if arch != nil {
		a = *arch
	}
	if maker != nil {
		m = *maker
	}
	claimed := strings.TrimSpace(m + " " + a)
	if renderer := rendererOf(c); renderer != "" && !gpuFitsCPU(renderer, targetOS, a, m) {
		return fmt.Sprintf("CPU %s beside %s", claimed, PyRepr(renderer))
	}
	if cores := c["navigator.hardwareConcurrency"]; !coresFitCPU(cores, a, m) {
		conflict := fmt.Sprintf("CPU %s with hardwareConcurrency %s, which only an Intel CPU reports", claimed, pyStr(cores))
		if coresNote != "" {
			conflict += ". " + coresNote
		}
		return conflict
	}
	return ""
}

func checkCPU(c identity, targetOS string) string {
	if conflict := cpuConflict(c, targetOS, ""); conflict != "" {
		return conflict
	}
	return gpuCoresMisfit(rendererOf(c), targetOS, c["navigator.hardwareConcurrency"])
}

func repairCPU(c identity, targetOS string) {
	// The GPU decides. An AMD APU's GPU beside an Intel-only core count stays
	// reported: no vendor matches both.
	arch, maker := hardwareCPU(c, targetOS)
	if arch == "" {
		arch = "x86"
	}
	c["cpu:arch"] = arch
	if maker != "" {
		c["cpu:manufacturer"] = maker
		return
	}
	if m, _ := c["cpu:manufacturer"].(string); !slices.Contains(cpuManufacturers(targetOS, arch), m) || cpuConflict(c, targetOS, "") != "" {
		delete(c, "cpu:manufacturer")
	}
}

// repairScreenOrientation is coherence.repair_screen_orientation: a portrait
// screen turned landscape, keeping the panel's own dimensions.
func repairScreenOrientation(c identity) {
	width, _ := number(c["screen.width"])
	height, _ := number(c["screen.height"])
	if width == 0 || height == 0 || height <= width {
		return
	}
	c["screen.width"], c["screen.height"] = height, width
	availW, _ := number(c["screen.availWidth"])
	availH, _ := number(c["screen.availHeight"])
	if availW != 0 && availH != 0 {
		c["screen.availWidth"], c["screen.availHeight"] = availH, availW
	}
}

// raiseScreenToModernFloor is fingerprints.py raise_screen_to_modern_floor:
// netbook-era geometry lifted to what current hardware reports, keeping the
// screen-to-available gap.
func raiseScreenToModernFloor(c identity, targetOS string) {
	sw, _ := number(c["screen.width"])
	sh, _ := number(c["screen.height"])
	floorW, floorH := float64(modernFloorWidth), float64(modernFloorHeight)
	if targetOS == "mac" {
		floorW, floorH = macFloorWidth, macFloorHeight
	}
	if sw == 0 || sh == 0 || (sw >= floorW && sh >= floorH) {
		return
	}
	aw, _ := number(c["screen.availWidth"])
	ah, _ := number(c["screen.availHeight"])
	// A Mac takes the recorded screen whole: lifting one axis alone makes a size
	// no Mac reports.
	newW, newH := max(sw, floorW), max(sh, floorH)
	if targetOS == "mac" {
		newW, newH = floorW, floorH
	}
	c["screen.width"], c["screen.height"] = newW, newH
	if aw != 0 {
		c["screen.availWidth"] = max(1, newW-max(0, sw-aw))
	}
	if ah != 0 {
		c["screen.availHeight"] = max(1, newH-max(0, sh-ah))
	}
}

func panels(byModel map[string][][2]float64) [][2]float64 {
	var out [][2]float64
	for _, sizes := range byModel {
		out = append(out, sizes...)
	}
	return out
}

func keysOf(ids ...identity) map[string]bool {
	keys := map[string]bool{}
	for _, m := range ids {
		for k := range m {
			keys[k] = true
		}
	}
	return keys
}

func sortedCopy(v []float64) []float64 {
	out := slices.Clone(v)
	slices.Sort(out)
	return out
}

// number is a JSON number of the identity; Python's int and float alike.
func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	}
	return 0, false
}

// integer is a number Python holds as an int.
func integer(v any) (float64, bool) {
	n, ok := number(v)
	return n, ok && n == math.Trunc(n)
}

// pyStr is Python's str() of a config value, as coherence.py's details print it.
func pyStr(v any) string {
	switch n := v.(type) {
	case float64:
		if n == math.Trunc(n) && math.Abs(n) < 1e16 {
			return strconv.FormatInt(int64(n), 10)
		}
		return strconv.FormatFloat(n, 'g', -1, 64)
	case int:
		return strconv.Itoa(n)
	case string:
		return n
	case nil:
		return "None"
	}
	return fmt.Sprint(v)
}

// PyRepr is Python's repr() of a string.
func PyRepr(s string) string {
	if strings.Contains(s, "'") && !strings.Contains(s, `"`) {
		return `"` + strings.ReplaceAll(s, `\`, `\\`) + `"`
	}
	return "'" + strings.NewReplacer(`\`, `\\`, "'", `\'`).Replace(s) + "'"
}
