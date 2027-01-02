// Package camoufox is a native Go launcher and Juggler-protocol driver
// for the Camoufox patched Firefox build. See README.md.
package camoufox

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"math/rand/v2"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lang315/camoufox/goapi/internal/errs"
	"github.com/lang315/camoufox/goapi/pkg/browser"
	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/geoip"
	"github.com/lang315/camoufox/goapi/pkg/juggler"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// Browser is a running Camoufox instance. Obtain one via Launch.
type Browser struct {
	proc browserProc
	conn *juggler.Connection
	root *juggler.Session

	debug bool

	// profileDir is removed by Close only when ownsProfileDir is true --
	// a caller-supplied WithUserDataDir is their data, never ours to delete.
	profileDir     string
	ownsProfileDir bool

	display xDisplay // nil: no display of this Browser's own

	closeOnce sync.Once // Close's teardown runs once, whoever calls it

	mu       sync.Mutex
	contexts map[string]*BrowserContext
	pages    map[string]*Page // by targetId

	defaultCtx *BrowserContext
	info       juggler.BrowserGetInfoResult
	attachSub  juggler.Subscription
	detachSub  juggler.Subscription

	// pageAwaiters hands a NewPage the Page for the target Browser.newPage
	// named, if its attach event has not been seen yet. Guarded by mu.
	pageAwaiters map[string]chan *Page

	humanize *humanizeSetup // nil: every input channel is goapi's own dispatch

	// What NewContext's identities need of the launch, as Python's NewBrowser
	// records it on the browser.
	contextHost    *contextHost // nil: a context may claim any OS and GPU
	cpuArch        string       // the CPU the launch computes as (general.cpu_identity); "" computes as the host
	canvasCovered  bool
	window         launchWindow
	launchFonts    []string
	launchPlatform string // navigator.platform of the launch, whose OS launchFonts belongs to
	unscaled       bool   // the launch renders at a devicePixelRatio of 1
	launchCores    uint32 // navigator.hardwareConcurrency of the launch; 0 is not recorded
	// The host OS against which each context is told its HEVC answer; "" when the
	// caller set the launch's codec keys, which then answer for every context.
	hevcHost string
}

// defaultOS stands in for WithOS when the caller gives none. Only export_test.go sets it, so a
// test run can pin one identity (#310); a launcher user never reaches it.
var defaultOS string

// ensureBrowser is a test seam: main_test.go replaces it so that a test which
// reaches the fetch without isolating the cache fails, not downloads a browser.
var ensureBrowser = browser.Ensure

// Launch spawns the Camoufox binary and connects via the Juggler pipe
// transport. The returned Browser owns the subprocess; call Close.
func Launch(ctx context.Context, opts ...Option) (*Browser, error) {
	done := timed("launch", nil)
	b, err := launch(ctx, opts...)
	// A cancel also kills the browser and closes its pipe, so whichever of the
	// two a step saw first is what it returned; the caller asked for the cancel.
	if err != nil && ctx.Err() != nil && !errors.Is(err, ctx.Err()) {
		err = fmt.Errorf("camoufox: launch stopped by its context: %w (%w)", ctx.Err(), err)
	}
	done(err)
	return b, err
}

// newLaunchConfig is the launch opts describe, over the defaults.
func newLaunchConfig(opts ...Option) *launchConfig {
	lc := &launchConfig{
		geoIPTimeout: 8 * time.Second,
	}
	for _, opt := range opts {
		opt(lc)
	}
	// Python and TypeScript read the same variable the same way (#622).
	if lc.executablePath == "" {
		lc.executablePath = strings.TrimSpace(os.Getenv("CAMOUFOX_EXECUTABLE_PATH"))
	}
	return lc
}

func launch(ctx context.Context, opts ...Option) (*Browser, error) {
	lc := newLaunchConfig(opts...)
	hum, err := newHumanizeSetup(lc.humanize)
	if err != nil {
		return nil, err
	}
	// Launch prepends its own -profile and Firefox honors the FIRST
	// occurrence, so a caller-supplied one here would be dropped without a
	// word -- and because lc.userDataDir stays empty, the profile Firefox
	// actually uses is our temp dir, which Close deletes. A caller relying on
	// WithArgs("-profile", dir) for persistence would silently get none at
	// all. Fail loudly instead. (-P is Firefox's named-profile flag, different
	// semantics, deliberately not covered.)
	for _, a := range lc.args {
		if a == "-profile" || a == "--profile" {
			return nil, errors.New("camoufox: -profile is managed by Launch and cannot be passed via WithArgs; use WithUserDataDir to run against a specific profile directory")
		}
	}
	_ = runtime.GOOS // pipe wiring is build-tag dispatched

	// No path from the caller or the environment: the build this library is
	// paired with, installed on first use, as the other launchers do.
	if lc.executablePath == "" {
		if lc.executablePath, err = ensureBrowser(ctx, os.Stderr); err != nil {
			return nil, err
		}
	}

	// The display is up before the launch is planned, because the plan's host
	// GPU probe renders on it, and every failure from here on stops it.
	var display xDisplay
	var gpuDisp *gpuDisplay
	launched := false
	if lc.requireGPU != nil && !lc.virtualGPU {
		return nil, errors.New("camoufox: WithRequireGPU applies to WithVirtualGPU only")
	}
	if lc.virtualGPU {
		if lc.headless || lc.managedDisplay || lc.virtualDisplay != "" {
			return nil, errors.New("camoufox: WithVirtualGPU starts its own display and runs a headful browser, " +
				"so it cannot be combined with WithHeadless(true), WithManagedDisplay or WithVirtualDisplay")
		}
		g, err := selectedGPU(lc.gpu)
		if err != nil {
			return nil, err
		}
		gd, err := startGPUDisplay(ctx, g, lc.debug, lc.requireGPU == nil || *lc.requireGPU)
		if err != nil {
			return nil, err
		}
		display, gpuDisp = gd, gd
		defer func() {
			if !launched {
				display.kill()
			}
		}()
		lc.virtualDisplay = display.name()
		if lc.firefoxUserPrefs == nil {
			lc.firefoxUserPrefs = map[string]any{}
		}
		for k, v := range gpuPrefs {
			if _, set := lc.firefoxUserPrefs[k]; !set {
				lc.firefoxUserPrefs[k] = v
			}
		}
	}
	if lc.managedDisplay {
		if lc.headless {
			return nil, errors.New("camoufox: WithManagedDisplay runs a headful browser and cannot be combined with WithHeadless(true)")
		}
		if lc.virtualDisplay != "" {
			return nil, errors.New("camoufox: WithManagedDisplay starts its own display and cannot be combined with WithVirtualDisplay")
		}
		vd, err := startVirtualDisplay(ctx, lc.debug)
		if err != nil {
			return nil, err
		}
		display = vd
		defer func() {
			if !launched {
				display.kill()
			}
		}()
		lc.virtualDisplay = display.name()
	}

	hostOS := config.HostOS()
	plan, err := planLaunch(ctx, lc, hostOS, os.Stderr)
	if err != nil {
		return nil, err
	}

	if hum != nil {
		if err := hum.useOS(fingerprint.TargetOS(plan.cfg.NavigatorUserAgent, hostOS)); err != nil {
			return nil, err
		}
	}

	// The Juggler bootstrap requires --juggler-pipe; --no-remote is
	// recommended so a stale profile lock cannot redirect commands to an
	// existing instance.
	// Without an explicit -profile, Firefox falls back to a persistent default
	// profile keyed per install path, so prefs and browsing state leak between
	// launches that callers expect to be independent (#50).
	profileDir := lc.userDataDir
	ownsProfileDir := false
	if profileDir == "" {
		profileDir, err = os.MkdirTemp("", "camoufox-profile-")
		if err != nil {
			return nil, fmt.Errorf("camoufox: create profile dir: %w", err)
		}
		ownsProfileDir = true
	} else if err := os.MkdirAll(profileDir, 0o700); err != nil {
		// Firefox on Linux refuses a -profile that does not exist.
		return nil, fmt.Errorf("camoufox: create user data dir: %w", err)
	}
	defer func() {
		if ownsProfileDir && !launched {
			_ = os.RemoveAll(profileDir)
		}
	}()

	args := append([]string{"--juggler-pipe", "--no-remote", "-profile", profileDir}, plan.args...)
	cmd := exec.CommandContext(ctx, lc.executablePath, args...)
	cmd.Env = plan.env

	parentRead, parentWrite, closePipes, err := setupPipes(cmd)
	if err != nil {
		return nil, err
	}

	var out *os.File // the browser's stdout and stderr; nil discards them
	if lc.debug {
		out = os.Stderr
	} else if captureDir != "" {
		if out, err = createBrowserLog(); err != nil {
			_ = closePipes()
			return nil, err
		}
		defer out.Close()
	}
	if out != nil {
		cmd.Stdout, cmd.Stderr = out, out
	} else {
		cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	}

	// startBrowser spawns the child and releases the parent's copy of
	// the child-side pipe handles. On Windows this is a raw
	// CreateProcessW that wires the juggler pipe to CRT fds 3/4; on Unix
	// it is cmd.Start() with fd 3/4 inherited via ExtraFiles.
	proc, err := startBrowser(cmd, plan.pinCores)
	if err != nil {
		_ = closePipes()
		return nil, fmt.Errorf("camoufox: start: %w", err)
	}

	pipe := juggler.NewPipe(parentRead, parentWrite, closePipes)
	conn := juggler.NewConnection(pipe)
	if trace != nil {
		conn.KeepRecent(200)
	}
	b := &Browser{
		proc:           proc,
		conn:           conn,
		root:           conn.RootSession(),
		debug:          lc.debug,
		profileDir:     profileDir,
		ownsProfileDir: ownsProfileDir,
		display:        display,
		contexts:       make(map[string]*BrowserContext),
		pages:          make(map[string]*Page),
		pageAwaiters:   make(map[string]chan *Page),
		humanize:       hum,
		canvasCovered:  lc.canvasCovered,
	}
	b.recordLaunch(plan, hostOS, lc.headless, display != nil)
	b.subscribeAttach()

	if err := b.enable(ctx, plan.prefs); err != nil {
		_ = b.Close()
		return nil, err
	}
	if lc.proxy != nil {
		if err := b.applyBrowserProxy(ctx, lc.proxy); err != nil {
			_ = b.Close()
			return nil, err
		}
	}
	if gpuDisp != nil {
		if err := gpuDisp.prove(ctx, b, lc.userDataDir != "", os.Stderr); err != nil {
			_ = b.Close()
			return nil, err
		}
	}
	launched = true
	return b, nil
}

