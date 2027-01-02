package fingerprint

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/lang315/camoufox/goapi/internal/errs"
	"github.com/lang315/camoufox/goapi/internal/fpgen"
	"github.com/lang315/camoufox/goapi/internal/pyrandom"
)

// fpgenOS is fingerprints.py _FPGEN_OS: fpgen's name for each OS.
var fpgenOS = map[string]string{
	"lin": "Linux", "linux": "Linux", "mac": "macOS", "macos": "macOS", "win": "Windows", "windows": "Windows",
}

// Screen is fingerprints.py Screen: a bound on the screen an identity may
// claim, inclusive. Zero leaves a side open.
type Screen struct{ MinWidth, MaxWidth, MinHeight, MaxHeight uint32 }

// fits is Screen.as_conditions: one predicate on fpgen's screen node, as fpgen
// keeps one condition per node (#677); nil when nothing is bounded. With
// intelMac it also excludes the panels only Apple Silicon Macs have
// (coherence.intel_mac_conditions).
func (b Screen) fits(intelMac bool) func(any) bool {
	if b == (Screen{}) && !intelMac {
		return nil
	}
	within := func(v any, lo, hi uint32) bool {
		if lo == 0 && hi == 0 {
			return true
		}
		n, ok := v.(int64)
		return ok && (lo == 0 || n >= int64(lo)) && (hi == 0 || n <= int64(hi))
	}
	return func(v any) bool {
		s, _ := v.(map[string]any)
		w, _ := s["width"].(int64)
		h, _ := s["height"].(int64)
		return !(intelMac && slices.Contains(appleSiliconPanels, [2]float64{float64(w), float64(h)})) &&
			within(s["width"], b.MinWidth, b.MaxWidth) && within(s["height"], b.MinHeight, b.MaxHeight)
	}
}

// anyScreenFits reports whether fpgen has a screen fits accepts beside the
// other conditions.
func anyScreenFits(m *fpgen.Model, conds []fpgen.Condition, fits func(any) bool) (bool, error) {
	results, err := m.Trace("screen", conds, nil)
	if err != nil {
		return false, err
	}
	for _, r := range results {
		v, err := m.Fingerprint(fpgen.Sample{{Node: "screen", Index: r.Index}})
		if err != nil {
			return false, err
		}
		if fits(v["screen"]) {
			return true, nil
		}
	}
	return false, nil
}

// Draw is an fpgen fingerprint of one of oses ("windows" | "macos" | "linux";
// none: any, weighted as fpgen records them), as a launch draws one for an
// identity nothing describes. A caller that keeps it and launches with it again
// presents the same machine.
func Draw(oses ...string) (Fingerprint, error) {
	return generateFingerprint(pyrandom.New(rand.Uint64()), oses, Screen{}, false, false)
}

