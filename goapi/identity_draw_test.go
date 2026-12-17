package camoufox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/juggler"
)

// #587: a launch with no source generates its identity from the fpgen model,
// bounded by the monitor of a headful launch, and only then; a source the
// caller names is used instead.
func TestALaunchGeneratesOnlyAnIdentityNoSourceDescribes(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("", ""))
	fixture := fingerprint.Fingerprint{"navigator": map[string]any{
		"userAgent": "Mozilla/5.0 (X11; Linux x86_64; rv:135.0) Gecko/20100101 Firefox/135.0", "platform": "Linux x86_64"}}
	var asked []*fingerprint.Screen
	fingerprintGenerator = func(_ string, d *fingerprint.Screen) (fingerprint.Fingerprint, error) {
		asked = append(asked, d)
		return fixture, nil
	}
	t.Cleanup(func() { fingerprintGenerator = nil })
	plan := func(opts ...Option) {
		lc := &launchConfig{geoIPTimeout: time.Second}
		for _, o := range append([]Option{WithExecutablePath(exe), WithOS("linux"), WithRand(rand.New(rand.NewPCG(1, 2)))}, opts...) {
			o(lc)
		}
		if _, err := planLaunch(context.Background(), lc, "macos", io.Discard); err != nil {
			t.Fatal(err)
		}
	}

	plan(WithHeadless(true))
	plan(WithHeadless(false), WithDisplay(Display{Width: 1600, Height: 900}))
	if len(asked) != 2 || asked[0] != nil || asked[1] == nil || asked[1].MaxWidth != 1600 || asked[1].MaxHeight != 900 {
		t.Fatalf("generated for %v, want once headless with no bound and once bounded by the 1600x900 monitor", asked)
	}
	asked = nil
	plan(WithHeadless(true), WithRandomPreset())
	plan(WithHeadless(true), WithFingerprint(fixture))
	if len(asked) != 0 {
		t.Errorf("a launch WithRandomPreset or WithFingerprint generated %d identities, want none", len(asked))
	}
}

// #587: across OSes and host core counts, a generated identity presents one OS
// and a GPU fpgen recorded Firefox reporting on it, drawn from its seed.
func TestGeneratedLaunchIdentitiesClaimARecordedGPUOfTheirOS(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("", ""))
	for _, cpus := range []int{2, 8, 16} {
		t.Cleanup(SetHostCPUCount(func() int { return cpus }))
		for _, osName := range []string{"", "windows", "macos", "linux"} {
			for i := uint64(0); i < 12; i++ {
				var renderers []string
				for range 2 {
					lc := &launchConfig{geoIPTimeout: time.Second}
					for _, o := range []Option{WithExecutablePath(exe), WithHeadless(true), WithOS(osName), WithRand(rand.New(rand.NewPCG(i, uint64(cpus))))} {
						o(lc)
					}
					var warn bytes.Buffer
					p, err := planLaunch(context.Background(), lc, "macos", &warn)
					if err != nil {
						t.Fatalf("os %q, %d cores, draw %d: %v", osName, cpus, i, err)
					}
					checkDrawnIdentity(t, p.cfg.NavigatorUserAgent, p.cfg.NavigatorPlatform, p.cfg.WebGLVendor, p.cfg.WebGLRenderer)
					if strings.Contains(warn.String(), "incoherent") {
						t.Errorf("os %q, %d cores, draw %d: %s", osName, cpus, i, warn.String())
					}
					renderers = append(renderers, p.cfg.WebGLRenderer)
				}
				if renderers[0] != renderers[1] {
					t.Errorf("os %q, %d cores, draw %d: one seed drew %q and %q", osName, cpus, i, renderers[0], renderers[1])
				}
			}
		}
	}
}

// #587: a context with no preset is generated too, and draws a GPU of its own
// OS, as generate_context_fingerprint does.
func TestGeneratedContextIdentitiesClaimARecordedGPUOfTheirOS(t *testing.T) {
	b := &Browser{info: juggler.BrowserGetInfoResult{Version: "Firefox/152.0"}, window: launchWindow{outer: [2]uint32{1280, 1040}}}
	fresh := contextRand
	t.Cleanup(func() { contextRand = fresh })
	for _, osName := range []string{"", "windows", "macos", "linux"} {
		for i := range uint64(40) {
			contextRand = func() *rand.Rand { return rand.New(rand.NewPCG(i, 587)) }
			var opts []ContextOption
			if osName != "" {
				opts = append(opts, WithContextOS(osName))
			}
			plan := planOf(t, b, opts...)
			ua := plan.userAgent
			platform, vendor, renderer := initArg(plan.initScript, "setNavigatorPlatform"),
				initArg(plan.initScript, "setWebGLVendor"), initArg(plan.initScript, "setWebGLRenderer")
			checkDrawnIdentity(t, ua, platform, vendor, renderer)
		}
	}
}

func checkDrawnIdentity(t *testing.T, ua, platform, vendor, renderer string) {
	t.Helper()
	osName := fingerprint.TargetOS(ua, "")
	if got := fingerprint.OSFromPlatform(platform); got != osName {
		t.Errorf("user agent %q is %s, platform %q is %s", ua, osName, platform, got)
	}
	if !fingerprint.RecordedGPU(osName, vendor, renderer) {
		t.Errorf("%s identity claims %q / %q, which fpgen never recorded Firefox reporting there", osName, vendor, renderer)
	}
}