// recordLaunch records what NewContext's identities need of the launch.
func (b *Browser) recordLaunch(plan *launchPlan, hostOS string, headless, virtualDisplay bool) {
	b.contextHost = plan.contextHost
	b.cpuArch = launchCPUArch(plan.prefs)
	b.window = newLaunchWindow(plan.cfg, hostOS, headless, virtualDisplay)
	b.launchFonts = plan.cfg.Fonts
	b.launchPlatform = plan.cfg.NavigatorPlatform
	b.launchCores = orZeroU(plan.cfg.NavigatorHardwareConcurrency)
	b.hevcHost = plan.hevcHost
	b.unscaled = plan.unscaled
}

// launchPlan is what a launch hands the browser: the identity, the command-line
// arguments after the profile, the environment and the prefs.
type launchPlan struct {
	cfg   *config.Config
	args  []string
	env   []string
	prefs map[string]any
	// The machine every context claims, for a launch whose canvas renders as
	// the host's (utils.host_identity): only one that left the canvas mode to
	// the rendering plan, as a caller who chose it keeps their contexts as
	// they ask.
	contextHost *contextHost
	hevcHost    string // Browser.hevcHost
	unscaled    bool   // Browser.unscaled
	// The cores the browser is pinned to (0: all of them).
	pinCores int
}

// canPinCores is cpu_affinity.supported: whether a host of hostOS can run the
// browser on a subset of its cores. macOS has no affinity API.
func canPinCores(hostOS string) bool { return hostOS == "linux" || hostOS == "windows" }

// coreCountNote is fingerprints.core_count_note: where the core count a launch
// was refused over came from, and what changes it. machine is what has to report
// it, other what else to pass.
func coreCountNote(userSet, pin bool, hostOS, machine, other string) string {
	if userSet {
		return "You set that count; set one " + machine + " reports, or " + other + "."
	}
	fix := "Pass WithPinCPUCores(true) to draw a count and pin the browser to it, or " + other + " (or none)"
	switch {
	case !canPinCores(hostOS):
		fix = "This host cannot pin the browser to fewer cores, so " + other + " (or none)"
	case pin:
		return "WithPinCPUCores kept the count this identity drew; " + other + " (or none)."
	}
	return "That is this host's logical core count: a page times parallel workers and measures it, " +
		"so the launcher reports no other. " + fix + ", or run on a host whose count " + machine + " reports."
}

// launchCPUArch is utils.launch_cpu_arch: the CPU architecture the launch's
// general.cpu_identity computes as, or "" for the host's own.
func launchCPUArch(prefs map[string]any) string {
	switch pref := prefs["general.cpu_identity"].(type) {
	case int:
		return fingerprint.CPUArchOfPref(pref)
	case float64:
		return fingerprint.CPUArchOfPref(int(pref))
	}
	return ""
}