// generateFingerprint is fingerprints.py generate_fingerprint for the OSes it
// may claim (none: any), a screen bound, and, when intelMac, an Intel Mac's
// screen and core count (coherence.intel_mac_conditions) for a drawn Mac, drawn
// with rng as fpgen draws with Python's module generator. Unscaled draws a machine
// recorded at devicePixelRatio 1, unless only others fit the bound (#887). The bound
// is dropped when the model has nothing inside it, as a small display must not stop
// generation.
func generateFingerprint(rng *pyrandom.Random, oses []string, bound Screen, intelMac, unscaled bool) (Fingerprint, error) {
	if intelMac && !slices.Equal(oses, []string{"macos"}) {
		// fpgen conditions each node on its own, so "this screen only on a
		// Mac" takes a second draw (#679).
		fp, err := generateFingerprint(rng, oses, bound, false, unscaled)
		if drawn, _ := fp["os"].(string); err != nil || !strings.EqualFold(drawn, "macos") {
			return fp, err
		}
		oses = []string{"macos"}
	}
	m, err := fpgen.Load()
	if err != nil {
		return nil, fmt.Errorf("fingerprint: %w", err)
	}
	conds := []fpgen.Condition{fpgen.Is("browser", "Firefox")}
	var names []string
	for _, targetOS := range oses {
		name, ok := fpgenOS[strings.ToLower(targetOS)]
		if !ok {
			return nil, errs.Tag(errs.InvalidOS, fmt.Errorf("fingerprint: unknown OS for fingerprint generation: %s", PyRepr(targetOS)))
		}
		names = append(names, name)
	}
	switch len(names) {
	case 0:
	case 1:
		conds = append(conds, fpgen.Is("os", names[0]))
	default:
		// fpgen takes one value or a predicate, and hands a predicate the casefolded value.
		conds = append(conds, fpgen.Where("os", func(v any) bool {
			s, _ := v.(string)
			return slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, s) })
		}))
	}
	if intelMac {
		conds = append(conds, fpgen.Where("navigator.hardwareConcurrency", func(v any) bool {
			n, ok := v.(int64)
			return ok && slices.Contains(intelMacDgpuCores, float64(n))
		}))
	}
	scaled := conds
	if unscaled {
		conds = append(slices.Clone(conds), fpgen.Is("window.devicePixelRatio", int64(1)))
	}
	fits := bound.fits(intelMac)
	if bound != (Screen{}) {
		// Asked before the draw: fpgen checks a predicate over several OSes
		// against none of them, and then samples from nothing.
		ok, err := anyScreenFits(m, conds, fits)
		if err == nil && !ok && unscaled {
			if ok, err = anyScreenFits(m, scaled, fits); ok {
				conds = scaled
			}
		}
		if err != nil {
			return nil, fmt.Errorf("fingerprint: %w", err)
		}
		if !ok {
			fits = Screen{}.fits(intelMac)
		}
	}
	if fits != nil {
		conds = append(conds, fpgen.Where("screen", fits))
	}
	sample, err := m.Generate(rng, conds, "")
	if err != nil {
		return nil, fmt.Errorf("fingerprint: %w", err)
	}
	values, err := m.Fingerprint(sample)
	if err != nil {
		return nil, fmt.Errorf("fingerprint: %w", err)
	}
	return Fingerprint(asJSONNumbers(values).(map[string]any)), nil
}

// asJSONNumbers turns the model's integers into float64, what a caller's
// fingerprint decoded from JSON holds and the conversion reads. A number
// float64 cannot write back as Python does stays text: an integer past 2^53,
// which float64 would round, and a whole float that large, which encoding/json
// writes without its exponent, so it would read back as an integer.
func asJSONNumbers(v any) any {
	switch x := v.(type) {
	case int64:
		if x > 1<<53 || x < -(1<<53) {
			return json.Number(strconv.FormatInt(x, 10))
		}
		return float64(x)
	case float64:
		if x == math.Trunc(x) && math.Abs(x) >= 1<<53 {
			return json.Number(strconv.FormatFloat(x, 'g', -1, 64))
		}
	case []any:
		for i := range x {
			x[i] = asJSONNumbers(x[i])
		}
	case map[string]any:
		for k := range x {
			x[k] = asJSONNumbers(x[k])
		}
	}
	return v
}

type gpuResult struct {
	index            string
	vendor, renderer string
	probability      float64
}

// firefoxGPUs is webgl.py _trace('gpu', os): the GPUs fpgen recorded Firefox
// reporting on the OS, in its order, with their probabilities.
func firefoxGPUs(osName string) ([]gpuResult, error) {
	results, err := traceWebGL("gpu", osName)
	if err != nil {
		return nil, err
	}
	out := make([]gpuResult, len(results))
	for i, r := range results {
		gpu, _ := r.value.(map[string]any)
		out[i].index, out[i].probability = r.index, r.probability
		out[i].vendor, _ = gpu["vendor"].(string)
		out[i].renderer, _ = gpu["renderer"].(string)
	}
	return out, nil
}

