package fingerprint

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/lang315/camoufox/goapi/internal/fpgen"
	"github.com/lang315/camoufox/goapi/internal/pyrandom"
	"github.com/lang315/camoufox/goapi/pkg/config"
)

// traced is one value of a webgl.py _trace: its lookup index, probability and
// decoded value.
type traced struct {
	index       string
	probability float64
	value       any
}

var webglTraces sync.Map // target, OS and pins -> []traced

// traceWebGL is webgl.py _trace: fpgen's distribution of target for Firefox on
// the OS, with the pinned nodes fixed to the lookup index each names, in
// fpgen's order. Cached, as Python's lru_cache does.
func traceWebGL(target, osName string, pins ...fpgen.Entry) ([]traced, error) {
	key := fmt.Sprint(target, osName, pins)
	if v, ok := webglTraces.Load(key); ok {
		return v.([]traced), nil
	}
	m, err := fpgen.Load()
	if err != nil {
		return nil, fmt.Errorf("fingerprint: %w", err)
	}
	results, err := m.Trace(target, []fpgen.Condition{fpgen.Is("browser", "Firefox"), fpgen.Is("os", fpgenOS[osName])}, pins)
	if err != nil {
		return nil, fmt.Errorf("fingerprint: %w", err)
	}
	out := make([]traced, len(results))
	for i, r := range results {
		v, err := m.Fingerprint(fpgen.Sample{{Node: target, Index: r.Index}})
		if err != nil {
			return nil, fmt.Errorf("fingerprint: %w", err)
		}
		out[i] = traced{r.Index, r.Probability, asJSONNumbers(v[target])}
	}
	webglTraces.Store(key, out)
	return out, nil
}

// choose is webgl.py _choose: one value, weighted by its probability.
func choose(rng *pyrandom.Random, results []traced) (traced, error) {
	weights := make([]float64, len(results))
	for i, r := range results {
		weights[i] = r.probability
	}
	i, err := rng.Choice(weights)
	if err != nil {
		return traced{}, err
	}
	return results[i], nil
}

// The extension corrections webgl.py applies to fpgen's Firefox 146 records;
// its comments give each one's measurement.
var (
	neverExposedExtensions  = []string{"WEBGL_multi_draw", "WEBGL_clip_cull_distance", "EXT_texture_norm16", "WEBGL_compressed_texture_etc1"}
	hostDependentExtensions = []string{"OVR_multiview2"}
)

const (
	polygonOffsetClamp       = "EXT_polygon_offset_clamp"
	textureNorm16            = "EXT_texture_norm16"
	clipControl              = "EXT_clip_control"
	textureMirrorClampToEdge = "EXT_texture_mirror_clamp_to_edge"
	maxUniformBlockSize      = "35376"
	maxUniformBlockSizeCap   = 64 * 1024
)