// planLaunch computes the launch for a host of hostOS (config.HostOS's
// vocabulary) without starting the browser, writing its leak warnings to warn.
// It fills lc in place: the resolved executablePath, and the os and
// firefoxVersion it defaults. The geo lookups go through geoLookup and
// hostIPv6Location.
//
// Still read from this machine, whatever hostOS says: the executable and its
// application.ini; the environment (os.Environ without WithEnv,
// CAMOUFOX_NO_GENERIC_PREFS, WINDIR and its Fonts\SegUIVar.ttf); and, when
// hostOS is linux, the bundle's fontconfig and fonts directories, with the
// generated conf written to the user cache dir.
func planLaunch(ctx context.Context, lc *launchConfig, hostOS string, warn io.Writer) (*launchPlan, error) {
	for _, name := range lc.os {
		if err := checkValidOS(name); err != nil {
			return nil, err
		}
	}
	callerScale, err := checkScalePref(lc.firefoxUserPrefs)
	if err != nil {
		return nil, err
	}
	lc.callerRenderedScale = callerScale
	// WithCPU names the OSes itself, as _os_for_cpu does before this check.
	if lc.webglConfig != nil && len(lc.os) == 0 && lc.cpu == nil {
		return nil, errors.New("camoufox: OS must be set when using WithWebGLConfig")
	}
	// Firefox locates libxul from the path it is started with: a ".." component
	// or a symlink to the binary makes the macOS app exit with
	// "Couldn't load XPCOM." (#362).
	exe, err := exec.LookPath(lc.executablePath) // a bare name searches PATH, as exec does
	if err == nil {
		exe, err = filepath.Abs(exe)
	}
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return nil, fmt.Errorf("camoufox: resolve executable path: %w", err)
	}
	lc.executablePath = exe
	if err := confirmAddonPaths(lc.addons); err != nil {
		return nil, err
	}
	// launch_options raises this before any geoip work, and checks a caller's
	// fingerprint first.
	if lc.customFontsOnly && len(lc.fonts) == 0 {
		if lc.fingerprint != nil && !lc.iKnow {
			if err := lc.fingerprint.CheckFirefox(); err != nil {
				return nil, fmt.Errorf("camoufox: %w", err)
			}
		}
		return nil, errors.New("camoufox: WithCustomFontsOnly needs the fonts from WithFonts")
	}

	// The launch fills the config in, so it works on a copy, as launch_options
	// does: a caller's Config reused for another launch carries nothing over.
	cfg := &config.Config{}
	if lc.cfg != nil {
		*cfg = *lc.cfg
		cfg.Extra = maps.Clone(cfg.Extra)    // written in place
		cfg.Addons = slices.Clip(cfg.Addons) // appended to
	}
	// The caller's values only: what the launch draws is typed by Config.
	schema, err := config.ReadSchema(buildFile(exe, "properties.json"))
	if err != nil {
		return nil, fmt.Errorf("camoufox: read the browser's property schema: %w", err)
	}
	if err := schema.Validate(cfg); err != nil {
		return nil, err
	}
	// Everything below reads the named fields, and the draw writes them.
	if err := cfg.Promote(schema); err != nil {
		return nil, fmt.Errorf("camoufox: %w", err)
	}
	if err := fingerprint.RefuseEmptyIdentity(cfg); err != nil {
		return nil, fmt.Errorf("camoufox: %w", err)
	}

	// The card a headless browser on Linux draws on.
	if err := nameHeadlessGPU(lc, hostOS, warn); err != nil {
		return nil, err
	}

	quiet := warn // the warnings i_know_what_im_doing silences in Python
	if lc.iKnow {
		quiet = io.Discard
	}
	// The caller's own values, before geoip or the fingerprint add to them.
	manual, err := manualConfigWarnings(cfg)
	if err != nil {
		return nil, err
	}
	emitLeakWarnings(quiet, manual...)
	emitLeakWarnings(quiet, blockingWarnings(lc)...)
	// fingerprints.py drop_audio_seed: a released browser would noise with it.
	if _, ok := cfg.Extra["audio:seed"]; ok {
		delete(cfg.Extra, "audio:seed")
		fmt.Fprint(warn, "camoufox: FutureWarning: ", warningTexts["audio_seed_removed"], "\n")
	}

	// The monitor bounds a headful window only; headless has none to overflow.
	// The scale is the one the window renders at for the identity's ratio.
	// WithDisplay names the monitor; without it the host's is measured, as get_screen_cons
	// does, and a host that cannot be probed leaves the window unbounded.
	// WithScreen bounds the draw on every launch and takes the place of the
	// monitor's size, not of its visible height (utils.py's screen_cons and
	// host_visible_height).
	bound := lc.screen
	var monitor *Display
	var display func(ratio *float64) *fingerprint.Display
	if !lc.headless && lc.virtualDisplay == "" {
		if monitor = lc.display; monitor == nil && hasDisplay(hostOS, baseEnv(lc)) {
			monitor = hostDisplay()
		}
	}
	if s := lc.screen; s != nil && !lc.headless && lc.virtualDisplay == "" {
		capped := Display{Width: s.MaxWidth, Height: s.MaxHeight}
		if monitor != nil {
			capped.VisibleHeight = monitor.VisibleHeight
		}
		monitor = &capped
	} else if monitor != nil && monitor.Width > monitor.Height {
		// A measured portrait or square monitor shrinks nothing (#700), so it
		// bounds no draw either: the draw would be held to screens that fit it
		bound = &fingerprint.Screen{MaxWidth: monitor.Width, MaxHeight: monitor.Height}
	}
	if monitor != nil {
		display = func(ratio *float64) *fingerprint.Display {
			return displayBound(*monitor, physicalScale(hostOS, lc.callerRenderedScale, ratio), lc.screen == nil)
		}
	}

	// The keys the caller set, which coherence repairs leave as passed.
	keep, err := fingerprint.CallerKeys(cfg)
	if err != nil {
		return nil, err
	}
	// With no identity drawn, a config naming a user agent still pins the
	// locale's salt. utils.py hashes it before the launch writes into it, so it is
	// taken here, before the canvas seed, the addons and the prefs.
	var skipSalt uint64
	skipPinned := false
	if lc.skipFingerprint {
		if skipSalt, skipPinned, err = fingerprint.PinnedSalt(cfg, fingerprint.Options{Fingerprint: lc.fingerprint, Preset: lc.preset}); err != nil {
			return nil, err
		}
	}
	var salt uint64
	// The seed of the locale draw, from the identity as Generate left it, as the
	// voices' is: nothing after it moves it.
	var localeSeed uint64
	userNavigator := false // the caller set a navigator. key
	// A drawn locale's voices are drawn again below, with the seed Generate used.
	var voiceSeed uint64
	voicesOS := ""
	userSetAcceptEncoding := cfg.HeadersAcceptEncoding != ""
	// Read before Generate writes the launcher's own claim.
	callerCodecs := len(cfg.MediaCanPlayType) > 0 || len(cfg.MediaDecodingInfo) > 0 ||
		cfg.Has("mediaCapabilities:canPlayType") || cfg.Has("mediaCapabilities:decodingInfo")

	// Fingerprint injection (skipped if caller passed a complete
	// config or asked to skip).
	if !lc.skipFingerprint {
		if len(lc.os) == 0 && defaultOS != "" {
			lc.os = []string{defaultOS}
		}
		if lc.firefoxVersion == "" {
			if lc.firefoxVersion, err = buildFirefoxVersion(lc.executablePath); err != nil {
				return nil, err
			}
		} else {
			emitLeakWarnings(quiet, leakWarning("ff_version"))
		}
		if lc.fingerprint != nil && !lc.iKnow {
			if err := lc.fingerprint.CheckFirefox(); err != nil {
				return nil, fmt.Errorf("camoufox: %w", err)
			}
			emitLeakWarnings(warn, leakWarning("custom_fingerprint"))
		}
		if userNavigator, err = fingerprint.DomainSet(cfg, "navigator."); err != nil {
			return nil, err
		}
		// Python's _os_for_cpu: the OS a machine with the named CPU can run.
		fits, intelMac := lc.os, false
		if lc.cpu != nil {
			// A caller's fingerprint or preset brings its own OS, whatever WithOS draws.
			var cores int
			if lc.fingerprint == nil && lc.preset == nil {
				if cores, err = reportedCoreCount(cfg, userNavigator, lc.pinCPUCores && canPinCores(hostOS)); err != nil {
					return nil, err
				}
			}
			note := coreCountNote(userNavigator, lc.pinCPUCores, hostOS, "an Intel Mac", "pass another os")
			if fits, err = fingerprint.OSForCPU(*lc.cpu, lc.os, cores, note); err != nil {
				return nil, fmt.Errorf("camoufox: %w", err)
			}
			if slices.Contains(fits, "macos") {
				resolved, err := fingerprint.ResolveCPU(*lc.cpu, "macos")
				if err != nil {
					return nil, fmt.Errorf("camoufox: %w", err)
				}
				intelMac = resolved.Arch == "x86"
			}
		}
		osName, oneOf := "", fits
		if len(fits) == 1 {
			osName, oneOf = fits[0], nil
		}
		fpOpts := fingerprint.Options{
			OS:             osName,
			OneOf:          oneOf,
			IntelMac:       intelMac,
			Unscaled:       lc.rendersUnscaled(cfg),
			FirefoxVersion: lc.firefoxVersion,
			Rand:           lc.rand,
			Headless:       lc.headless,
			Bound:          bound,
			Display:        display,
			DevPixelsPerPx: lc.callerRenderedScale,
			HostOS:         hostOS,
			HostCPUs:       hostCPUCount(),
			PinCPUCores:    lc.pinCPUCores && canPinCores(hostOS),
			CPU:            lc.cpu,
			FreshSalt:      freshSalt,
			Preset:         lc.preset,
			RandomPreset:   lc.randomPreset,
			Fingerprint:    lc.fingerprint,
			Window:         lc.window,
			Generator:      fingerprintGenerator,
		}
		if fpOpts.FreshSalt == nil {
			fpOpts.FreshSalt = freshSaltFrom(lc.rand)
		}
		// The salt seeds the GPU drawn below, once the identity is final.
		if salt, err = fingerprint.Salt(cfg, fpOpts); err != nil {
			return nil, err
		}
		userVoices, err := fingerprint.DomainSet(cfg, "voices")
		if err != nil {
			return nil, err
		}
		if err := fingerprint.Generate(cfg, fpOpts); err != nil {
			return nil, fmt.Errorf("camoufox: generate fingerprint: %w", err)
		}
		if !userVoices {
			voicesOS = fingerprint.TargetOS(cfg.NavigatorUserAgent, hostOS)
			voiceSeed = uint64(fingerprint.IdentitySeed(cfg, salt))
		}
		localeSeed = fingerprint.LocaleSeed(cfg, salt)
	} else if lc.webglConfig != nil {
		return nil, errors.New("camoufox: WithWebGLConfig names the identity's GPU, so it cannot combine with WithNoFingerprint")
	} else if lc.cpu != nil {
		return nil, errors.New("camoufox: WithCPU draws the identity's CPU, so it cannot combine with WithNoFingerprint")
	}
	// utils.py adds the caller's fonts to the identity's list (the draw, or the
	// config's), after it and without repeats; custom_fonts_only claims them alone.
	if len(lc.fonts) > 0 {
		if lc.customFontsOnly {
			cfg.Fonts = lc.fonts
		} else {
			// A fresh slice: it dedupes the identity's list too, and never appends into the caller's.
			cfg.Fonts = fingerprint.AppendMissing(nil, slices.Concat(cfg.Fonts, lc.fonts))
		}
	}
	if lc.customFontsOnly {
		emitLeakWarnings(quiet, "custom_fonts_only")
	}
	// Firefox's own Accept-Encoding is already what the identity claims, and a
	// forced one sends br and zstd over plain http (utils.py, #609).
	if !userSetAcceptEncoding {
		cfg.HeadersAcceptEncoding = ""
	}
	// geoip is looked up after the salt and the fingerprint, as in Python, so it
	// moves no draw of the identity (#686). applyGeo writes after the canvas seed.
	geoIP := lc.geoIP != nil && *lc.geoIP
	if lc.geoIP == nil && lc.proxy != nil && !strings.Contains(lc.proxy.Server, "localhost") &&
		(cfg.GeolocationLatitude == nil || cfg.GeolocationLongitude == nil) {
		geoIP = true
	}
	var geo *proxy.GeoInfo
	if geoIP { // without a proxy, the host's own public IP, as Python's public_ip()
		if err := wholePosition(cfg); err != nil {
			return nil, err
		}
		var err error
		if lc.geoIPAddr != "" {
			if net.ParseIP(lc.geoIPAddr) == nil {
				return nil, errs.Tag(errs.InvalidIP, fmt.Errorf("camoufox: WithGeoIPAddress: %q is not an IPv4 or IPv6 address", lc.geoIPAddr))
			}
			geo, err = locate(ctx, lc.geoIPAddr, lc.geoIPDB, warn)
		} else {
			geo, err = geoLookup(ctx, lc.proxy, lc.geoIPDB, lc.geoIPTimeout, warn)
		}
		if err != nil {
			return nil, fmt.Errorf("camoufox: resolve geo: %w", err)
		}
		// A country with no locale data fails here, when the caller set no
		// locale, before the IPv6 check, as in Python: on a copy, so nothing is written.
		probe := *cfg
		if err := applyGeo(&probe, geo, localeSeed, lc.blockWebRTC, len(lc.locale) > 0); err != nil {
			return nil, err
		}
		// Without a proxy, a site that has an IPv6 address sees this host's, not
		// the IPv4 address the identity was drawn from.
		if lc.proxy == nil && net.ParseIP(geo.IP).To4() != nil {
			keep, err := keepsIPv6(ctx, geo, lc.geoIPDB, lc.geoIPTimeout, quiet)
			if err != nil {
				return nil, err
			}
			if !keep {
				cfg.NetworkIPv4Only = config.Bool(true)
			}
		}
	}

	if lc.debug {
		cfg.Debug = config.Bool(true)
	}
	// After the salt and the caller's keys, where utils.py writes main_world_eval
	// (#733). Its set_into leaves the caller's key; the two below have no Python option and win.
	if lc.mainWorldEval && cfg.AllowMainWorld == nil {
		cfg.AllowMainWorld = config.Bool(true)
	}
	if n := lc.canvasNoise; n != nil {
		cfg.CanvasNoiseDensity, cfg.CanvasNoiseStrength = config.Float64(n.density), config.Uint32(n.strength)
	}
	if lc.webrtcLocalIPv4 != "" {
		cfg.WebRTCLocalIPv4 = lc.webrtcLocalIPv4
	}
	if lc.webrtcLocalIPv6 != "" {
		cfg.WebRTCLocalIPv6 = lc.webrtcLocalIPv6
	}
	if lc.allowAddonNewTab && cfg.AllowAddonNewtab == nil {
		cfg.AllowAddonNewtab = config.Bool(true)
	}
	if len(lc.addons) > 0 {
		cfg.Addons = append(cfg.Addons, lc.addons...)
	}
	if lc.ublock {
		cfg.Addons = append(cfg.Addons, defaultAddons(lc.executablePath, lc.excludeAddons, warn)...)
	}

	// Detection-risk warnings (mirrors pythonlib LeakWarning). Evaluated
	// after the fingerprint; applyGeo writes its keys before launchWarnings reads them.
	// A launch WithNoFingerprint presents the host as it is, so nothing is planned.
	gpuDrawn := false // no renderer named or claimed from the host
	lc.canvasCovered = coversCanvas(lc.canvasPlaceholder)
	if !lc.skipFingerprint {
		targetOS := fingerprint.TargetOS(cfg.NavigatorUserAgent, hostOS)
		// A GPU the source brought that this identity cannot have is dropped
		// before plan_rendering asks whether one is named, as
		// drop_incoherent_source_values runs before it.
		dropped, err := fingerprint.DropIncoherentSourceValues(cfg, targetOS, keep)
		if err != nil {
			return nil, err
		}
		warnKeptIncoherent(warn, dropped)
		// The names the caller or a preset gave, as plan_rendering's named_gpus.
		// The config's are kept over WithWebGLConfig's device, so both must be
		// the host's.
		var namedGPUs []gpu
		claimed := gpu{cfg.WebGLVendor, cfg.WebGLRenderer}
		if pin := lc.webglConfig; pin != nil {
			namedGPUs = append(namedGPUs, *pin)
			claimed = gpu{cmp.Or(claimed[0], pin[0]), cmp.Or(claimed[1], pin[1])}
		}
		if claimed[0] != "" && claimed[1] != "" {
			namedGPUs = append(namedGPUs, claimed)
		}
		webglOff, _ := lc.firefoxUserPrefs["webgl.disabled"].(bool)
		webglOff = webglOff || lc.blockWebGL
		probed := false
		var read *gpu
		card := failedCard{lc.executablePath, lc.automaticNode}
		plan := func(automatic bool) (err error) {
			lc.canvasCovered, lc.claimedHostGPU, err = planRendering(
				targetOS, hostOS, lc.canvasPlaceholder, namedGPUs, webglOff,
				func() (*gpu, error) {
					probed = true
					if automatic {
						read = probeAutomaticCard(ctx, lc, card, warn)
						return read, nil
					}
					read, err = hostGPU(ctx, lc)
					// planRendering covers a named GPU the probe cannot confirm.
					if err != nil && len(namedGPUs) > 0 {
						fmt.Fprintf(warn, "camoufox: probing the host's GPU failed, using the canvas placeholder: %v\n", err)
					}
					return read, err
				},
			)
			return err
		}
		// A card nobody named never makes the claims worse than naming none does. It
		// is kept when the probe on it reads a GPU the identity can claim, or,
		// unprobed, when nothing claimed can contradict its pixels
		// (`headless-linux-draws-on-the-boot-card` in ci/tribal-rules.yml).
		kept := false
		if _, failed := failedCards.Load(card); lc.automaticNode != "" && !failed {
			lc.renderNode = renderNodeEnv + lc.automaticNode
			if err := plan(true); err != nil {
				return nil, err
			}
			if h := lc.claimedHostGPU; !probed {
				kept = lc.canvasCovered || webglOff || len(namedGPUs) == 0
			} else if h != nil && !fingerprint.SoftwareRenderer(h[1]) {
				onCard := *cfg
				onCard.WebGLRenderer = h[1]
				kept = fingerprint.CheckCPU(&onCard, fingerprint.CPU{}, targetOS, "") == nil
			}
		}
		if !kept {
			if lc.automaticNode != "" {
				lc.renderNode = ""
			}
			if err := plan(false); err != nil {
				return nil, err
			}
		}
		if read != nil && fingerprint.SoftwareRenderer(read[1]) {
			warnGPUDrawsInSoftware(warn, lc, read[1])
		}
		if h := lc.claimedHostGPU; h != nil {
			cfg.WebGLVendor, cfg.WebGLRenderer = h[0], h[1]
		}
		// Not namedGPUs: any named renderer fixes the CPU, while named_gpus decides the canvas only.
		gpuDrawn = lc.webglConfig == nil && cfg.WebGLRenderer == "" && lc.claimedHostGPU == nil
		if !webglOff {
			// The device behind the named, claimed or drawn GPU, as the webgl
			// branch of launch_options: a GPU fpgen never recorded fails the launch.
			var webgl2 bool
			seed := uint64(fingerprint.IdentitySeed(cfg, salt))
			if pin := lc.webglConfig; pin != nil {
				webgl2, err = fingerprint.DrawWebGLPinned(cfg, targetOS, seed, pin[0], pin[1])
			} else {
				webgl2, err = fingerprint.DrawWebGL(cfg, targetOS, seed)
			}
			if err != nil {
				return nil, fmt.Errorf("camoufox: %w", err)
			}
			lc.webgl2Enabled = &webgl2
		}
		// The CPU follows the GPU, so it is drawn once the GPU is final. A CPU the
		// caller named that the GPU contradicts is no machine at all.
		if lc.cpu != nil {
			if err := fingerprint.CheckCPU(cfg, *lc.cpu, targetOS, coreCountNote(userNavigator, lc.pinCPUCores, hostOS, "an AMD CPU", "pass an Intel CPU to WithCPU")); err != nil {
				return nil, fmt.Errorf("camoufox: %w", err)
			}
		}
		if err := fingerprint.SetCPUDefault(cfg, targetOS, fingerprint.IdentitySeed(cfg, salt)); err != nil {
			return nil, err
		}
	}
	// Every identity passes the whole-identity checks, whatever built it: a
	// config written by hand WithNoFingerprint too.
	incoherent, err := fingerprint.ApplyCoherence(cfg, fingerprint.TargetOS(cfg.NavigatorUserAgent, hostOS), keep)
	if err != nil {
		return nil, err
	}
	warnKeptIncoherent(warn, incoherent)
	warnOtherFirefox(warn, cfg, keep, lc.executablePath)
	warnAppleSiliconOverHost(quiet, cfg, fingerprint.TargetOS(cfg.NavigatorUserAgent, hostOS), keep, gpuDrawn, hostCPUCount())
	if lc.debug {
		for _, v := range incoherent {
			fmt.Fprintf(warn, "camoufox: incoherent identity (%s): %s\n", v.Rule, v.Detail)
		}
	}
	// The window as the identity finally claims it, after coherence's repairs,
	// as utils.py measures the fit after coherence.apply.
	if display != nil {
		if err := checkWindowFits(cfg, *monitor, physicalScale(hostOS, lc.callerRenderedScale, cfg.WindowDevicePixelRatio)); err != nil {
			return nil, err
		}
	}
	seedUncoveredCanvas(cfg, lc.canvasCovered, lc.rand)
	if lc.skipFingerprint && (geo != nil || len(lc.locale) > 0) {
		// No identity was drawn, but the locale still is: from the salt the caller's
		// config pins, else from a fresh one, taken after the canvas seed so a launch
		// with no locale draws what it did before.
		if skipPinned {
			salt = skipSalt
		} else {
			fresh := freshSalt
			if fresh == nil {
				fresh = freshSaltFrom(lc.rand)
			}
			salt = *fresh
		}
		localeSeed = fingerprint.LocaleSeed(cfg, salt)
	}
	// The locale is drawn from the identity's seed, as Python draws it, so it
	// moves no draw of the identity and a pinned identity keeps its language.
	if geo != nil {
		if err := applyGeo(cfg, geo, localeSeed, lc.blockWebRTC, len(lc.locale) > 0); err != nil {
			return nil, err
		}
	}
	emitLeakWarnings(warn, launchWarnings(cfg, lc.proxy, false)...)
	if len(lc.locale) > 0 {
		if err := applyLocale(cfg, lc.locale, localeSeed, warn); err != nil {
			return nil, err
		}
	}
	if (geo != nil || len(lc.locale) > 0) && len(cfg.Voices) > 0 && voicesOS != "" {
		if cfg.Voices, err = fingerprint.RandomVoices(voicesOS, fingerprint.VoiceLocale(cfg), voiceSeed); err != nil {
			return nil, err
		}
	}
	// canvas_noise follows the locale's warning, as in launch_options.
	emitLeakWarnings(warn, launchWarnings(cfg, nil, lc.canvasCovered && !lc.iKnow)...)

	// Only the user agent this launch drew: a caller's, a preset's and a saved
	// fingerprint's stay theirs. After every seeded draw.
	drawn := !lc.skipFingerprint && lc.fingerprint == nil && lc.preset == nil && !lc.randomPreset
	if drawn && !keep["navigator.userAgent"] {
		appVersion := cfg.NavigatorAppVersion
		fingerprint.PresentUbuntuFirefox(cfg)
		if keep["navigator.appVersion"] {
			cfg.NavigatorAppVersion = appVersion
		}
	}

	// Again for a preset's or geoip's zone, as validate_config sees the whole config.
	if cfg.Timezone != "" {
		if err := config.ValidateTimezone(cfg.Timezone); err != nil {
			return nil, err
		}
	}

	setWindowsKeyboard(cfg, fingerprint.TargetOS(cfg.NavigatorUserAgent, hostOS), hostOS)
	envVars, err := cfg.EnvVars(hostOS)
	if err != nil {
		return nil, err
	}

	var args []string
	if lc.headless {
		args = append(args, "--headless")
	}
	// No startup window, as Playwright's non-persistent launch: with one, the first NewPage window
	// waited seconds behind it on Windows (#454).
	if !slices.ContainsFunc(lc.args, func(a string) bool { return strings.TrimLeft(a, "-") == "silent" }) {
		args = append(args, "-silent")
	}
	args = append(args, lc.args...)

	env, prefs, err := launchEnv(lc, cfg, envVars, hostOS)
	if err != nil {
		return nil, err
	}
	plan := &launchPlan{cfg: cfg, args: args, env: env, prefs: prefs, unscaled: lc.rendersUnscaled(cfg)}
	// A launch WithNoFingerprint claims no decoders, so its contexts claim none either.
	if !callerCodecs && !lc.skipFingerprint {
		plan.hevcHost = hostOS
	}
	if !lc.skipFingerprint && lc.canvasPlaceholder == nil && !lc.canvasCovered {
		plan.contextHost = &contextHost{os: hostOS, gpu: lc.claimedHostGPU}
	}
	if canPinCores(hostOS) {
		n, err := fingerprint.ClaimedCores(cfg)
		if err != nil {
			return nil, err
		}
		if n >= 1 && n < hostCPUCount() {
			plan.pinCores = n
		}
	}
	return plan, nil
}