// rfpRenderer is what Firefox reports under privacy.resistFingerprinting, whose
// other changes a Camoufox identity does not present.
const rfpRenderer = "Mozilla"

var (
	angleD3DRE    = regexp.MustCompile(`^ANGLE \([^,]*, (.*?) Direct3D.*\)$`)
	angleVulkanRE = regexp.MustCompile(`^ANGLE \((.*)\) on Vulkan$`)
	pcieSSE2RE    = regexp.MustCompile(`^(.*)/PCIe?/SSE2$`)
)

// rendererBucket is fingerprints.py _renderer_bucket: the renderer reduced to
// Gecko's sanitized device bucket.
func rendererBucket(renderer string) string {
	core := strings.TrimSuffix(renderer, ", or similar")
	if m := angleD3DRE.FindStringSubmatch(core); m != nil {
		core = m[1]
	} else if m := angleVulkanRE.FindStringSubmatch(core); m != nil {
		core = m[1]
	}
	if m := pcieSSE2RE.FindStringSubmatch(core); m != nil {
		core = m[1]
	}
	return strings.TrimPrefix(core, "NVIDIA ")
}

// gpuScreenIsPlausible is fingerprints.py gpu_screen_is_plausible: no discrete
// GPU behind a netbook panel.
func gpuScreenIsPlausible(renderer string, width, height any) bool {
	w, _ := number(width)
	h, _ := number(height)
	if renderer == "" || w == 0 || h == 0 || SoftwareRenderer(renderer) ||
		!slices.Contains(rendering.DiscreteBuckets, rendererBucket(renderer)) {
		return true
	}
	return w*h > rendering.NetbookMaxPixels
}

// drawGPU is webgl.py sample_webgl_for_screen's draw of the GPU: one weighted
// as fpgen records Firefox on the OS, among those the screen, cores and CPU
// ("" for a side left open) can stand beside.
func drawGPU(rng *pyrandom.Random, osName string, width, height, cores any, arch, maker string) (gpuResult, error) {
	gpus, err := firefoxGPUs(osName)
	if err != nil {
		return gpuResult{}, err
	}
	fits := func(g gpuResult, software bool) bool {
		r := g.renderer
		return SoftwareRenderer(r) == software && r != rfpRenderer && gpuFitsOS(r, osName) &&
			gpuFitsMachine(r, osName, cores, width, height) && gpuScreenIsPlausible(r, width, height) &&
			gpuFitsCPU(r, osName, arch, maker)
	}
	pick := func(software bool) []gpuResult {
		var out []gpuResult
		for _, g := range gpus {
			if fits(g, software) {
				out = append(out, g)
			}
		}
		return out
	}
	cpu := arch != "" || maker != ""
	candidates := pick(false)
	// Beside some CPUs fpgen records no hardware GPU at all (an ARM CPU in
	// Firefox on Linux reports only llvmpipe): such an identity draws what that
	// population reports.
	if len(candidates) == 0 && cpu && !slices.ContainsFunc(gpus, func(g gpuResult) bool {
		return !SoftwareRenderer(g.renderer) && gpuFitsCPU(g.renderer, osName, arch, maker)
	}) {
		candidates = pick(true)
	}
	if len(candidates) == 0 {
		if cpu && !slices.ContainsFunc(gpus, func(g gpuResult) bool { return gpuFitsCPU(g.renderer, osName, arch, maker) }) {
			return gpuResult{}, fmt.Errorf("No GPU fpgen has recorded from Firefox on %s sits beside a %s CPU",
				osName, strings.TrimSpace(maker+" "+arch))
		}
		return gpuResult{}, fmt.Errorf("No recorded %s GPU fits a %sx%s screen", osName, pyStr(width), pyStr(height))
	}
	weights := make([]float64, len(candidates))
	for i, g := range candidates {
		weights[i] = g.probability
	}
	i, err := rng.Choice(weights)
	if err != nil {
		return gpuResult{}, err
	}
	return candidates[i], nil
}