// initArg is the string an init script passes to w.<setter>(...).
func initArg(script, setter string) string {
	_, rest, ok := strings.Cut(script, "w."+setter+"(")
	if !ok {
		return ""
	}
	arg, _, _ := strings.Cut(rest, ");")
	var v string
	json.Unmarshal([]byte(arg), &v)
	return v
}

// A GPU the config names is plan_rendering's named GPU: an identity on the
// host's OS keeps it rather than claiming the host's.
func TestANamedGPUIsNotReplacedByTheHosts(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("Apple", "Apple M1, or similar"))
	lc := &launchConfig{geoIPTimeout: time.Second}
	cfg := &config.Config{WebGLVendor: "ATI Technologies Inc.", WebGLRenderer: "Radeon R9 200 Series, or similar"}
	for _, o := range []Option{WithExecutablePath(exe), WithHeadless(true), WithOS("macos"), WithConfig(cfg),
		WithRand(rand.New(rand.NewPCG(1, 2)))} {
		o(lc)
	}
	p, err := planLaunch(context.Background(), lc, "macos", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if p.cfg.WebGLRenderer != "Radeon R9 200 Series, or similar" || lc.claimedHostGPU != nil {
		t.Errorf("renderer %q, claimed host GPU %v: want the named Radeon and no claim", p.cfg.WebGLRenderer, lc.claimedHostGPU)
	}
}

// #587: the generated screen is bounded by the monitor as it is, in its own
// pixels, as launch_options passes get_screen_cons to generate_fingerprint;
// the window's scale applies only when the drawn screen is clamped after.
func TestTheGenerationBoundIsTheMonitorUnscaled(t *testing.T) {
	exe, _ := fakeBundle(t)
	if runtime.GOOS == "windows" {
		exe += ".exe" // LookPath finds only a file with an executable extension there
	}
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(SetHostGPU("", ""))
	var asked []*fingerprint.Screen
	fingerprintGenerator = func(_ string, d *fingerprint.Screen) (fingerprint.Fingerprint, error) {
		asked = append(asked, d)
		return fingerprint.Fingerprint{"navigator": map[string]any{
			"userAgent": "Mozilla/5.0 (X11; Linux x86_64; rv:159.0) Gecko/20100101 Firefox/159.0", "platform": "Linux x86_64"}}, nil
	}
	t.Cleanup(func() { fingerprintGenerator = nil })
	lc := &launchConfig{geoIPTimeout: time.Second}
	for _, o := range []Option{WithExecutablePath(exe), WithFirefoxVersion("159"), WithOS("linux"), WithHeadless(false),
		WithDisplay(Display{Width: 3840, Height: 2160}), WithFirefoxUserPref("layout.css.devPixelsPerPx", "2"),
		WithRand(rand.New(rand.NewPCG(1, 2)))} {
		o(lc)
	}
	if _, err := planLaunch(context.Background(), lc, "linux", io.Discard); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0] == nil || asked[0].MaxWidth != 3840 || asked[0].MaxHeight != 2160 {
		t.Errorf("generated within %+v, want the 3840x2160 monitor unscaled", asked)
	}
}

// #619: an OS list draws one of its OSes, as launch_options(os=[...]), checks
// each item, and narrows to the OSes a WithCPU machine can run.
func TestAnOSListDrawsOneOfItsOSes(t *testing.T) {
	exe := plannedBuild(t)
	t.Cleanup(SetHostGPU("", ""))
	plan := func(i uint64, opts ...Option) (*launchPlan, error) {
		lc := &launchConfig{geoIPTimeout: time.Second}
		for _, o := range append([]Option{WithExecutablePath(exe), WithHeadless(true), WithRand(rand.New(rand.NewPCG(i, 619)))}, opts...) {
			o(lc)
		}
		return planLaunch(context.Background(), lc, "macos", io.Discard)
	}
	drawn := func(oses []string, opts ...Option) map[string]int {
		seen := map[string]int{}
		for i := range uint64(40) {
			p, err := plan(i, append([]Option{WithOS(oses...)}, opts...)...)
			if err != nil {
				t.Fatalf("WithOS(%v), draw %d: %v", oses, i, err)
			}
			seen[fingerprint.TargetOS(p.cfg.NavigatorUserAgent, "")]++
		}
		return seen
	}

	seen := drawn([]string{"macos", "linux"})
	if len(seen) != 2 || seen["macos"] == 0 || seen["linux"] == 0 {
		t.Errorf("WithOS(macos, linux) drew %v, want both and no other OS", seen)
	}
	// An x86 machine runs both OSes here, and the list still decides.
	seen = drawn([]string{"windows", "linux"}, WithCPU(fingerprint.CPU{Arch: "x86"}))
	if len(seen) != 2 || seen["windows"] == 0 || seen["linux"] == 0 {
		t.Errorf("WithOS(windows, linux) with an x86 CPU drew %v, want both and no other OS", seen)
	}
	// An Apple CPU narrows the list to the one OS that has it.
	seen = drawn([]string{"macos", "windows"}, WithCPU(fingerprint.CPU{Manufacturer: "apple"}))
	if len(seen) != 1 || seen["macos"] != 40 {
		t.Errorf("WithOS(macos, windows) with an Apple CPU drew %v, want only macos", seen)
	}
	if _, err := plan(1, WithOS("macos", "Linux")); !errors.Is(err, ErrInvalidOS) {
		t.Errorf("WithOS(macos, Linux) = %v, want ErrInvalidOS", err)
	}
	if _, err := plan(1, WithOS("macos", "beos")); !errors.Is(err, ErrInvalidOS) {
		t.Errorf("WithOS(macos, beos) = %v, want ErrInvalidOS", err)
	}
}