// launchPrefs returns the prefs this launch sets. Browser.enable sends them after
// startup; launchEnv hands them to camoufox.cfg for startup as well (#559).
func launchPrefs(lc *launchConfig, cfg *config.Config, hostOS string) map[string]any {
	// Caller-supplied prefs override these via the lc.firefoxUserPrefs map
	// (last-write-wins below).
	prefs := map[string]any{}
	// #162: see genericFamilies. CAMOUFOX_NO_GENERIC_PREFS=1 is a test hook, so
	// the browser-side fix can be measured without these prefs hiding it.
	if os.Getenv("CAMOUFOX_NO_GENERIC_PREFS") != "1" {
		for k, v := range genericFontPrefs(fingerprint.TargetOS(cfg.NavigatorUserAgent, hostOS)) {
			prefs[k] = v
		}
	}
	if syncFontFallback(fingerprint.TargetOS(cfg.NavigatorUserAgent, hostOS), hostOS) {
		prefs["gfx.font_rendering.fallback.async"] = false
	}
	// utils.py: the storage quota Gecko reports follows the disk, so name the one a stock profile lives on.
	if kb := stockProfileDiskKB(); kb > 0 {
		prefs["dom.quotaManager.temporaryStorage.fixedLimit"] = kb
	}
	for k, v := range lc.firefoxUserPrefs {
		prefs[k] = v
	}
	if lc.customFontsOnly {
		prefs["gfx.bundled-fonts.activate"] = 0 // over a caller's pref, as utils.py assigns it
	}
	setTogglePref(prefs, "permissions.default.image", lc.blockImages, 1, 2, lc.userDataDir)
	setTogglePref(prefs, "media.peerconnection.enabled", lc.blockWebRTC, true, false, lc.userDataDir)
	setTogglePref(prefs, "browser.tabs.remote.useCrossOriginOpenerPolicy", lc.disableCOOP, true, false, lc.userDataDir)
	// The browser computes canvas, audio, Opus, wasm and NaNs as the claimed CPU
	// does (cpu-identity.patch); a build without the patch ignores the pref.
	if pref := fingerprint.CPUIdentityPref(cfg); pref != 0 {
		setDefault(prefs, "general.cpu_identity", pref)
	}
	if fingerprint.VPXRealtimeOnly(cfg, fingerprint.TargetOS(cfg.NavigatorUserAgent, hostOS)) {
		setDefault(prefs, "media.libvpx.realtime_only", true)
	}
	if lc.canvasCovered {
		addCanvasPlaceholder(prefs)
	}
	setSearchRegion(prefs, cfg.LocaleRegion)
	setPrivacySignals(prefs, cfg)
	setGeoPermission(prefs, cfg)
	setDisplayScale(prefs, cfg.WindowDevicePixelRatio)
	setLookAndFeel(prefs, fingerprint.TargetOS(cfg.NavigatorUserAgent, hostOS), cfg.Fonts)
	setWindowsIdentity(prefs, fingerprint.TargetOS(cfg.NavigatorUserAgent, hostOS), hostOS)
	// Only where the launch has no real desktop: a ui.* pref would replace one's theme.
	if lc.headless || lc.virtualDisplay != "" {
		for k, v := range desktopLook(fingerprint.TargetOS(cfg.NavigatorUserAgent, hostOS), hostOS, cfg.Fonts) {
			setDefault(prefs, k, v)
		}
	}
	setRequestedLocale(prefs, cfg.LocaleLanguage, cfg.LocaleScript, cfg.LocaleRegion)
	if lc.blockWebGL {
		prefs["webgl.disabled"] = true // over a caller's pref, as utils.py assigns it
	}
	// utils.py's webgl_off: blocked, or the caller's own pref, merges no identity.
	if off, _ := prefs["webgl.disabled"].(bool); !off {
		// A launch that draws no identity claims one only through the caller's vendor.
		setWebGL(prefs, !lc.skipFingerprint || cfg.WebGLVendor != "", lc.webgl2Enabled)
	}
	setWebGPU(prefs, fingerprint.TargetOS(cfg.NavigatorUserAgent, hostOS), gpu{cfg.WebGLVendor, cfg.WebGLRenderer}, lc.claimedHostGPU)
	if lc.enableCache {
		for k, v := range fingerprint.CachePrefs() {
			setDefault(prefs, k, v)
		}
	}
	return prefs
}

