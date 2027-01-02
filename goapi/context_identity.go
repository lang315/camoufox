package camoufox

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/lang315/camoufox/goapi/internal/errs"
	"github.com/lang315/camoufox/goapi/internal/pyrandom"
	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/juggler"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// ContextOption gives a context of Browser.NewContext its own identity.
type ContextOption func(*contextConfig)

type contextConfig struct {
	os          string
	preset      *fingerprint.Preset
	proxy       *proxy.Proxy
	webrtcIP    string
	geolocation *juggler.Geolocation
}

// WithContextOS draws the context's identity for os ("windows", "macos",
// "linux"; "" for any).
func WithContextOS(os string) ContextOption { return func(c *contextConfig) { c.os = os } }

// WithContextPreset takes the context's device from p instead of drawing one.
// Its fonts and voices are drawn fresh for each context, as Python's NewContext
// draws them: the preset does not pin them.
func WithContextPreset(p fingerprint.Preset) ContextOption {
	return func(c *contextConfig) { c.preset = &p }
}

// WithContextProxy routes the context's traffic through p, and places the
// context where p exits: its WebRTC IP, timezone, locale and geolocation are
// the exit IP's, looked up through p, unless set by WithContextWebRTCIP and
// WithContextGeolocation. NewContext fails when that lookup fails.
func WithContextProxy(p proxy.Proxy) ContextOption {
	return func(c *contextConfig) { c.proxy = &p }
}

// WithContextWebRTCIP is the IPv4 or IPv6 address WebRTC's ICE candidates
// report for the context.
func WithContextWebRTCIP(ip string) ContextOption { return func(c *contextConfig) { c.webrtcIP = ip } }

// WithContextGeolocation is the position the context's geolocation reports,
// with the permission granted.
func WithContextGeolocation(latitude, longitude float64) ContextOption {
	return func(c *contextConfig) {
		c.geolocation = &juggler.Geolocation{Latitude: latitude, Longitude: longitude, Accuracy: new(float64)}
	}
}

// contextGeoTimeout caps the exit IP lookup of a proxied context, as
// WithGeoIPTimeout's default caps a launch's.
const contextGeoTimeout = 8 * time.Second

// contextPlan is what a context with its own identity sends the browser:
// generate_context_fingerprint's init script and context options, after
// NewContext placed it where its proxy exits.
type contextPlan struct {
	initScript        string
	userAgent         string
	viewport          [2]uint32 // zero: none
	deviceScaleFactor float64
	timezone, locale  string
	geolocation       *juggler.Geolocation
	proxy             *proxy.Proxy
	fonts             []string
}

// proxyExitGeo finds where a context's proxy exits, through ip-api.com as
// Python's proxy_exit_geo does; tests replace it so they need no network.
var proxyExitGeo = proxy.Resolve

// contextRand is the generator a context's identity is drawn with, fresh for
// each, as generate_context_fingerprint draws unseeded; a test seeds it.
var contextRand = func() *rand.Rand { return rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())) }

