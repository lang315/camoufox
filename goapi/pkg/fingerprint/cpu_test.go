package fingerprint

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"testing"

	"github.com/lang315/camoufox/goapi/internal/errs"
	"github.com/lang315/camoufox/goapi/pkg/config"
)

// cpuVectors are ci/tests/test_goapi_cpu_vectors.py's: what pythonlib's
// resolve_cpu, _os_for_cpu and set_cpu_default answer for each input.
type cpuVectors struct {
	Resolve []struct {
		CPU    map[string]string `json:"cpu"`
		OS     string            `json:"os"`
		Result map[string]string `json:"result"`
		Error  string            `json:"error"`
	} `json:"resolve"`
	OSFor []struct {
		CPU    map[string]string `json:"cpu"`
		OS     *string           `json:"os"`
		Result []string          `json:"result"`
		Error  string            `json:"error"`
	} `json:"osFor"`
	Default []struct {
		OS           string         `json:"os"`
		Salt         uint64         `json:"salt"`
		Config       map[string]any `json:"config"`
		CPU          map[string]any `json:"cpu"`
		Pref         int            `json:"pref"`
		RealtimeOnly bool           `json:"realtimeOnly"`
	} `json:"default"`
}

func readCPUVectors(t *testing.T) cpuVectors {
	t.Helper()
	raw, err := os.ReadFile("../../testdata/cpu-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v cpuVectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// pythonKind is the exception a Python error stands for: InvalidOS, or the
// ValueError every other refusal is.
func pythonKind(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errs.InvalidOS):
		return "InvalidOS"
	}
	return "ValueError"
}

func TestResolveCPUMatchesPythonlib(t *testing.T) {
	for _, c := range readCPUVectors(t).Resolve {
		got, err := ResolveCPU(CPU{c.CPU["arch"], c.CPU["manufacturer"]}, c.OS)
		if kind := pythonKind(err); kind != c.Error {
			t.Errorf("cpu %v on %s: error %v, want %q", c.CPU, c.OS, err, c.Error)
			continue
		}
		if c.Error == "" && (got.Arch != c.Result["cpu:arch"] || got.Manufacturer != c.Result["cpu:manufacturer"]) {
			t.Errorf("cpu %v on %s: %+v, want %v", c.CPU, c.OS, got, c.Result)
		}
	}
}

func TestOSForCPUMatchesPythonlib(t *testing.T) {
	for _, c := range readCPUVectors(t).OSFor {
		var osName string
		var oses []string
		if c.OS != nil {
			osName = *c.OS
			oses = []string{osName}
		}
		got, err := OSForCPU(CPU{c.CPU["arch"], c.CPU["manufacturer"]}, oses)
		if kind := pythonKind(err); kind != c.Error {
			t.Errorf("cpu %v on %q: error %v, want %q", c.CPU, osName, err, c.Error)
			continue
		}
		if !slices.Equal(got, c.Result) {
			t.Errorf("cpu %v on %q: %v, want %v", c.CPU, osName, got, c.Result)
		}
	}
}

func TestSetCPUDefaultMatchesPythonlib(t *testing.T) {
	for _, c := range readCPUVectors(t).Default {
		raw, err := json.Marshal(c.Config)
		if err != nil {
			t.Fatal(err)
		}
		cfg := &config.Config{}
		if err := json.Unmarshal(raw, cfg); err != nil {
			t.Fatal(err)
		}
		if err := SetCPUDefault(cfg, c.OS, IdentitySeed(cfg, c.Salt)); err != nil {
			t.Fatal(err)
		}
		got := map[string]any{}
		if cfg.CPUArch != "" {
			got["cpu:arch"] = cfg.CPUArch
		}
		if cfg.CPUManufacturer != "" {
			got["cpu:manufacturer"] = cfg.CPUManufacturer
		}
		if !maps.Equal(got, c.CPU) {
			t.Errorf("%s salt %d, %v: %v, want %v", c.OS, c.Salt, c.Config, got, c.CPU)
		}
		if pref := CPUIdentityPref(cfg); pref != c.Pref {
			t.Errorf("%s salt %d: general.cpu_identity %d, want %d", c.OS, c.Salt, pref, c.Pref)
		}
		if got := VPXRealtimeOnly(cfg, c.OS); got != c.RealtimeOnly {
			t.Errorf("%s salt %d: media.libvpx.realtime_only %v, want %v", c.OS, c.Salt, got, c.RealtimeOnly)
		}
	}
}