// setTogglePref is utils.py set_toggle_pref: a toggle's pref is written when the
// toggle is on, or to put stock back over another value an earlier launch left in
// a persistent profile's prefs.js. A pref the caller set is kept.
func setTogglePref(prefs map[string]any, pref string, on bool, stock, toggled any, profileDir string) {
	if on {
		setDefault(prefs, pref, toggled)
		return
	}
	if saved, ok := savedPref(profileDir, pref); ok && saved != fmt.Sprint(stock) {
		setDefault(prefs, pref, stock)
	}
}

// savedPref is the value a persistent profile's prefs.js holds for pref, as
// written there.
func savedPref(profileDir, pref string) (string, bool) {
	if profileDir == "" {
		return "", false
	}
	js, err := os.ReadFile(filepath.Join(profileDir, "prefs.js"))
	if err != nil {
		return "", false
	}
	m := regexp.MustCompile(`user_pref\("` + regexp.QuoteMeta(pref) + `",\s*(.+?)\);`).FindSubmatch(js)
	if m == nil {
		return "", false
	}
	return string(m[1]), true
}

// setPrivacySignals sets the prefs the DNT and GPC getters and headers read from
// the config keys, over a caller's pref, as utils.py does (daijro/camoufox#760).
func setPrivacySignals(prefs map[string]any, cfg *config.Config) {
	prefs["privacy.donottrackheader.enabled"] = cfg.NavigatorDoNotTrack == "1"
	prefs["privacy.globalprivacycontrol.enabled"] = cfg.NavigatorGlobalPrivacyControl != nil && *cfg.NavigatorGlobalPrivacyControl
}

// setDisplayScale renders at the claimed devicePixelRatio, as utils.py does
// (daijro/camoufox#933), so (resolution) and the CSS geometry agree with it; without
// it the host's scale reaches them. A string, as Python's f"{ratio:g}": camoufox.cfg
// takes no fraction.
func setDisplayScale(prefs map[string]any, ratio *float64) {
	if ratio != nil && *ratio != 0 {
		setDefault(prefs, "layout.css.devPixelsPerPx", strconv.FormatFloat(*ratio, 'g', 6, 64))
	}
}

// setGeoPermission allows geolocation when a position is spoofed, as utils.py
// does, so permissions.query agrees with the delivered position (daijro/camoufox#769).
func setGeoPermission(prefs map[string]any, cfg *config.Config) {
	if cfg.GeolocationLatitude != nil && cfg.GeolocationLongitude != nil {
		setDefault(prefs, "permissions.default.geo", 1)
	}
}

