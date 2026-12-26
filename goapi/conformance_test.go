package camoufox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/internal/errs"
	"github.com/lang315/camoufox/goapi/internal/pyrandom"
	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/geoip"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// TestEmitConformancePlans writes goapi's launch plan for every scenario of the
// launch goldens ci/golden/launch_golden.py records, for ci/run_conformance.py
// to compare against Python's. It runs only under that runner, which fails when
// a scenario has no plan, so a skip here never reads as a pass.
func TestEmitConformancePlans(t *testing.T) {
	goldens, out := os.Getenv("CAMOUFOX_CONFORMANCE_GOLDENS"), os.Getenv("CAMOUFOX_CONFORMANCE_OUT")
	if goldens == "" || out == "" {
		t.Skip("run by ci/run_conformance.py")
	}
	var host struct {
		Host struct {
			PublicIP   string    `json:"public_ip"`
			PublicIPv6 *string   `json:"public_ipv6"`
			CPUCount   int       `json:"cpu_count"`
			DiskKB     int32     `json:"disk_capacity_kb"`
			FreshSalt  uint64    `json:"fresh_salt"`
			HostGPU    []string  `json:"host_gpu"`
			Display    [2]uint32 `json:"display"`
		} `json:"host"`
		GeoTable   map[string]goldenGeo `json:"geo_table"`
		ModuleSeed uint64               `json:"module_seed"`
		Scenarios  []string             `json:"scenarios"`
	}
	readJSON(t, filepath.Join(goldens, "host.json"), &host)
	var inputs struct {
		Fingerprints map[string]json.RawMessage `json:"fingerprints"`
	}
	readJSON(t, filepath.Join(goldens, "inputs.json"), &inputs)

	// The golden's fake database places an address of its table and knows no other.
	place := func(ip string) (*proxy.GeoInfo, error) {
		g, ok := host.GeoTable[ip]
		if !ok {
			return nil, geoip.ErrUnknownLocation
		}
		return &proxy.GeoInfo{IP: ip, Timezone: g.Timezone, CountryISO: g.CountryCode,
			Latitude: g.Latitude, Longitude: g.Longitude}, nil
	}
	t.Cleanup(SetGeoLookup(func(context.Context, *proxy.Proxy, string, time.Duration, io.Writer) (*proxy.GeoInfo, error) {
		return place(host.Host.PublicIP)
	}))
	t.Cleanup(SetLocate(func(_ context.Context, ip, _ string, _ io.Writer) (*proxy.GeoInfo, error) { return place(ip) }))
	t.Cleanup(SetHostCPUCount(func() int { return host.Host.CPUCount }))
	t.Cleanup(SetStockProfileDiskKB(func() int32 { return host.Host.DiskKB }))
	t.Cleanup(SetHostDisplay(func() *Display { return &Display{Width: host.Host.Display[0], Height: host.Host.Display[1]} }))
	freshSalt = &host.Host.FreshSalt
	t.Cleanup(func() { freshSalt = nil })
	t.Cleanup(SetHostIPv6Location(func(context.Context, string, time.Duration) (*proxy.GeoInfo, error) {
		if host.Host.PublicIPv6 == nil {
			return nil, nil
		}
		return place(*host.Host.PublicIPv6)
	}))

	// The runner sets it; goapi writes the runtime fonts.conf under it on a Linux host, as platformdirs does.
	cache := os.Getenv("XDG_CACHE_HOME")
	if cache == "" {
		t.Fatal("XDG_CACHE_HOME is unset")
	}
	ph := placeholders{
		{filepath.Join(goldens, "bundle-old"), "<BUNDLE_OLD>"},
		{filepath.Join(goldens, "bundle"), "<BUNDLE>"},
		{filepath.Join(goldens, "addons", "example-addon"), "<ADDON>"},
		{filepath.Join(cache, "camoufox"), "<CACHE>"},
		{t.TempDir(), "<HOME>"},
	}
	for _, name := range host.Scenarios {
		var sc struct {
			Kwargs  map[string]any `json:"kwargs"`
			Special map[string]any `json:"special"`
		}
		readJSON(t, filepath.Join(goldens, "scenario-"+name+".json"), &sc)
		// The host GPU probe answers as the golden's, and the canvas seed is the
		// first draw of Python's module generator, which the golden re-seeds before
		// each scenario.
		probed := host.Host.HostGPU
		if g, ok := sc.Special["host_gpu"]; ok {
			delete(sc.Special, "host_gpu")
			probed = nil
			for _, s := range g.([]any) {
				probed = append(probed, s.(string))
			}
		}
		// launch_golden.py patches generate_fingerprint to return one of its fixed
		// fingerprints, as this does the draw goapi makes in its place.
		if name, ok := sc.Special["generate"].(string); ok {
			delete(sc.Special, "generate")
			fingerprintGenerator = func(string, *fingerprint.Screen) (fingerprint.Fingerprint, error) {
				var fp fingerprint.Fingerprint
				return fp, json.Unmarshal(inputs.Fingerprints[name], &fp)
			}
		}
		// The scenario sets variables in the process, as launch_golden.py does.
		if env, ok := sc.Special["process_env"].(map[string]any); ok {
			delete(sc.Special, "process_env")
			for k, v := range env {
				t.Setenv(k, ph.fill(v.(string)))
			}
		}
		undoGPU := SetHostGPU("", "")
		if len(probed) == 2 {
			undoGPU = SetHostGPU(probed[0], probed[1])
		}
		module := pyrandom.New(host.ModuleSeed)
		undoSeed := setCanvasSeed(func() uint32 { return uint32(module.Randint(1, 4294967295)) })
		plan := planScenario(sc.Kwargs, sc.Special, ph)
		undoSeed()
		undoGPU()
		fingerprintGenerator = nil
		raw, err := json.MarshalIndent(plan, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, name+".json"), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

type goldenGeo struct {
	CountryCode string  `json:"country_code"`
	Timezone    string  `json:"timezone"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
}

type placeholders [][2]string

func (p placeholders) fill(s string) string {
	for _, r := range p {
		s = strings.ReplaceAll(s, r[1], r[0])
	}
	return s
}

// fontsConfName matches the runtime fonts.conf name, which hashes content that
// embeds the checkout path; launch_golden.py masks it the same way.
var fontsConfName = regexp.MustCompile(`fonts-[0-9a-f]{12}\.conf`)

func (p placeholders) mask(s string) string {
	for _, r := range p {
		s = strings.ReplaceAll(s, r[0], r[1])
	}
	return fontsConfName.ReplaceAllString(s, "fonts-<HASH>.conf")
}

type conformancePlan struct {
	// Unmapped names each input goapi cannot express; the plan is then not
	// for the scenario's input, so nothing else is recorded.
	Unmapped []string `json:"unmapped,omitempty"`
	Error    string   `json:"error,omitempty"`
	// ErrorType is the Python exception the error matches, or "refused" for a
	// call goapi's types refuse, or "" for an error that is none of them.
	ErrorType string            `json:"error_type,omitempty"`
	Config    map[string]any    `json:"config,omitempty"`
	Prefs     map[string]any    `json:"prefs,omitempty"`
	Args      []string          `json:"args,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	// Fontconfig is the runtime fonts.conf FONTCONFIG_FILE names, as launch_golden.py records it.
	Fontconfig map[string]string `json:"fontconfig,omitempty"`
	Warnings   int               `json:"warnings"`
}

// pythonException names the Python exception err matches, the most specific first.
func pythonException(err error) string {
	for _, k := range []*errs.Kind{
		errs.UnknownTerritory, errs.InvalidLocale, errs.UnknownIPLocation, errs.Locale,
		errs.InvalidIP, errs.InvalidProxy, errs.InvalidOS, errs.InvalidAddonPath, errs.InvalidPropertyType, errs.NonFirefoxFingerprint, errs.CamoufoxNotInstalled,
	} {
		if errors.Is(err, k) {
			return k.Name()
		}
	}
	return ""
}

func planScenario(kwargs, special map[string]any, ph placeholders) conformancePlan {
	var out conformancePlan
	for k := range special {
		out.Unmapped = append(out.Unmapped, "special:"+k)
	}
	opts, unmapped, refused := scenarioOptions(kwargs, ph)
	out.Unmapped = append(out.Unmapped, unmapped...)
	if len(out.Unmapped) > 0 {
		sort.Strings(out.Unmapped)
		return out
	}
	if len(refused) > 0 {
		// A Go caller cannot make this call: goapi's types refuse it at compile time.
		out.Error = "goapi's types refuse " + strings.Join(refused, ", ")
		out.ErrorType = "refused"
		return out
	}
	// A fixed draw, so a drawn value cannot match Python's by chance in one run and not the next.
	lc := newLaunchConfig(append(opts, WithRand(rand.New(rand.NewPCG(20261001, 579))))...)
	var warn bytes.Buffer
	plan, err := planLaunch(context.Background(), lc, "linux", &warn)
	out.Warnings = strings.Count(warn.String(), leakPrefix)
	if err != nil {
		out.Error = ph.mask(err.Error())
		out.ErrorType = pythonException(err)
		return out
	}
	raw, err := plan.cfg.Marshal()
	if err == nil {
		// Numbers as written: a float64 would print 1.8446744073709552e+19 as an integer.
		dec := json.NewDecoder(strings.NewReader(ph.mask(string(raw))))
		dec.UseNumber()
		err = dec.Decode(&out.Config)
	}
	if err != nil {
		out.Error = "marshal config: " + err.Error()
		return out
	}
	out.Prefs = plan.prefs
	out.Args = plan.args
	out.Env = map[string]string{}
	// The chunks carry the config and prefs compared above, as launch_golden.py leaves them out of env.
	for _, kv := range plan.env {
		k, v, _ := strings.Cut(kv, "=")
		if !strings.HasPrefix(k, "CAMOU_CONFIG_") && !strings.HasPrefix(k, "CAMOU_PREFS_") {
			out.Env[k] = ph.mask(v)
		}
		if k == "FONTCONFIG_FILE" {
			conf, err := os.ReadFile(v)
			if err != nil {
				out.Error = "read fontconfig: " + err.Error()
				return out
			}
			out.Fontconfig = map[string]string{"path": ph.mask(v), "content": ph.mask(string(conf))}
		}
	}
	return out
}

// scenarioOptions maps a launch_options() call onto goapi options, returning
// the inputs it has no option for and those whose value its types cannot hold.
func scenarioOptions(kwargs map[string]any, ph placeholders) ([]Option, []string, []string) {
	var opts []Option
	var unmapped, refused []string
	for k, v := range kwargs {
		ok := true
		switch k {
		case "executable_path":
			if v == nil { // Python's default: the launch looks for CAMOUFOX_EXECUTABLE_PATH
				break
			}
			s, isString := v.(string)
			ok = isString
			opts = append(opts, WithExecutablePath(ph.fill(s)))
		case "env":
			for name, val := range v.(map[string]any) {
				opts = append(opts, WithEnv(name+"="+ph.fill(fmt.Sprint(val))))
			}
		case "os":
			switch o := v.(type) {
			case string:
				opts = append(opts, WithOS(o))
			case []any:
				var oses []string
				for _, item := range o {
					s, isString := item.(string)
					ok = ok && isString
					oses = append(oses, s)
				}
				opts = append(opts, WithOS(oses...))
			default:
				ok = false
			}
		case "webgl_config":
			var pair []string
			ok = remarshal(v, &pair) == nil && len(pair) == 2
			if ok {
				opts = append(opts, WithWebGLConfig(pair[0], pair[1]))
			}
		case "cpu":
			// Python's dict, where a key besides arch and manufacturer, or anything
			// that is not a dict, is a ValueError WithCPU's type cannot express.
			m, isMap := v.(map[string]any)
			var cpu fingerprint.CPU
			for key, val := range m {
				s, isString := val.(string)
				switch {
				case key == "arch" && isString:
					cpu.Arch = s
				case key == "manufacturer" && isString:
					cpu.Manufacturer = s
				default:
					isMap = false
				}
			}
			if !isMap {
				refused = append(refused, k)
				break
			}
			opts = append(opts, WithCPU(cpu))
		case "fingerprint":
			opts = append(opts, WithFingerprint(fingerprint.Fingerprint(v.(map[string]any))))
		case "fingerprint_preset":
			if v == true {
				opts = append(opts, WithRandomPreset())
				break
			}
			var p fingerprint.Preset
			ok = remarshal(v, &p) == nil
			opts = append(opts, WithPreset(p))
		case "i_know_what_im_doing":
			if v.(bool) {
				opts = append(opts, WithIKnowWhatImDoing())
			}
		case "screen":
			var sc struct {
				MinWidth  uint32 `json:"min_width"`
				MaxWidth  uint32 `json:"max_width"`
				MinHeight uint32 `json:"min_height"`
				MaxHeight uint32 `json:"max_height"`
			}
			ok = remarshal(v, &sc) == nil
			opts = append(opts, WithScreen(Screen(sc)))
		case "window":
			var size [2]uint32
			ok = remarshal(v, &size) == nil
			opts = append(opts, WithWindow(size[0], size[1]))
		case "headless":
			b, isBool := v.(bool)
			ok = isBool
			opts = append(opts, WithHeadless(b))
		case "virtual_display":
			opts = append(opts, WithVirtualDisplay(v.(string)))
		case "proxy":
			var p struct{ Server, Username, Password, Bypass string }
			ok = remarshal(v, &p) == nil
			opts = append(opts, WithProxy(proxy.Proxy(p)))
		case "geoip":
			switch g := v.(type) {
			case bool:
				opts = append(opts, WithGeoIP(g))
			case string:
				opts = append(opts, WithGeoIPAddress(g))
			default:
				ok = false
			}
		case "geoip_db":
			opts = append(opts, WithGeoIPDatabase(v.(string)))
		case "config":
			// Whatever the value, a decoded Config holds it: a mistyped one fails the launch.
			cfg := &config.Config{}
			ok = remarshal(v, cfg) == nil
			opts = append(opts, WithConfig(cfg))
		case "fonts":
			var fonts []string
			ok = remarshal(v, &fonts) == nil
			opts = append(opts, WithFonts(fonts...))
		case "custom_fonts_only":
			if v.(bool) {
				opts = append(opts, WithCustomFontsOnly())
			}
		case "block_images":
			if v.(bool) {
				opts = append(opts, WithBlockImages())
			}
		case "block_webrtc":
			if v.(bool) {
				opts = append(opts, WithBlockWebRTC())
			}
		case "block_webgl":
			if v.(bool) {
				opts = append(opts, WithBlockWebGL())
			}
		case "disable_coop":
			if v.(bool) {
				opts = append(opts, WithDisableCOOP())
			}
		case "pin_cpu_cores":
			opts = append(opts, WithPinCPUCores(v.(bool)))
		case "enable_cache":
			if v.(bool) {
				opts = append(opts, WithEnableCache())
			}
		case "allow_addon_new_tab":
			if v.(bool) {
				opts = append(opts, WithAllowAddonNewTab())
			}
		case "allow_webgl":
			// Not a launch_options kwarg: Python hands it to Playwright unread, so no plan changes.
		case "humanize":
			// Humanizing runs in the driver in both launchers, so it changes no launch plan.
			if _, isBool := v.(bool); !isBool {
				refused = append(refused, k)
			}
		case "firefox_user_prefs":
			for name, val := range v.(map[string]any) {
				opts = append(opts, WithFirefoxUserPref(name, val))
			}
		case "args":
			for _, a := range v.([]any) {
				opts = append(opts, WithArgs(a.(string)))
			}
		case "addons":
			for _, a := range v.([]any) {
				opts = append(opts, WithAddons(ph.fill(a.(string))))
			}
		case "ublock":
			if v.(bool) {
				opts = append(opts, WithUBlock())
			}
		case "exclude_addons":
			for _, a := range v.([]any) {
				opts = append(opts, WithExcludeAddons(DefaultAddon(a.(string))))
			}
		case "locale":
			switch l := v.(type) {
			case string:
				opts = append(opts, WithLocale(l))
			case []any:
				var tags []string
				for _, t := range l {
					tags = append(tags, t.(string))
				}
				opts = append(opts, WithLocale(tags...))
			default:
				ok = false
			}
		case "canvas_noise":
			opts = append(opts, WithCanvasPlaceholder(v.(bool)))
		case "main_world_eval":
			opts = append(opts, WithMainWorldEval(v.(bool)))
		case "ff_version":
			opts = append(opts, WithFirefoxVersion(fmt.Sprint(v)))
		case "user_data_dir":
			opts = append(opts, WithUserDataDir(ph.fill(v.(string))))
		default:
			ok = false
		}
		if !ok {
			unmapped = append(unmapped, "kwarg:"+k)
		}
	}
	return opts, unmapped, refused
}

func remarshal(from, to any) error {
	raw, err := json.Marshal(from)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, to)
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}
