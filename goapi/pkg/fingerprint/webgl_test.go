package fingerprint

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"math/big"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/internal/fpgen"
	"github.com/lang315/camoufox/goapi/pkg/config"
)

// webglVectors are ci/tests/test_goapi_webgl_vectors.py's: every device fpgen
// recorded behind every GPU, as webgl.py's recorded_devices returns them, and
// the device a seeded draw claims.
type webglVectors struct {
	Devices map[string][]struct {
		Vendor   string           `json:"vendor"`
		Renderer string           `json:"renderer"`
		Devices  []map[string]any `json:"devices"`
	} `json:"devices"`
	Draws []struct {
		OS     string   `json:"os"`
		Named  []string `json:"named"`
		Width  any      `json:"width"`
		Height any      `json:"height"`
		Cores  any      `json:"cores"`
		Seed   uint64   `json:"seed"`
		Device []any    `json:"device"`
	} `json:"draws"`
}

func readWebGLVectors(t *testing.T) webglVectors {
	t.Helper()
	f, err := os.Open("../../testdata/webgl-vectors.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var v webglVectors
	dec := json.NewDecoder(z)
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// exact is v as it reads back from its JSON, each number its exact value as
// Python's == compares them: a float by its binary value, an integer by its
// digits. 1.8446744073709552e+19 and 18446744073709552000 differ there, and
// a browser config Python and goapi write must agree on which one it holds.
func exact(t *testing.T, v any) any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		t.Fatal(err)
	}
	var walk func(any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case json.Number:
			if strings.ContainsAny(string(x), ".eE") {
				f, _ := x.Float64()
				return "float " + new(big.Rat).SetFloat64(f).RatString()
			}
			n, _ := new(big.Int).SetString(string(x), 10)
			return "int " + n.String()
		case []any:
			for i := range x {
				x[i] = walk(x[i])
			}
		case map[string]any:
			for k := range x {
				x[k] = walk(x[k])
			}
		}
		return v
	}
	return walk(out)
}

// pyEqual is Python's == on two values read by exact.
func pyEqual(a, b any) bool {
	num := func(v any) (string, bool) {
		s, ok := v.(string)
		if !ok || !(strings.HasPrefix(s, "float ") || strings.HasPrefix(s, "int ")) {
			return "", false
		}
		_, value, _ := strings.Cut(s, " ")
		return value, true
	}
	if x, ok := num(a); ok {
		y, ok := num(b)
		return ok && x == y
	}
	switch x := a.(type) {
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !pyEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k := range x {
			if !pyEqual(x[k], y[k]) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(a, b)
}

// recordedDevices is webgl.py recorded_devices: every device fpgen recorded
// behind the GPU, webgl by webgl2, as config keys.
func recordedDevices(t *testing.T, osName string, gpu gpuResult) []map[string]any {
	t.Helper()
	gpuPin := fpgen.Entry{Node: "gpu", Index: gpu.index}
	webgls, err := traceWebGL("webgl", osName, gpuPin)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, w := range webgls {
		webgl2s, err := traceWebGL("webgl2", osName, gpuPin, fpgen.Entry{Node: "webgl", Index: w.index})
		if err != nil {
			t.Fatal(err)
		}
		for _, w2 := range webgl2s {
			c, has := toConfig(osName, w.value.(map[string]any), w2.value)
			c["webGl2Enabled"] = has
			out = append(out, exact(t, c).(map[string]any))
		}
	}
	return out
}

func TestRecordedDevicesMatchPythonlib(t *testing.T) {
	for osName, gpus := range readWebGLVectors(t).Devices {
		for _, want := range gpus {
			gpu, err := recordedGPU(osName, want.Vendor, want.Renderer)
			if err != nil {
				t.Fatal(err)
			}
			got := recordedDevices(t, osName, gpu)
			if len(got) != len(want.Devices) {
				t.Errorf("%s %s: %d devices, want %d", osName, want.Renderer, len(got), len(want.Devices))
				continue
			}
			for i := range got {
				w := exact(t, want.Devices[i]).(map[string]any)
				for k, w := range w {
					if !pyEqual(got[i][k], w) {
						t.Errorf("%s %s device %d: %s = %v, want %v", osName, want.Renderer, i, k, got[i][k], w)
					}
				}
				if len(got[i]) != len(want.Devices[i]) {
					t.Errorf("%s %s device %d: %d keys, want %d", osName, want.Renderer, i, len(got[i]), len(want.Devices[i]))
				}
			}
		}
	}
}

func TestDrawWebGLMatchesPythonlib(t *testing.T) {
	v := readWebGLVectors(t)
	for _, c := range v.Draws {
		cfg := &config.Config{}
		if c.Named != nil {
			cfg.WebGLVendor, cfg.WebGLRenderer = c.Named[0], c.Named[1]
		} else {
			cfg.ScreenWidth, cfg.ScreenHeight = vectorUint(c.Width), vectorUint(c.Height)
			cfg.NavigatorHardwareConcurrency = vectorUint(c.Cores)
		}
		webgl2, err := DrawWebGL(cfg, c.OS, c.Seed)
		if err != nil {
			t.Fatalf("seed %d: %v", c.Seed, err)
		}
		var want map[string]any
		for _, g := range v.Devices[c.OS] {
			if g.Vendor == c.Device[0] && g.Renderer == c.Device[1] {
				want = g.Devices[*vectorUint(c.Device[2])]
			}
		}
		got := exact(t, cfg).(map[string]any)
		got["webGl2Enabled"] = webgl2
		for k, w := range exact(t, want).(map[string]any) {
			if !pyEqual(got[k], w) {
				t.Errorf("seed %d (%s): %s = %v, want %v", c.Seed, c.OS, k, got[k], w)
			}
		}
		if t.Failed() {
			t.FailNow()
		}
	}
}

// vectorUint is a vector's number (nil: none) as a config's uint32.
func vectorUint(v any) *uint32 {
	n, ok := v.(json.Number)
	if !ok {
		return nil
	}
	i, _ := n.Int64()
	return config.Uint32(uint32(i))
}

func TestDrawWebGLRefusesAGPUFpgenNeverRecorded(t *testing.T) {
	cfg := &config.Config{WebGLVendor: "Google Inc. (Acme)", WebGLRenderer: "ANGLE (Acme, Acme GPU 9000 Direct3D11 vs_5_0 ps_5_0)"}
	if _, err := DrawWebGL(cfg, "windows", 1); err == nil {
		t.Fatal("drew a device for a GPU fpgen never recorded")
	}
}