// setWindowsIdentity gives a Windows identity on another host what stock Windows
// Firefox answers where the host's build answers its own way, as utils.py does:
// the CRT's Math (windows-crt-math.patch), Windows' behaviour prefs, and Windows'
// own scrollbars, 4 for Windows 10 and 5 with Windows 11's overlay ones
// (docs/HOST-PARITY.md). A pref the caller set is kept.
func setWindowsIdentity(prefs map[string]any, osDir, hostOS string) {
	if osDir != "windows" || hostOS == "windows" {
		return
	}
	setDefault(prefs, "javascript.options.use_ucrt_math", true)
	for k, v := range fingerprint.WindowsBehaviourPrefs() {
		setDefault(prefs, k, v)
	}
	style := 5
	switch prefs["ui.useOverlayScrollbars"] {
	case nil, false, 0, 0.0, "":
		style = 4
	}
	setDefault(prefs, "widget.non-native-theme.scrollbar.style", style)
}

// setLookAndFeel pins the scrollbars, the wheel, font smoothing and font sizes to the claimed OS, as
// utils.py does, so headless, headed and stock agree: overlay scrollbars but for a Windows
// 10 font draw (Windows 11 fonts with classic scrollbars is a pair no machine
// produces), and the wheel's doubled lines but on macOS (docs/input-dispatch.md).
func setLookAndFeel(prefs map[string]any, osDir string, fonts []string) {
	overlay := 1
	if osDir == "windows" && !fingerprint.PresentsWindows11(fonts) {
		overlay = 0
	}
	setDefault(prefs, "ui.useOverlayScrollbars", overlay)
	setDefault(prefs, "mousewheel.system_scroll_override.enabled", osDir != "macos")
	// Only macOS's build has -moz-osx-font-smoothing (and -webkit-font-smoothing),
	// and a page sees which properties a style declaration has.
	setDefault(prefs, "layout.css.osx-font-smoothing.enabled", osDir == "macos")
	// A build's default monospace and Thai minimum sizes are its platform's.
	for pref, value := range fingerprint.FontSizePrefs(osDir) {
		setDefault(prefs, pref, value)
	}
}

// desktopLook is the ui.* prefs of the claimed desktop, for a launch that has none
// of its own. A Windows host answers a Windows claim itself, headless too.
func desktopLook(osDir, hostOS string, fonts []string) map[string]any {
	switch {
	case osDir == "linux":
		return fingerprint.GnomeLookPrefs()
	case osDir == "windows" && hostOS == "linux":
		return fingerprint.WindowsLookPrefs(fingerprint.PresentsWindows11(fonts))
	}
	return nil
}

// setDefault sets a launch pref the caller did not set.
func setDefault(prefs map[string]any, k string, v any) {
	if _, set := prefs[k]; !set {
		prefs[k] = v
	}
}

// setWindowsKeyboard turns on windows-keyboard.patch for a Windows identity on
// another host, unless the caller set it: Windows' shortcut tables and AltGr on a
// Linux host, Windows' editor caret on a macOS one (docs/HOST-PARITY.md).
func setWindowsKeyboard(cfg *config.Config, osDir, hostOS string) {
	if osDir == "windows" && hostOS != "windows" && cfg.InputWindowsKeyboard == nil {
		cfg.InputWindowsKeyboard = config.Bool(true)
	}
}

// setSearchRegion writes the home region stock Firefox learns from a network
// lookup this launch turns off. Without it the search service offers the
// region-less engine list and the DoH rollout, which decides by region, never
// decides. A pref the caller set is kept.
func setSearchRegion(prefs map[string]any, region string) {
	if _, set := prefs["browser.search.region"]; !set && region != "" {
		prefs["browser.search.region"] = region
	}
}

// setRequestedLocale asks for the identity's language, as a localized build
// does, so validation messages and parse errors are not left in English under a
// spoofed fr-FR. It is always set: an empty value follows the host's locale.
// A pref the caller set is kept.
func setRequestedLocale(prefs map[string]any, language, script, region string) {
	if _, set := prefs["intl.locale.requested"]; set {
		return
	}
	requested := "en-US"
	if language != "" {
		parts := []string{language}
		for _, p := range []string{script, region} {
			if p != "" {
				parts = append(parts, p)
			}
		}
		requested = strings.Join(parts, "-")
	}
	prefs["intl.locale.requested"] = requested
}

// launchEnv builds the browser's environment: the caller's env (or the parent's),
// CAMOU_CONFIG_N, the launch prefs as CAMOU_PREFS_N, the per-OS fontconfig on
// Linux and the optional Xvfb display. cfg must be the final config, so the
// fontconfig follows the generated identity. It returns the prefs too, for
// Browser.enable to send the same map.
func launchEnv(lc *launchConfig, cfg *config.Config, envVars []string, hostOS string) ([]string, map[string]any, error) {
	prefs := launchPrefs(lc, cfg, hostOS)
	prefsEnv, err := config.PrefsEnvVars(prefs, hostOS)
	if err != nil {
		return nil, nil, err
	}
	fontconfig, err := fontconfigEnv(hostOS, lc.executablePath, cfg.NavigatorUserAgent)
	if err != nil {
		return nil, nil, err
	}
	env := baseEnv(lc)
	env = append(env, envVars...)
	env = append(env, prefsEnv...)
	// A caller-supplied FONTCONFIG_FILE wins, as in pythonlib's `**env`.
	if fontconfig != "" && !slices.ContainsFunc(lc.env, func(e string) bool {
		return strings.HasPrefix(e, "FONTCONFIG_FILE=")
	}) {
		env = append(env, fontconfig)
	}
	if lc.virtualDisplay != "" {
		env = withoutWayland(env)
		env = append(env,
			"DISPLAY="+lc.virtualDisplay,
			"GDK_BACKEND=x11",
			"MOZ_ENABLE_WAYLAND=0",
		)
	}
	return env, prefs, nil
}

// withoutWayland drops WAYLAND_DISPLAY: a virtual display is X11, and GTK
// given a Wayland socket ignores DISPLAY (pythonlib's env.pop).
func withoutWayland(env []string) []string {
	return slices.DeleteFunc(env, func(e string) bool { return strings.HasPrefix(e, "WAYLAND_DISPLAY=") })
}

// applyBrowserProxy issues Browser.setBrowserProxy so the running
// Camoufox routes its traffic through the supplied proxy. This is the
// Go analogue of the `proxy={...}` argument that the Python launcher
// hands to playwright.firefox.launch.
func (b *Browser) applyBrowserProxy(ctx context.Context, p *proxy.Proxy) error {
	params, err := proxyParams(p)
	if err != nil {
		return err
	}
	if err := b.root.Call(ctx, "Browser.setBrowserProxy", params, nil); err != nil {
		return fmt.Errorf("camoufox: setBrowserProxy: %w", err)
	}
	return nil
}

// proxyParams are Juggler's Browser.setBrowserProxy and setContextProxy
// parameters for p, credentials included.
func proxyParams(p *proxy.Proxy) (map[string]any, error) {
	u, err := p.URL()
	if err != nil {
		return nil, fmt.Errorf("camoufox: parse proxy: %w", err)
	}
	host, port, err := proxy.SplitHostPort(u)
	if err != nil {
		return nil, fmt.Errorf("camoufox: split proxy host:port: %w", err)
	}
	scheme := proxy.Scheme(u)
	params := map[string]any{
		"type":   scheme,
		"bypass": splitBypass(p.Bypass),
		"host":   host,
		"port":   port,
	}
	if u.User != nil {
		if user := u.User.Username(); user != "" {
			params["username"] = user
		}
		if pw, ok := u.User.Password(); ok {
			params["password"] = pw
		}
	}
	if p.Username != "" {
		params["username"] = p.Username
	}
	if p.Password != "" {
		params["password"] = p.Password
	}
	return params, nil
}