// planContext draws the identity of a context of b, as Python's NewContext.
func (b *Browser) planContext(ctx context.Context, co contextConfig) (*contextPlan, error) {
	if co.webrtcIP != "" && net.ParseIP(co.webrtcIP) == nil {
		return nil, errs.Tag(errs.InvalidIP, fmt.Errorf("camoufox: WithContextWebRTCIP: %q is not an IPv4 or IPv6 address", co.webrtcIP))
	}
	// The drawn user agent claims the Firefox version the page talks to.
	ffVersion, _, _ := strings.Cut(strings.TrimPrefix(b.info.Version, "Firefox/"), ".")
	if ffVersion == "" {
		return nil, fmt.Errorf("camoufox: the browser reported no version (%q) to draw a context identity for", b.info.Version)
	}
	plan := &contextPlan{proxy: co.proxy, geolocation: co.geolocation}
	webrtcIP := co.webrtcIP
	if co.proxy != nil {
		// needs_exit_geo: goapi takes no timezone or locale for a context, so
		// a proxied one is always placed at the exit.
		info, err := proxyExitGeo(ctx, co.proxy, contextGeoTimeout)
		if err != nil {
			return nil, fmt.Errorf("camoufox: resolve the context proxy's exit: %w", err)
		}
		locale, err := fingerprint.TerritoryLocale(strings.ToUpper(info.CountryISO), rand.Uint64())
		if err != nil {
			return nil, fmt.Errorf("camoufox: locale for the context proxy's exit country: %w; NewContext takes no locale, so set the proxy on the launch with WithProxy, and locale:language and locale:region (or geolocation:latitude and geolocation:longitude) in the config", err)
		}
		plan.timezone, plan.locale = info.Timezone, locale.Language
		if locale.Region != "" {
			plan.locale += "-" + locale.Region
		}
		if webrtcIP == "" {
			webrtcIP = info.IP
		}
		if plan.geolocation == nil {
			plan.geolocation = &juggler.Geolocation{Latitude: info.Latitude, Longitude: info.Longitude, Accuracy: new(float64)}
		}
	}

	targetOS, hostGPU, err := contextIdentity(b.contextHost, co.os, co.preset)
	if err != nil {
		return nil, err
	}
	cfg := &config.Config{}
	rng := contextRand()
	if targetOS == "" && b.cpuArch != "" && co.preset == nil {
		// An OS that CPU runs, as generate_context_fingerprint draws one.
		if targetOS, err = fingerprint.DrawOSForCPU(pyrandom.New(rng.Uint64()), b.cpuArch); err != nil {
			return nil, fmt.Errorf("camoufox: draw an OS for the browser's %s CPU: %w", b.cpuArch, err)
		}
	}
	// An Intel Mac's GPU fits only a screen and cores an Intel Mac has (#463).
	intelMac := b.cpuArch == "x86" && targetOS == "macos"
	// HostOS stays empty: it also narrows Generate's font draw to the host's own.
	// The codec maps it then draws are not sent; hevcState tells the context its own.
	if err := fingerprint.Generate(cfg, fingerprint.Options{OS: targetOS, IntelMac: intelMac, Unscaled: b.unscaled, FirefoxVersion: ffVersion, Preset: co.preset, UnpinnedPreset: true, Rand: rng}); err != nil {
		return nil, fmt.Errorf("camoufox: generate the context's fingerprint: %w", err)
	}
	if hostGPU != nil {
		cfg.WebGLVendor, cfg.WebGLRenderer = hostGPU[0], hostGPU[1]
	} else if co.preset == nil && (cfg.WebGLVendor == "" || cfg.WebGLRenderer == "") {
		// A drawn identity's GPU, as generate_context_fingerprint draws it; a
		// preset's is the preset's own.
		if targetOS == "" {
			targetOS = fingerprint.OSFromPlatform(cfg.NavigatorPlatform)
		}
		// Before the draw, so the GPU is one that sits beside these cores.
		b.fitCores(cfg, targetOS)
		if _, err := fingerprint.DrawWebGLBeside(cfg, targetOS, rng.Uint64(), b.cpuArch); err != nil {
			if b.cpuArch != "" {
				return nil, cpuMismatch(b.cpuArch, fmt.Sprintf("no %s GPU fpgen recorded can stand beside it (%s)", fingerprint.OSKey(targetOS), strings.TrimPrefix(err.Error(), "fingerprint: ")))
			}
			return nil, fmt.Errorf("camoufox: draw the context's GPU: %w", err)
		}
	}
	seedUncoveredCanvas(cfg, b.canvasCovered, nil)
	// Again now the GPU is final: an Apple Silicon one drawn beside a count below 8 starts at 8.
	b.fitCores(cfg, fingerprint.OSFromPlatform(cfg.NavigatorPlatform))
	if err := b.checkContextCPU(cfg, co.preset); err != nil {
		return nil, err
	}

	if co.preset == nil {
		fingerprint.PresentUbuntuFirefox(cfg)
	}
	// The launch's list decides which families load, so a context of its OS
	// takes it, with the voices of the Ubuntu release it shows (#790).
	if len(b.launchFonts) > 0 && b.launchPlatform != "" &&
		fingerprint.OSFromPlatform(b.launchPlatform) == fingerprint.OSFromPlatform(cfg.NavigatorPlatform) {
		cfg.Fonts = b.launchFonts
		if cfg.VoicesSpeechd != nil {
			if grid, ok := fingerprint.SpeechdGridBeside(cfg.Fonts); ok {
				cfg.VoicesSpeechd = &grid
			}
		}
	}

	// One zone for the context options and the init script: the exit's, else the
	// identity's (#803).
	if plan.timezone == "" {
		plan.timezone = cfg.Timezone
	}
	if plan.timezone != "" {
		if err := config.ValidateTimezone(plan.timezone); err != nil {
			return nil, err
		}
	}
	// A preset's own navigator, screen and GPU, as generate_context_fingerprint
	// reads them from it; a drawn identity's from its config.
	v := initValues{
		CanvasSeed:          cfg.CanvasSeed,
		NavigatorPlatform:   nonEmpty(cfg.NavigatorPlatform),
		NavigatorOscpu:      nonEmpty(cfg.NavigatorOscpu),
		NavigatorUserAgent:  nonEmpty(cfg.NavigatorUserAgent),
		NavigatorAppVersion: nonEmpty(cfg.NavigatorAppVersion),
		HardwareConcurrency: cfg.NavigatorHardwareConcurrency,
		WebGLVendor:         nonEmpty(cfg.WebGLVendor),
		WebGLRenderer:       nonEmpty(cfg.WebGLRenderer),
		Timezone:            plan.timezone,
		WebRTCIP:            webrtcIP,
		Fonts:               cfg.Fonts,
		Speechd:             cfg.VoicesSpeechd,
	}
	screen := [2]uint32{orZeroU(cfg.ScreenWidth), orZeroU(cfg.ScreenHeight)}
	v.ScreenColorDepth = orZeroU(cfg.ScreenColorDepth)
	if p := co.preset; p != nil {
		v.NavigatorPlatform = nonEmpty(p.Navigator.Platform)
		v.WebGLVendor, v.WebGLRenderer = nonEmpty(p.WebGL.UnmaskedVendor), nonEmpty(p.WebGL.UnmaskedRenderer)
		screen = [2]uint32{uint32(p.Screen.Width), uint32(p.Screen.Height)}
		v.ScreenColorDepth = uint32(p.Screen.ColorDepth)
		plan.deviceScaleFactor = p.Screen.DevicePixelRatio
	}
	// The OS the init script states, not the one asked for.
	v.HEVCSupport = hevcState(b.hevcHost, v.NavigatorPlatform)
	if v.Speechd == nil {
		for _, voice := range cfg.Voices {
			v.Voices = append(v.Voices, voice.Name)
		}
	}
	plan.viewport, screen = contextView(screen, &b.window, fingerprint.OSFromPlatform(cfg.NavigatorPlatform))
	v.ScreenWidth, v.ScreenHeight = screen[0], screen[1]
	plan.initScript = buildInitScript(v)
	plan.userAgent = cfg.NavigatorUserAgent
	plan.fonts = cfg.Fonts
	// The exit's locale wins over the identity's, as a caller's new_context()
	// option wins in Python.
	if plan.locale == "" {
		plan.locale = cfg.NavigatorLanguage
	}
	return plan, nil
}

