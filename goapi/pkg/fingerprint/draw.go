package fingerprint

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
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

// screenBound is fingerprints.py Screen: the screen a generated fingerprint may
// claim. Zero leaves a side open.
type screenBound struct{ MinWidth, MaxWidth, MinHeight, MaxHeight uint32 }

// conditions is Screen.as_conditions. Both name fpgen's screen node, so the
// height bound replaces the width's, as it does in Python (#463).
func (b screenBound) conditions() []fpgen.Condition {
	within := func(lo, hi uint32) func(any) bool {
		return func(v any) bool {
			n, ok := v.(int64)
			return ok && (lo == 0 || n >= int64(lo)) && (hi == 0 || n <= int64(hi))
		}
	}
	var out []fpgen.Condition
	if b.MinWidth != 0 || b.MaxWidth != 0 {
		out = append(out, fpgen.Where("screen.width", within(b.MinWidth, b.MaxWidth)))
	}
	if b.MinHeight != 0 || b.MaxHeight != 0 {
		out = append(out, fpgen.Where("screen.height", within(b.MinHeight, b.MaxHeight)))
	}
	return out
}

// generateFingerprint is fingerprints.py generate_fingerprint for one OS ("":
// any) and a screen bound, drawn with rng as fpgen draws with Python's module
// generator. The bound is dropped when the model has nothing inside it, as a
// small display must not stop generation.
func generateFingerprint(rng *pyrandom.Random, targetOS string, bound screenBound) (Fingerprint, error) {
	m, err := fpgen.Load()
	if err != nil {
		return nil, fmt.Errorf("fingerprint: %w", err)
	}
	conds := []fpgen.Condition{fpgen.Is("browser", "Firefox")}
	if targetOS != "" {
		name, ok := fpgenOS[strings.ToLower(targetOS)]
		if !ok {
			return nil, errs.Tag(errs.InvalidOS, fmt.Errorf("fingerprint: unknown OS for fingerprint generation: %s", PyRepr(targetOS)))
		}
		conds = append(conds, fpgen.Is("os", name))
	}
	bounded := append(slices.Clip(conds), bound.conditions()...)
	sample, err := m.Generate(rng, bounded, "")
	var invalid *fpgen.InvalidConstraints
	if len(bounded) > len(conds) && errors.As(err, &invalid) {
		sample, err = m.Generate(rng, conds, "")
	}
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