func splitBypass(s string) []string {
	if s == "" {
		return []string{}
	}
	parts := strings.Split(s, ",")
	out := parts[:0]
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// baseEnv is the environment the browser starts with: the caller's, or this
// process's when the caller gave none, and the GPU a headless browser draws on.
func baseEnv(lc *launchConfig) []string {
	env := slices.Clone(lc.env)
	if len(env) == 0 {
		env = os.Environ()
	}
	if lc.renderNode != "" {
		env = append(env, lc.renderNode)
	}
	return env
}

// rendersUnscaled is utils.py _renders_unscaled: whether the page sees
// devicePixelRatio 1 whatever the host. No real display scales the launch, and
// neither its config nor its prefs name another ratio.
func (lc *launchConfig) rendersUnscaled(cfg *config.Config) bool {
	ratio := lc.callerRenderedScale
	if ratio == 0 && cfg.WindowDevicePixelRatio != nil {
		ratio = *cfg.WindowDevicePixelRatio
	}
	return (lc.headless || lc.virtualDisplay != "") && (ratio == 0 || ratio == 1)
}

// physicalScale is utils.py _physical_scale: monitor pixels per CSS pixel of
// the window. Linux reports the monitor at scale 1, so the window's own scale
// counts there (the caller's layout.css.devPixelsPerPx, else the claimed
// devicePixelRatio); Windows and macOS report it already scaled.
func physicalScale(hostOS string, caller float64, ratio *float64) float64 {
	if hostOS != "linux" {
		return 1
	}
	if caller > 0 {
		return caller
	}
	if ratio != nil && *ratio > 0 {
		// Python reads it back from the f"{ratio:g}" pref, six significant digits.
		f, _ := strconv.ParseFloat(strconv.FormatFloat(*ratio, 'g', 6, 64), 64)
		return fingerprint.RenderedScale(f)
	}
	return 1
}

var positiveNumber = regexp.MustCompile(`^\+?[0.]*[1-9]`)

var scalePrefNumber = regexp.MustCompile(`^([+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?)?$`)

// checkScalePref leaves a caller's layout.css.devPixelsPerPx absent or a positive
// number as a plain string, as utils.py _check_scale_pref does (#750), and returns
// the scale it renders at: 0 for the system's.
func checkScalePref(prefs map[string]any) (float64, error) {
	const name = "layout.css.devPixelsPerPx"
	v, ok := prefs[name]
	if !ok {
		return 0, nil
	}
	refused := fmt.Errorf("camoufox: %s must be a finite number written as a string, such as \"1.25\", not %#v", name, v)
	// Any string kind marshals to the string camoufox.cfg applies; it quits on a number.
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.String || !scalePrefNumber.MatchString(rv.String()) {
		return 0, refused
	}
	str := rv.String()
	var number float64
	if str != "" {
		var err error
		if number, err = strconv.ParseFloat(str, 64); err != nil {
			return 0, refused
		}
	}
	scale := float64(float32(number))
	// Read off the digits: 1e-400 is positive and parses to 0.
	positive := positiveNumber.MatchString(str)
	// A positive pref too small to render: Gecko's app units per device pixel,
	// 60 / the pref, is no float32 (1e-40), or the pref is 0 (1e-50).
	if math.IsInf(scale, 0) || positive && math.IsInf(float64(float32(60/scale)), 0) {
		return 0, refused
	}
	if scale <= 0 {
		delete(prefs, name)
		return 0, nil
	}
	prefs[name] = str
	return fingerprint.RenderedScale(scale), nil
}

// displayBound is the monitor in CSS pixels at the window's scale, the bounds
// utils.py passes to clamp_screen_to_display and clamp_window_dimensions.
func displayBound(d Display, fit float64, measured bool) *fingerprint.Display {
	css := func(v uint32) uint32 { return uint32(float64(v) / fit) }
	// utils.py css(): int(1430 / 1.1) * 1.1 is 1430.0000000000002
	window := func(v uint32) uint32 {
		size := css(v)
		if float64(size)*fit > float64(v) {
			size--
		}
		return size
	}
	return &fingerprint.Display{MaxWidth: css(d.Width), MaxHeight: css(d.Height), MaxOuterHeight: window(d.VisibleHeight),
		WindowWidth: window(d.Width), WindowHeight: window(d.Height), Measured: measured}
}

// checkWindowFits is utils.py's refusal of a window that needs more pixels
// than the monitor has, or on macOS more than the space between the menu bar
// and the Dock (#514): the OS would shrink and move it, so the page would read
// a window the identity does not claim. A drawn window has been fitted already.
func checkWindowFits(cfg *config.Config, d Display, fit float64) error {
	g := func(f float64) string { return strconv.FormatFloat(f, 'g', 6, 64) }
	check := func(axis string, size *uint32, limit uint32, where string) error {
		if size == nil || limit == 0 || float64(*size)*fit <= float64(limit) {
			return nil
		}
		return fmt.Errorf("camoufox: window.outer%s %d at display scale %s needs %s pixels, but %s. "+
			"Pass a smaller screen and window, or run headless.", axis, *size, g(fit), g(float64(*size)*fit), where)
	}
	if err := check("Width", cfg.WindowOuterWidth, d.Width, fmt.Sprintf("this monitor has %d", d.Width)); err != nil {
		return err
	}
	if d.VisibleHeight > 0 && (d.Height == 0 || d.VisibleHeight < d.Height) {
		return check("Height", cfg.WindowOuterHeight, d.VisibleHeight, fmt.Sprintf("this monitor shows %d between the menu bar and the Dock", d.VisibleHeight))
	}
	return check("Height", cfg.WindowOuterHeight, d.Height, fmt.Sprintf("this monitor has %d", d.Height))
}

// geoLookup finds the public IP, through the proxy when one is set, and places it
// with the MaxMind database, as geolocation.py get_geolocation does; the
// database's warnings go to warn. Tests replace it so they need no network.
var geoLookup = func(ctx context.Context, p *proxy.Proxy, db string, timeout time.Duration, warn io.Writer) (*proxy.GeoInfo, error) {
	ip, err := proxy.PublicIP(ctx, p, timeout)
	if err != nil {
		return nil, err
	}
	return locate(ctx, ip, db, warn)
}

// printGeoWarning prints a database warning as warnings.warn shows it.
func printGeoWarning(w io.Writer, g geoip.Warning) {
	class := "FutureWarning"
	if g.Kind != geoip.Deprecated {
		class = "RuntimeWarning"
	}
	text := strings.NewReplacer("{name}", g.Name, "{default}", g.Default, "{days}", strconv.Itoa(g.Days), "{error}", g.Err).
		Replace(warningTexts[string(g.Kind)])
	fmt.Fprint(w, "camoufox: ", class, ": ", text, "\n")
}

// locate places ip with the MaxMind database named db (the active one when
// empty) and prints what the lookup warns of. Tests replace it so they need no network.
var locate = func(ctx context.Context, ip, db string, warn io.Writer) (*proxy.GeoInfo, error) {
	place, warns, err := geoip.LocateIn(ctx, ip, db)
	for _, w := range warns {
		printGeoWarning(warn, w)
	}
	if err != nil {
		return nil, err
	}
	return &proxy.GeoInfo{IP: ip, Timezone: place.Timezone, CountryISO: place.Country, Latitude: place.Latitude, Longitude: place.Longitude}, nil
}

// reportedCoreCount is fingerprints.py reported_core_count: the
// navigator.hardwareConcurrency the launch reports whatever it draws (the
// caller's, else the host's unless the caller set another navigator key or the
// browser is pinned), or 0 when the drawn count stays.
func reportedCoreCount(cfg *config.Config, userSet, pinned bool) (int, error) {
	if userSet {
		return fingerprint.ClaimedCores(cfg)
	}
	if n := hostCPUCount(); n > 0 && !pinned {
		return int(fingerprint.HostCoreCount(n)), nil
	}
	return 0, nil
}

// hostCPUCount is the cores this process may run on (runtime.NumCPU honours
// the affinity mask, as host_cpu_count does); a variable so the conformance
// replay can pin the host it records.
var hostCPUCount = runtime.NumCPU

// fingerprintGenerator, when set, stands in for the fpgen draw of an identity no
// source describes; the conformance replay sets the golden's fixed fingerprint,
// as launch_golden.py patches generate_fingerprint.
var fingerprintGenerator func(string, *fingerprint.Screen) (fingerprint.Fingerprint, error)

// freshSalt, when set, is the salt of an identity nothing pins, in place of one
// drawn from the launch's Rand; the conformance replay sets the generator's.
var freshSalt *uint64

// hostIPv6 is this host's public IPv6 address, found once per process, as
// ip.py's cached public_ipv6 does, with its 5 s timeout: an address does not
// change between launches, and each launch would otherwise wait on two hosts.
var hostIPv6 = sync.OnceValue(func() string { return proxy.PublicIPv6(context.Background(), 5*time.Second) })

// hostIPv6Location is where this host's public IPv6 address is, or nil when it
// has none, from the same database as the IPv4 address; the IPv4 lookup has
// already printed its warnings. Tests replace it so they need no network.
var hostIPv6Location = func(ctx context.Context, db string, timeout time.Duration) (*proxy.GeoInfo, error) {
	ip := hostIPv6()
	if ip == "" {
		return nil, nil
	}
	return locate(ctx, ip, db, io.Discard)
}

// keepsIPv6 is utils.py _keeps_ipv6: whether this host has a public IPv6
// address that geolocates where the IPv4 identity does (same timezone and
// country). It warns on w when the host has one elsewhere, or one the lookup
// cannot place (Python's UnknownIPLocation); a failed lookup is an error.
func keepsIPv6(ctx context.Context, v4 *proxy.GeoInfo, db string, timeout time.Duration, w io.Writer) (bool, error) {
	v6, err := hostIPv6Location(ctx, db, timeout)
	switch {
	case errors.Is(err, geoip.ErrUnknownLocation):
	case err != nil:
		return false, fmt.Errorf("camoufox: locate this host's IPv6 address: %w", err)
	case v6 == nil:
		return false, nil
	case v6.Timezone == v4.Timezone && strings.EqualFold(v6.CountryISO, v4.CountryISO):
		return true, nil
	}
	emitLeakWarnings(w, leakWarning("ipv6_elsewhere"))
	return false, nil
}

// freshSaltFrom draws the salt of an identity nothing pins from the launch's
// generator, or the global one.
func freshSaltFrom(rng *rand.Rand) *uint64 {
	s := rand.Uint64()
	if rng != nil {
		s = rng.Uint64()
	}
	return &s
}

// setLocale writes a drawn locale as one unit, replacing any older one. A navigator.language the
// caller set keeps answering, as it does for a locale with a region.
func setLocale(cfg *config.Config, l fingerprint.Locale) {
	cfg.LocaleLanguage, cfg.LocaleScript, cfg.LocaleRegion = l.Language, l.Script, l.Region
	if carrier := l.NavigatorLanguage(); carrier != "" && cfg.NavigatorLanguage == "" && !cfg.Has("navigator.language") {
		cfg.NavigatorLanguage = carrier
	}
}

// applyLocale writes WithLocale's keys onto cfg. Language, region and script are
// replaced as one unit, so a tag with no default script (zh-CN) clears an older
// one; locale:all is written only for several locales.
func applyLocale(cfg *config.Config, locales []string, seed uint64, warn io.Writer) error {
	l, err := fingerprint.HandleLocales(locales, seed)
	if err != nil {
		return err
	}
	for range l.NoRegion {
		emitLeakWarnings(warn, leakWarning("no_region"))
	}
	setLocale(cfg, l.Locale)
	delete(cfg.Extra, "locale:script") // handle_locales pops it; a caller's empty one stays in Extra (#728)
	if l.All != "" {
		cfg.LocaleAll = l.All
	}
	return nil
}

// wholePosition refuses one coordinate alone where geoip would fill the other:
// the two name a place that is neither the caller's nor the exit's (#793).
func wholePosition(cfg *config.Config) error {
	const lat, lon = "geolocation:latitude", "geolocation:longitude"
	hasLat := cfg.GeolocationLatitude != nil || cfg.Has(lat)
	if hasLat == (cfg.GeolocationLongitude != nil || cfg.Has(lon)) {
		return nil
	}
	given, missing := lat, lon
	if !hasLat {
		given, missing = lon, lat
	}
	return errs.Tag(errs.InvalidPropertyType, fmt.Errorf(
		"camoufox: the config sets %s without %s, and geoip runs; set both, or drop %s", given, missing, given))
}

// applyGeo writes IP-resolved geolocation onto cfg without
// overriding caller-provided values. The locale is drawn from the country, with
// the identity's locale seed, as pythonlib's geoip does, and written whole. A
// caller who set any locale field keeps theirs and gets no draw, so a drawn
// language never pairs with the caller's region.
// navigator.language and the Accept-Language header count: the browser answers
// from them before the locale:* keys. With WebRTC blocked it gets no IP. A WithLocale
// (localeSet) is written after this and replaces the whole locale, so it draws none: a country
// with no locale data fails nothing when the caller chose a locale (#784).
func applyGeo(cfg *config.Config, info *proxy.GeoInfo, seed uint64, blockWebRTC, localeSet bool) error {
	// A key the caller set counts even empty, as utils.py's is_domain_set and setdefault read it (#728).
	ownLocale, err := fingerprint.DomainSet(cfg, "navigator.language", "headers.Accept-Language", "locale:")
	if err != nil {
		return err
	}
	if !ownLocale && !localeSet {
		locale, err := fingerprint.TerritoryLocale(strings.ToUpper(info.CountryISO), seed)
		if err != nil {
			return fmt.Errorf("camoufox: geoip locale for the exit IP's country: %w; pass WithLocale or set locale:language and locale:region in the config; or leave WithGeoIP unset and set geolocation:latitude and geolocation:longitude; or pass WithGeoIP(false)", err)
		}
		setLocale(cfg, locale)
	}
	if info.Timezone != "" && cfg.Timezone == "" && !cfg.Has("timezone") {
		cfg.Timezone = info.Timezone
	}
	if cfg.GeolocationLatitude == nil {
		cfg.GeolocationLatitude = config.Float64(info.Latitude)
	}
	if cfg.GeolocationLongitude == nil {
		cfg.GeolocationLongitude = config.Float64(info.Longitude)
	}
	if info.IP != "" && !blockWebRTC {
		if strings.Contains(info.IP, ":") {
			if cfg.WebRTCIPv6 == "" && !cfg.Has("webrtc:ipv6") {
				cfg.WebRTCIPv6 = info.IP
			}
		} else if cfg.WebRTCIPv4 == "" && !cfg.Has("webrtc:ipv4") {
			cfg.WebRTCIPv4 = info.IP
		}
	}
	return nil
}

func (b *Browser) enable(ctx context.Context, userPrefs map[string]any) error {
	params := juggler.BrowserEnableParams{AttachToDefaultContext: true}
	for name, val := range userPrefs {
		params.UserPrefs = append(params.UserPrefs, juggler.UserPreference{Name: name, Value: val})
	}
	if err := b.root.Call(ctx, "Browser.enable", params, nil); err != nil {
		return fmt.Errorf("camoufox: Browser.enable: %w", err)
	}
	// Best-effort: cache version/userAgent.
	_ = b.root.Call(ctx, "Browser.getInfo", nil, &b.info)
	return nil
}

func (b *Browser) subscribeAttach() {
	b.attachSub = b.conn.On("Browser.attachedToTarget", func(ev juggler.Event) {
		var p juggler.AttachedToTargetEvent
		if err := json.Unmarshal(ev.Params, &p); err != nil {
			return
		}
		// Every attach is a page target. Whoever opened it -- NewPage, a
		// popup, the browser itself -- it is wrapped at once, on the read
		// loop, so none of its session's events are lost.
		bc := b.contextByID(p.TargetInfo.BrowserContextID)
		if p.TargetInfo.Type != "page" || bc == nil {
			return
		}
		page := bc.attachPage(&p)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if _, err := page.awaitMainContext(ctx, 30*time.Second); err != nil {
				return // closed before it loaded; the detach event cleans up
			}
			bc.publish(page)
		}()
	})
	b.detachSub = b.conn.On("Browser.detachedFromTarget", func(ev juggler.Event) {
		var d juggler.DetachedFromTargetEvent
		if err := json.Unmarshal(ev.Params, &d); err != nil {
			return
		}
		b.mu.Lock()
		p := b.pages[d.TargetID]
		delete(b.pages, d.TargetID)
		b.mu.Unlock()
		if p != nil {
			p.finish()
			p.bc.dropPage(p)
		}
	})
}

