package camoufox

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
)

// contextVectors are pythonlib's per-context identity results for fixed inputs,
// generated and checked by ci/tests/test_goapi_context_vectors.py (#583).
type contextVectors struct {
	InitScripts []struct {
		Values map[string]json.RawMessage `json:"values"`
		Script string                     `json:"script"`
	} `json:"init_scripts"`
	Identities []struct {
		Host      *[2]json.RawMessage `json:"host"`
		OS        *string             `json:"os"`
		Preset    *fingerprint.Preset `json:"preset"`
		ClaimsOS  *string             `json:"claims_os"`
		ClaimsGPU *gpu                `json:"claims_gpu"`
		Error     string              `json:"error"`
	} `json:"identities"`
	Views []struct {
		Screen       fingerprint.PresetScreen `json:"screen"`
		LaunchWindow *struct {
			Outer  [2]uint32  `json:"outer"`
			Inner  [2]*uint32 `json:"inner"`
			Screen [2]*uint32 `json:"screen"`
			Frame  [2]uint32  `json:"frame"`
		} `json:"launch_window"`
		Viewport     *struct{ Width, Height uint32 } `json:"viewport"`
		ClaimsScreen [2]*uint32                      `json:"claims_screen"`
	} `json:"views"`
}

func loadContextVectors(t *testing.T) contextVectors {
	t.Helper()
	raw, err := os.ReadFile("testdata/context-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v contextVectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// initValuesOf reads a _build_init_script values dict.
func initValuesOf(t *testing.T, m map[string]json.RawMessage) initValues {
	t.Helper()
	read := func(k string, into any) {
		if raw, ok := m[k]; ok {
			if err := json.Unmarshal(raw, into); err != nil {
				t.Fatalf("%s: %v", k, err)
			}
		}
	}
	var v initValues
	var width, height, depth *uint32
	read("canvasSeed", &v.CanvasSeed)
	read("navigatorPlatform", &v.NavigatorPlatform)
	read("navigatorOscpu", &v.NavigatorOscpu)
	read("navigatorUserAgent", &v.NavigatorUserAgent)
	read("navigatorAppVersion", &v.NavigatorAppVersion)
	read("hardwareConcurrency", &v.HardwareConcurrency)
	read("webglVendor", &v.WebGLVendor)
	read("webglRenderer", &v.WebGLRenderer)
	read("hevcSupport", &v.HEVCSupport)
	read("screenWidth", &width)
	read("screenHeight", &height)
	read("screenColorDepth", &depth)
	v.ScreenWidth, v.ScreenHeight, v.ScreenColorDepth = orZeroU(width), orZeroU(height), orZeroU(depth)
	read("timezone", &v.Timezone)
	read("webrtcIP", &v.WebRTCIP)
	read("fontList", &v.Fonts)
	if raw, ok := m["speechVoices"]; ok {
		var grid struct {
			Speechd *config.SpeechdGrid `json:"speechd"`
		}
		if json.Unmarshal(raw, &grid) == nil {
			v.Speechd = grid.Speechd
			return v
		}
		var list []json.RawMessage
		if err := json.Unmarshal(raw, &list); err != nil {
			t.Fatal(err)
		}
		for _, item := range list {
			var voice struct{ Name string }
			if json.Unmarshal(item, &voice) != nil {
				if err := json.Unmarshal(item, &voice.Name); err != nil {
					t.Fatal(err)
				}
			}
			v.Voices = append(v.Voices, voice.Name)
		}
	}
	return v
}

func TestContextInitScriptMatchesPythonlib(t *testing.T) {
	for i, c := range loadContextVectors(t).InitScripts {
		if got := buildInitScript(initValuesOf(t, c.Values)); got != c.Script {
			t.Errorf("case %d: init script\n%s\nwant (pythonlib)\n%s", i, got, c.Script)
		}
	}
}

// pythonHostOS maps pythonlib's OS keys to config.HostOS's vocabulary.
var pythonHostOS = map[string]string{"mac": "macos", "win": "windows", "lin": "linux"}

func TestContextIdentityMatchesPythonlib(t *testing.T) {
	for i, c := range loadContextVectors(t).Identities {
		var host *contextHost
		if c.Host != nil {
			var key string
			var g *gpu
			if err := json.Unmarshal(c.Host[0], &key); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(c.Host[1], &g); err != nil {
				t.Fatal(err)
			}
			host = &contextHost{os: pythonHostOS[key], gpu: g}
		}
		var asked string
		if c.OS != nil {
			asked = *c.OS
		}
		claimed, g, err := contextIdentity(host, asked, c.Preset)
		if c.Error != "" {
			// Python names its own option; goapi's is WithCanvasPlaceholder.
			want := "camoufox: " + strings.ReplaceAll(c.Error, "canvas_noise=True", "WithCanvasPlaceholder(true)")
			if err == nil || err.Error() != want {
				t.Errorf("case %d: error %v, want %q", i, err, want)
			}
			continue
		}
		want := ""
		if c.ClaimsOS != nil {
			want = *c.ClaimsOS
		}
		if err != nil || claimed != want || !reflect.DeepEqual(g, c.ClaimsGPU) {
			t.Errorf("case %d: claims %q %v (%v), want %q %v", i, claimed, g, err, want, c.ClaimsGPU)
		}
	}
}

func TestContextViewMatchesPythonlib(t *testing.T) {
	for i, c := range loadContextVectors(t).Views {
		var lw *launchWindow
		if w := c.LaunchWindow; w != nil {
			lw = &launchWindow{
				outer:  w.Outer,
				frame:  w.Frame,
				inner:  [2]uint32{orZeroU(w.Inner[0]), orZeroU(w.Inner[1])},
				screen: [2]uint32{orZeroU(w.Screen[0]), orZeroU(w.Screen[1])},
			}
		}
		viewport, screen := contextView([2]uint32{uint32(c.Screen.Width), uint32(c.Screen.Height)}, lw, "macos")
		var wantViewport [2]uint32
		if c.Viewport != nil {
			wantViewport = [2]uint32{c.Viewport.Width, c.Viewport.Height}
		}
		wantScreen := [2]uint32{orZeroU(c.ClaimsScreen[0]), orZeroU(c.ClaimsScreen[1])}
		if viewport != wantViewport || screen != wantScreen {
			t.Errorf("case %d: viewport %v screen %v, want %v %v", i, viewport, screen, wantViewport, wantScreen)
		}
	}
}