// fitCores gives a context identity its browser's core count (#717): every
// context runs on the same cores.
func (b *Browser) fitCores(cfg *config.Config, targetOS string) {
	if b.launchCores > 0 {
		cfg.NavigatorHardwareConcurrency = config.Uint32(
			fingerprint.FitCoreCount(b.launchCores, targetOS, cfg.WebGLRenderer, b.cpuArch))
	}
}

// cpuMismatch is fingerprints.py cpu_mismatch.
func cpuMismatch(arch, why string) error {
	return fmt.Errorf("camoufox: This browser computes as an %s CPU (its launch's general.cpu_identity), so its contexts "+
		"must claim one, and %s. Launch a separate browser for an identity with another CPU.", arch, why)
}

// checkContextCPU refuses an identity that claims another CPU architecture than
// the browser computes as, whether its GPU came from a preset, the host or a draw.
func (b *Browser) checkContextCPU(cfg *config.Config, preset *fingerprint.Preset) error {
	if b.cpuArch == "" {
		return nil
	}
	claim := *cfg
	if preset != nil {
		claim.WebGLVendor, claim.WebGLRenderer = preset.WebGL.UnmaskedVendor, preset.WebGL.UnmaskedRenderer
		claim.NavigatorPlatform = preset.Navigator.Platform
	}
	claimed, err := fingerprint.ClaimedCPUArch(&claim, fingerprint.OSFromPlatform(claim.NavigatorPlatform))
	if err != nil {
		return err
	}
	if claimed != b.cpuArch {
		return cpuMismatch(b.cpuArch, fmt.Sprintf("this identity claims an %s CPU", claimed))
	}
	return nil
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func orZeroU(n *uint32) uint32 {
	if n == nil {
		return 0
	}
	return *n
}

// newIdentityContext is NewContext with options: a context with the identity
// planContext draws for it.
func (b *Browser) newIdentityContext(ctx context.Context, opts []ContextOption) (*BrowserContext, error) {
	var co contextConfig
	for _, o := range opts {
		o(&co)
	}
	plan, err := b.planContext(ctx, co)
	if err != nil {
		return nil, err
	}
	warnFontsExcludedByLaunch(os.Stderr, b.launchFonts, plan.fonts)
	c, err := b.newContext(ctx)
	if err != nil {
		return nil, err
	}
	if err := c.applyIdentity(ctx, plan); err != nil {
		_ = c.Close(context.WithoutCancel(ctx))
		return nil, err
	}
	return c, nil
}

// applyIdentity sends plan to the browser, with the calls Playwright makes for
// the same new_context() options (firefox/ffBrowser.ts, FFBrowserContext._initialize).
func (c *BrowserContext) applyIdentity(ctx context.Context, plan *contextPlan) error {
	id := c.id
	call := func(method string, params any) error {
		if err := c.b.root.Call(ctx, method, params, nil); err != nil {
			return fmt.Errorf("camoufox: %s: %w", method, err)
		}
		return nil
	}
	if err := c.AddInitScript(ctx, plan.initScript); err != nil {
		return fmt.Errorf("camoufox: the context identity's init script: %w", err)
	}
	if plan.userAgent != "" {
		if err := call("Browser.setUserAgentOverride", juggler.BrowserSetUserAgentOverrideParams{BrowserContextID: id, UserAgent: &plan.userAgent}); err != nil {
			return err
		}
	}
	if plan.viewport != ([2]uint32{}) {
		scale := plan.deviceScaleFactor
		if scale == 0 {
			scale = 1 // Playwright's deviceScaleFactor when the options name none
		}
		viewport := map[string]any{
			"viewportSize":      map[string]uint32{"width": plan.viewport[0], "height": plan.viewport[1]},
			"deviceScaleFactor": scale,
		}
		if err := call("Browser.setDefaultViewport", map[string]any{"browserContextId": id, "viewport": viewport}); err != nil {
			return err
		}
	}
	if plan.timezone != "" {
		if err := call("Browser.setTimezoneOverride", juggler.BrowserSetTimezoneOverrideParams{BrowserContextID: id, TimezoneID: &plan.timezone}); err != nil {
			return err
		}
	}
	if plan.locale != "" {
		if err := call("Browser.setLocaleOverride", juggler.BrowserSetLocaleOverrideParams{BrowserContextID: id, Locale: &plan.locale}); err != nil {
			return err
		}
		c.locale = plan.locale
		if err := c.SetExtraHTTPHeaders(ctx, nil); err != nil {
			return fmt.Errorf("camoufox: the context locale's Accept-Language: %w", err)
		}
	}
	if plan.geolocation != nil {
		if err := c.SetGeolocation(ctx, plan.geolocation); err != nil {
			return fmt.Errorf("camoufox: the context's geolocation: %w", err)
		}
		if err := c.GrantPermissions(ctx, "*", []string{"geolocation"}); err != nil {
			return err
		}
	}
	if plan.proxy != nil {
		params, err := proxyParams(plan.proxy)
		if err != nil {
			return err
		}
		params["browserContextId"] = id
		if err := call("Browser.setContextProxy", params); err != nil {
			return err
		}
	}
	return nil
}

// warnFontsExcludedByLaunch is warn_fonts_excluded_by_launch: the launch's
// font list is a process-wide whitelist, so a context's setFontList() can only
// narrow it, never restore a family the launch dropped (#44).
func warnFontsExcludedByLaunch(w io.Writer, launch, context []string) {
	if len(launch) == 0 || len(context) == 0 {
		return
	}
	have := make(map[string]bool, len(launch))
	for _, f := range launch {
		have[f] = true
	}
	var missing []string
	for _, f := range context {
		if !have[f] {
			missing = append(missing, f)
			have[f] = true // once, as Python's set difference
		}
	}
	if len(missing) == 0 {
		return
	}
	sort.Strings(missing)
	shown := strings.Join(missing[:min(5, len(missing))], ", ")
	if len(missing) > 5 {
		shown += fmt.Sprintf(", and %d more", len(missing)-5)
	}
	fmt.Fprintf(w, "camoufox: %d of this context's fonts cannot be rendered because the browser was launched with a different font set: %s. "+
		"The launch-level font list becomes a process-wide whitelist and every other family is dropped from the font list entirely, "+
		"so a per-context setFontList() can only narrow it, never restore a family (#44). "+
		"Launch one browser per OS, or pass the same WithOS at launch, if the context's fonts matter.\n", len(missing), shown)
}

// contextHost is the machine a launch without the canvas placeholder renders
// its canvas as: every context of it claims this OS and GPU (utils.host_identity).
type contextHost struct {
	os  string // config.HostOS's vocabulary
	gpu *gpu   // nil: the launch claimed no host GPU
}

// launchWindow is attach_launch_window's record of the launch window, which is
// process-wide, so a context can only claim a viewport inside it and a screen
// that holds it (#164). 0 is a size the launch config left unset.
type launchWindow struct {
	outer, inner, screen [2]uint32
	// frame is what a window adds around the viewport; {0, 0} is none recorded.
	frame [2]uint32
}

// startsMaximized is utils.starts_maximized: CamoufoxWindow.sys.mjs's
// fillsClaimedScreen for a headless Linux claim, which then has no shadow
// around it: change both.
func startsMaximized(cfg *config.Config) bool {
	availW, availH := orZeroU(cfg.ScreenAvailWidth), orZeroU(cfg.ScreenAvailHeight)
	if availW == 0 {
		availW = orZeroU(cfg.ScreenWidth)
	}
	if availH == 0 {
		availH = orZeroU(cfg.ScreenHeight)
	}
	outerW, innerW := orZeroU(cfg.WindowOuterWidth), orZeroU(cfg.WindowInnerWidth)
	return availW > 0 && availH > 0 && (innerW == 0 || innerW == outerW) && orZeroU(cfg.WindowInnerHeight) == 0 &&
		outerW >= availW && float64(orZeroU(cfg.WindowOuterHeight)) >= 0.9*float64(availH)
}

func newLaunchWindow(cfg *config.Config, hostOS string, headless, virtualDisplay bool) launchWindow {
	size := func(p *uint32, unset uint32) uint32 {
		if p == nil {
			return unset
		}
		return *p
	}
	claimed := hostOS
	if cfg.NavigatorPlatform != "" {
		claimed = fingerprint.OSFromPlatform(cfg.NavigatorPlatform)
	}
	// 1280x1040 is browser-init.patch's window when the config sets none.
	return launchWindow{
		frame:  fingerprint.WindowFrame(claimed, hostOS, headless, virtualDisplay, startsMaximized(cfg)),
		outer:  [2]uint32{size(cfg.WindowOuterWidth, 1280), size(cfg.WindowOuterHeight, 1040)},
		inner:  [2]uint32{size(cfg.WindowInnerWidth, 0), size(cfg.WindowInnerHeight, 0)},
		screen: [2]uint32{size(cfg.ScreenWidth, 0), size(cfg.ScreenHeight, 0)},
	}
}

// hevcState is what a context of an identity on platform answers for HEVC on a
// browser running on host: the host's decoder for the host's own OS, else its
// OS's. Nil, sending nothing, when host is "".
func hevcState(host string, platform *string) *string {
	// Without a platform the context keeps the launch's, and so its decoders.
	if host == "" || platform == nil || *platform == "" {
		return nil
	}
	state := "no"
	switch contextOS := fingerprint.OSFromPlatform(*platform); {
	case contextOS == host:
		state = "real"
	case fingerprint.ClaimsHEVC(contextOS):
		state = "yes"
	}
	return &state
}

// contextIdentity is utils.context_identity: the OS and GPU a new context
// claims, asked for as os ("" draws one) and preset. A browser whose canvas is
// not covered renders as its host, so its contexts claim the host, and asking
// for another OS or GPU fails.
func contextIdentity(host *contextHost, os string, preset *fingerprint.Preset) (string, *gpu, error) {
	if host == nil {
		return os, nil, nil
	}
	if (os != "" && os != host.os) || (preset != nil && fingerprint.OSFromPlatform(preset.Navigator.Platform) != host.os) ||
		(host.gpu != nil && preset != nil && (gpu{preset.WebGL.UnmaskedVendor, preset.WebGL.UnmaskedRenderer}) != *host.gpu) {
		claim := ""
		if host.gpu != nil {
			claim = fmt.Sprintf(" and its GPU (%s, %s)", fingerprint.PyRepr(host.gpu[0]), fingerprint.PyRepr(host.gpu[1]))
		}
		return "", nil, fmt.Errorf("camoufox: This browser renders its canvas as this %s machine, so its contexts claim it%s. "+
			"Launch it with WithCanvasPlaceholder(true) to give a context another OS or GPU.", host.os, claim)
	}
	return host.os, host.gpu, nil
}

// contextView is generate_context_fingerprint's viewport and screen for a
// context whose identity claims screen, inside the launch window lw (nil: the
// browser recorded none) for a context of targetOS. A zero viewport is none.
func contextView(screen [2]uint32, lw *launchWindow, targetOS string) (viewport, claimed [2]uint32) {
	sw, sh := screen[0], screen[1]
	if lw != nil && !(sw > 0 && sh > 0 && sw >= lw.outer[0] && sh >= lw.outer[1]) && lw.screen[0] > 0 && lw.screen[1] > 0 {
		// A screen that cannot hold the launch window claims the launch's own,
		// which the launch made hold it.
		sw, sh = lw.screen[0], lw.screen[1]
	}
	claimed = [2]uint32{sw, sh}
	if sw == 0 || sh == 0 {
		return viewport, claimed
	}
	height := max(int64(sh)-28, 600)
	switch {
	case lw != nil && lw.inner[0] > 0 && lw.inner[1] > 0:
		viewport = lw.inner
	case lw != nil:
		// clamp_window_dimensions' inner <= outer rule, the only one that applies
		// to a window with no screen keys.
		viewport = [2]uint32{min(sw, lw.outer[0]), uint32(min(height, int64(lw.outer[1])))}
	default:
		viewport = [2]uint32{sw, uint32(height)}
	}
	// The window is the viewport plus its frame, and no desktop shows one larger
	// than the available screen, which the browser reports by the context's OS (#882).
	frame := fingerprint.LargestWindowFrame()
	if lw != nil && lw.frame != [2]uint32{} {
		frame = lw.frame
	}
	viewport[0] = uint32(max(1, min(int64(viewport[0]), int64(sw)-int64(frame[0]))))
	viewport[1] = uint32(max(1, min(int64(viewport[1]), int64(sh)-int64(fingerprint.TaskbarHeight(targetOS))-int64(frame[1]))))
	return viewport, claimed
}

// initValues are _build_init_script's: the identity a context's init script
// hands to the browser's per-context setters. A nil pointer is a setter not
// called; a zero screen size or depth, and an empty string or list, likewise.
type initValues struct {
	CanvasSeed          *uint32
	NavigatorPlatform   *string
	NavigatorOscpu      *string
	NavigatorUserAgent  *string
	NavigatorAppVersion *string
	HardwareConcurrency *uint32
	WebGLVendor         *string
	WebGLRenderer       *string
	HEVCSupport         *string // "yes", "no" or "real"

	ScreenWidth, ScreenHeight, ScreenColorDepth uint32

	Timezone string
	WebRTCIP string
	Fonts    []string
	Voices   []string            // names
	Speechd  *config.SpeechdGrid // a Linux identity's voices, instead of Voices
}

// buildInitScript is _build_init_script: the script that calls the browser's
// per-context window.setXxx() functions, which remove themselves after the
// first call, so it must run as an init script before any page script.
func buildInitScript(v initValues) string {
	lines := []string{"(function(v) {", "  var w = window;"}
	call := func(fn, args string) {
		lines = append(lines, fmt.Sprintf(`  if (typeof w.%s === "function") w.%s(%s);`, fn, fn, args))
	}
	num := func(fn string, n *uint32) {
		if n != nil {
			call(fn, strconv.FormatUint(uint64(*n), 10))
		}
	}
	str := func(fn string, s *string) {
		if s != nil {
			call(fn, pyJSONString(*s))
		}
	}
	num("setCanvasSeed", v.CanvasSeed)
	str("setNavigatorPlatform", v.NavigatorPlatform)
	str("setNavigatorOscpu", v.NavigatorOscpu)
	str("setNavigatorUserAgent", v.NavigatorUserAgent)
	str("setNavigatorAppVersion", v.NavigatorAppVersion)
	num("setNavigatorHardwareConcurrency", v.HardwareConcurrency)
	str("setWebGLVendor", v.WebGLVendor)
	str("setWebGLRenderer", v.WebGLRenderer)
	str("setHevcSupport", v.HEVCSupport)
	if v.ScreenWidth > 0 && v.ScreenHeight > 0 {
		call("setScreenDimensions", fmt.Sprintf("%d, %d", v.ScreenWidth, v.ScreenHeight))
		if v.ScreenColorDepth > 0 {
			call("setScreenColorDepth", strconv.FormatUint(uint64(v.ScreenColorDepth), 10))
		}
	}
	if v.Timezone != "" {
		call("setTimezone", pyJSONString(v.Timezone))
	}
	if v.WebRTCIP != "" {
		fn := "setWebRTCIPv6"
		if net.ParseIP(v.WebRTCIP).To4() != nil {
			fn = "setWebRTCIPv4"
		}
		call(fn, pyJSONString(v.WebRTCIP))
	}
	if len(v.Fonts) > 0 {
		call("setFontList", pyJSONString(strings.Join(v.Fonts, ",")))
	}
	if v.Speechd != nil {
		call("setSpeechVoices", pyJSONString(speechdJSON(*v.Speechd)))
	} else if len(v.Voices) > 0 {
		call("setSpeechVoices", pyJSONString(strings.Join(v.Voices, ",")))
	}
	lines = append(lines, "})();")
	return strings.Join(lines, "\n")
}

// speechdJSON is json.dumps({'speechd': grid}, separators=(',', ':')).
func speechdJSON(g config.SpeechdGrid) string {
	strs := func(ss []string) string {
		quoted := make([]string, len(ss))
		for i, s := range ss {
			quoted[i] = pyJSONString(s)
		}
		return "[" + strings.Join(quoted, ",") + "]"
	}
	langs := make([]string, len(g.Languages))
	for i, pair := range g.Languages {
		langs[i] = strs(pair)
	}
	return `{"speechd":{"languages":[` + strings.Join(langs, ",") + `],"variants":` + strs(g.Variants) + "}}"
}

// pyJSONString is Python's json.dumps of a string: ASCII only, every other
// character a \u escape (a surrogate pair above the BMP), and <, > and &
// left as they are.
func pyJSONString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r >= ' ' && r <= '~':
			b.WriteRune(r)
		case r > 0xFFFF:
			hi, lo := utf16.EncodeRune(r)
			fmt.Fprintf(&b, `\u%04x\u%04x`, hi, lo)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