// pageBySession returns the page attached under this session, or nil.
func (b *Browser) pageBySession(id string) *Page {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, p := range b.pages {
		if p.session.ID() == id {
			return p
		}
	}
	return nil
}

// contextByID returns the context with this browserContextId, the default
// context for "", and nil for an id this Browser never created.
func (b *Browser) contextByID(id string) *BrowserContext {
	if id == "" {
		return b.DefaultContext()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.contexts[id]
}

// awaitPage returns the Page for targetID, waiting for its attach event if it
// has not arrived (the reply to Browser.newPage can precede it).
func (b *Browser) awaitPage(ctx context.Context, targetID string) (*Page, error) {
	b.mu.Lock()
	if p, ok := b.pages[targetID]; ok {
		b.mu.Unlock()
		return p, nil
	}
	ch := make(chan *Page, 1)
	b.pageAwaiters[targetID] = ch
	b.mu.Unlock()

	select {
	case p := <-ch:
		return p, nil
	case <-ctx.Done():
		b.mu.Lock()
		delete(b.pageAwaiters, targetID)
		b.mu.Unlock()
		return nil, ctx.Err()
	case <-b.conn.Done():
		return nil, errors.New("camoufox: connection closed before attachedToTarget")
	}
}

// Close terminates the browser process and tears down the connection. The
// teardown runs once: a concurrent or later call waits for it and returns.
func (b *Browser) Close() error {
	b.closeOnce.Do(b.teardown)
	return nil
}

func (b *Browser) teardown() {
	if b.display != nil {
		defer b.display.kill() // after the browser, however its close went
	}
	// Try a graceful Browser.close first; ignore errors because the
	// connection may already be torn down.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = b.root.Call(ctx, "Browser.close", nil, nil)
	_ = b.conn.Close()
	if b.proc != nil {
		_ = b.proc.Signal(os.Interrupt)
		done := make(chan error, 1)
		go func() { done <- b.proc.Wait() }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = b.proc.Kill()
			<-done
		}
	}
	if b.ownsProfileDir && b.profileDir != "" {
		_ = os.RemoveAll(b.profileDir)
	}
}

// Done is closed once the connection to the browser ends: by Close, or because
// the browser exited.
func (b *Browser) Done() <-chan struct{} { return b.conn.Done() }

// Info returns the result of Browser.getInfo (userAgent + version)
// captured at launch.
func (b *Browser) Info() juggler.BrowserGetInfoResult { return b.info }

// CanvasCovered reports whether the launch put the canvas placeholder on, so
// canvas and WebGL readback return random data: off for an identity that
// claims this host's OS and GPU, or with WithCanvasPlaceholder(false).
func (b *Browser) CanvasCovered() bool { return b.canvasCovered }

// checkValidOS is Python's check_valid_os: lowercase first, then supported.
func checkValidOS(name string) error {
	if name == "" {
		return nil
	}
	if strings.ToLower(name) != name {
		return errs.Tag(errs.InvalidOS, fmt.Errorf("camoufox: OS values must be lowercase: %q", name))
	}
	switch name {
	case "windows", "macos", "linux":
		return nil
	}
	return errs.Tag(errs.InvalidOS, fmt.Errorf("camoufox: Camoufox does not support the OS: %q", name))
}

// confirmAddonPaths is Python's confirm_paths: each is an extracted addon.
func confirmAddonPaths(paths []string) error {
	for _, p := range paths {
		if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
			return errs.Tag(errs.InvalidAddonPath, fmt.Errorf("camoufox: addon path %q is not a directory", p))
		}
		if _, err := os.Stat(filepath.Join(p, "manifest.json")); err != nil {
			return errs.Tag(errs.InvalidAddonPath, fmt.Errorf("camoufox: manifest.json is missing in %q: addon path must be a path to an extracted addon", p))
		}
	}
	return nil
}