func stringList(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// backendExtensions is webgl.py _backend_extensions: the extensions the
// shipped Firefox adds on this device's backend.
func backendExtensions(osName string, webgl map[string]any, hasWebGL2 bool) []string {
	var out []string
	if osName == "win" {
		out = append(out, "EXT_depth_clamp")
	}
	desktopGL := osName == "lin" && slices.Contains(stringList(webgl["supportedExtensions"]), "EXT_depth_clamp")
	if (osName == "win" && hasWebGL2) || desktopGL {
		out = append(out, polygonOffsetClamp, clipControl)
	}
	if osName == "win" || desktopGL {
		out = append(out, textureMirrorClampToEdge)
	}
	return out
}

// contextConfig is webgl.py _context_config: one context's extensions,
// parameters and shader precisions as config keys under prefix.
func contextConfig(out map[string]any, prefix string, webgl map[string]any, osName string, backend []string) {
	blocked := neverExposedExtensions
	if osName != "win" {
		blocked = append(slices.Clone(blocked), hostDependentExtensions...)
	}
	var extensions []string
	for _, e := range stringList(webgl["supportedExtensions"]) {
		if !slices.Contains(blocked, e) {
			extensions = append(extensions, e)
		}
	}
	for _, e := range backend {
		if slices.Contains(extensions, e) {
			continue
		}
		// Firefox lists them in WebGLExtensionID order: alphabetical, ignoring case.
		at := slices.IndexFunc(extensions, func(o string) bool { return strings.ToLower(o) > strings.ToLower(e) })
		if at < 0 {
			at = len(extensions)
		}
		extensions = slices.Insert(extensions, at, e)
	}
	params := map[string]any{}
	raw, _ := webgl["params"].(map[string]any)
	for name, p := range raw {
		param, _ := p.(map[string]any)
		params[name] = param["value"]
	}
	formats := map[string]any{}
	entries, _ := webgl["shaderPrecisionFormats"].([]any)
	for _, e := range entries {
		entry, _ := e.(map[string]any)
		formats[pyStr(entry["shaderType"])+","+pyStr(entry["precisionType"])] = entry["shaderPrecisionFormat"]
	}
	out[prefix+":supportedExtensions"] = extensions
	out[prefix+":parameters"] = params
	out[prefix+":shaderPrecisionFormats"] = formats
}

// toConfig is webgl.py to_config: fpgen's webgl and webgl2 values (webgl2 is
// [] for a device without WebGL2) as config keys, corrected for the shipped
// Firefox, and whether the device has WebGL2.
func toConfig(osName string, webgl map[string]any, webgl2 any) (map[string]any, bool) {
	webgl2Map, hasWebGL2 := webgl2.(map[string]any)
	hasWebGL2 = hasWebGL2 && len(webgl2Map) > 0
	backend := backendExtensions(osName, webgl, hasWebGL2)
	out := map[string]any{"webGl:vendor": webgl["vendor"], "webGl:renderer": webgl["renderer"]}
	contextConfig(out, "webGl", webgl, osName, backend)
	if hasWebGL2 {
		contextConfig(out, "webGl2", webgl2Map, osName, append(backend, textureNorm16))
		// Firefox 156 creates WebGL1 on the same GL profile as WebGL2, so every
		// parameter both report is one driver value; only the version strings differ.
		webgl1, webgl2Params := out["webGl:parameters"].(map[string]any), out["webGl2:parameters"].(map[string]any)
		for k, v := range webgl2Params {
			if _, both := webgl1[k]; both {
				if _, isString := v.(string); !isString {
					webgl1[k] = v
				}
			}
		}
		if v, ok := webgl2Params[maxUniformBlockSize].(float64); ok {
			webgl2Params[maxUniformBlockSize] = math.Min(v, maxUniformBlockSizeCap)
		}
	}
	return out, hasWebGL2
}

// deviceFor is webgl.py _webgl_config: a device fpgen recorded behind the GPU,
// drawn webgl first, then webgl2 pinned on it, as config keys.
func deviceFor(rng *pyrandom.Random, osName string, gpu gpuResult) (map[string]any, bool, error) {
	gpuPin := fpgen.Entry{Node: "gpu", Index: gpu.index}
	webgls, err := traceWebGL("webgl", osName, gpuPin)
	if err != nil {
		return nil, false, err
	}
	webgl, err := choose(rng, webgls)
	if err != nil {
		return nil, false, err
	}
	webgl2s, err := traceWebGL("webgl2", osName, gpuPin, fpgen.Entry{Node: "webgl", Index: webgl.index})
	if err != nil {
		return nil, false, err
	}
	webgl2, err := choose(rng, webgl2s)
	if err != nil {
		return nil, false, err
	}
	w, _ := webgl.value.(map[string]any)
	out, has := toConfig(osName, w, webgl2.value)
	return out, has, nil
}

// recordedGPU finds the GPU in fpgen's records of Firefox on the OS, as
// webgl_for_gpu refuses one it has none for: another device's data would
// contradict it.
func recordedGPU(osName, vendor, renderer string) (gpuResult, error) {
	gpus, err := firefoxGPUs(osName)
	if err != nil {
		return gpuResult{}, err
	}
	if i := slices.IndexFunc(gpus, func(g gpuResult) bool { return g.vendor == vendor && g.renderer == renderer }); i >= 0 {
		return gpus[i], nil
	}
	sorted := slices.Clone(gpus)
	slices.SortFunc(sorted, func(a, b gpuResult) int {
		return strings.Compare(a.vendor+"\x00"+a.renderer, b.vendor+"\x00"+b.renderer)
	})
	pairs := make([]string, len(sorted))
	for i, g := range sorted {
		pairs[i] = "(" + PyRepr(g.vendor) + ", " + PyRepr(g.renderer) + ")"
	}
	return gpuResult{}, fmt.Errorf("No recorded WebGL data for vendor %s and renderer %s from Firefox on %s. Possible pairs: [%s]",
		PyRepr(vendor), PyRepr(renderer), fpgenOS[osName], strings.Join(pairs, ", "))
}

// DrawWebGL gives the identity the WebGL device launch_options claims for it,
// drawn from seed (identity_seed, so a seeded identity keeps its device): one
// fpgen recorded behind the GPU its config names (webgl_for_gpu), or behind
// one drawn as sample_webgl_for_screen draws it, weighted as fpgen records
// Firefox on targetOS among those its screen, cores and CPU can stand beside.
// Its vendor, renderer, extensions, parameters and shader precisions merge
// into cfg, a key already set kept as merge_into keeps it. It returns whether
// the device has WebGL2, for the webgl.enable-webgl2 pref.
func DrawWebGL(cfg *config.Config, targetOS string, seed uint64) (bool, error) {
	return DrawWebGLBeside(cfg, targetOS, seed, "")
}

// DrawWebGLPinned is DrawWebGL for a GPU named apart from cfg, as
// launch_options' webgl_config: the device is that GPU's, and a vendor or
// renderer cfg already holds is kept.
func DrawWebGLPinned(cfg *config.Config, targetOS string, seed uint64, vendor, renderer string) (bool, error) {
	osName := osKey(targetOS)
	gpu, err := recordedGPU(osName, vendor, renderer)
	if err != nil {
		return false, fmt.Errorf("fingerprint: %w", err)
	}
	return claimDevice(cfg, osName, pyrandom.New(seed), gpu)
}

// DrawWebGLBeside is DrawWebGL for a GPU drawn beside a CPU of architecture
// cpuArch ("" keeps the config's own), as sample_webgl_for_screen(cpu=) draws a
// context's: the architecture alone, with no manufacturer.
func DrawWebGLBeside(cfg *config.Config, targetOS string, seed uint64, cpuArch string) (bool, error) {
	osName := osKey(targetOS)
	rng := pyrandom.New(seed)
	var gpu gpuResult
	var err error
	if cfg.WebGLVendor != "" && cfg.WebGLRenderer != "" {
		gpu, err = recordedGPU(osName, cfg.WebGLVendor, cfg.WebGLRenderer)
	} else {
		c, cerr := identityOf(cfg)
		if cerr != nil {
			return false, cerr
		}
		arch, _ := c["cpu:arch"].(string)
		maker, _ := c["cpu:manufacturer"].(string)
		if cpuArch != "" {
			arch, maker = cpuArch, ""
		}
		gpu, err = drawGPU(rng, osName, c["screen.width"], c["screen.height"], c["navigator.hardwareConcurrency"], arch, maker)
	}
	if err != nil {
		return false, fmt.Errorf("fingerprint: %w", err)
	}
	return claimDevice(cfg, osName, rng, gpu)
}

// claimDevice merges a device recorded behind gpu into cfg, a key already set
// kept, and returns whether it has WebGL2.
func claimDevice(cfg *config.Config, osName string, rng *pyrandom.Random, gpu gpuResult) (bool, error) {
	keys, webgl2, err := deviceFor(rng, osName, gpu)
	if err != nil {
		return false, fmt.Errorf("fingerprint: %w", err)
	}
	// Assigned rather than merged through JSON, which would read the numbers
	// asJSONNumbers keeps as text back as float64. A key set is kept.
	set := func(dst *map[string]any, k string) {
		if *dst == nil && !cfg.Has(k) {
			*dst = keys[k].(map[string]any)
		}
	}
	if cfg.WebGLVendor == "" && !cfg.Has("webGl:vendor") {
		cfg.WebGLVendor, _ = keys["webGl:vendor"].(string)
	}
	if cfg.WebGLRenderer == "" && !cfg.Has("webGl:renderer") {
		cfg.WebGLRenderer, _ = keys["webGl:renderer"].(string)
	}
	if cfg.WebGLSupportedExtensions == nil && !cfg.Has("webGl:supportedExtensions") {
		cfg.WebGLSupportedExtensions = keys["webGl:supportedExtensions"].([]string)
	}
	set(&cfg.WebGLParameters, "webGl:parameters")
	set(&cfg.WebGLShaderPrecisionFormats, "webGl:shaderPrecisionFormats")
	if webgl2 {
		if cfg.WebGL2SupportedExtensions == nil && !cfg.Has("webGl2:supportedExtensions") {
			cfg.WebGL2SupportedExtensions = keys["webGl2:supportedExtensions"].([]string)
		}
		set(&cfg.WebGL2Parameters, "webGl2:parameters")
		set(&cfg.WebGL2ShaderPrecisionFormats, "webGl2:shaderPrecisionFormats")
	}
	return webgl2, nil
}
