package fingerprint

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"reflect"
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
	if err := json.NewDecoder(z).Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// asDecoded is v as JSON decodes it, the form the vectors hold.
func asDecoded(t *testing.T, v any) any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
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
			out = append(out, asDecoded(t, c).(map[string]any))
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
				for k, w := range want.Devices[i] {
					if !reflect.DeepEqual(got[i][k], w) {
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
			if c.Width != nil {
				cfg.ScreenWidth = config.Uint32(uint32(c.Width.(float64)))
				cfg.ScreenHeight = config.Uint32(uint32(c.Height.(float64)))
			}
			if c.Cores != nil {
				cfg.NavigatorHardwareConcurrency = config.Uint32(uint32(c.Cores.(float64)))
			}
		}
		webgl2, err := DrawWebGL(cfg, c.OS, c.Seed)
		if err != nil {
			t.Fatalf("seed %d: %v", c.Seed, err)
		}
		var want map[string]any
		for _, g := range v.Devices[c.OS] {
			if g.Vendor == c.Device[0] && g.Renderer == c.Device[1] {
				want = g.Devices[int(c.Device[2].(float64))]
			}
		}
		got, err := identityOf(cfg)
		if err != nil {
			t.Fatal(err)
		}
		got["webGl2Enabled"] = webgl2
		for k, w := range want {
			if !reflect.DeepEqual(got[k], w) {
				t.Errorf("seed %d (%s): %s = %v, want %v", c.Seed, c.OS, k, got[k], w)
			}
		}
		if t.Failed() {
			t.FailNow()
		}
	}
}

func TestDrawWebGLRefusesAGPUFpgenNeverRecorded(t *testing.T) {
	cfg := &config.Config{WebGLVendor: "Google Inc. (Acme)", WebGLRenderer: "ANGLE (Acme, Acme GPU 9000 Direct3D11 vs_5_0 ps_5_0)"}
	if _, err := DrawWebGL(cfg, "windows", 1); err == nil {
		t.Fatal("drew a device for a GPU fpgen never recorded")
	}
}
