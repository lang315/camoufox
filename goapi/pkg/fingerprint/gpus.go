package fingerprint

import (
	_ "embed"
	"slices"
	"strings"
)

// pythonlib's rendering facts, generated from it and the fpgen model and checked
// by ci/tests/test_goapi_rendering_data.py.
//
//go:embed data/rendering.json
var rawRendering []byte

var rendering = mustParse[struct {
	GPUs             map[string][][2]string `json:"gpus"`
	Software         []string               `json:"software"`
	GPUPrefs         []string               `json:"gpu_prefs"`
	DiscreteBuckets  []string               `json:"discrete_gpu_buckets"`
	NetbookMaxPixels float64                `json:"netbook_max_pixels"`
}](rawRendering)

// RecordedGPU reports whether fpgen has seen Firefox report this vendor and
// renderer on targetOS, as webgl.py firefox_gpus answers it: only such a GPU
// has real WebGL data behind it for an identity to claim.
func RecordedGPU(targetOS, vendor, renderer string) bool {
	return slices.Contains(rendering.GPUs[osKey(targetOS)], [2]string{vendor, renderer})
}

// SoftwareRenderer is is_software_renderer: whether the renderer is a software
// rasterizer rather than a GPU.
func SoftwareRenderer(renderer string) bool {
	return renderer != "" && slices.ContainsFunc(rendering.Software, func(name string) bool {
		return strings.Contains(renderer, name)
	})
}

// GPUPrefs are gpudisplay.py GPU_PREFS' names: the prefs that choose which
// device the browser renders on.
func GPUPrefs() []string { return slices.Clone(rendering.GPUPrefs) }
