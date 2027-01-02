package fingerprint

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"regexp"
	"strings"

	"github.com/lang315/camoufox/goapi/internal/pyrandom"
	"github.com/lang315/camoufox/goapi/pkg/config"
)

// Options drive Generate. Zero value is valid: an identity drawn from the
// fpgen model, of any OS, using a fresh PRNG.
type Options struct {
	// OS is the identity's OS, one of "windows" | "macos" | "linux".
	// Empty means any: weighted as fpgen records Firefox's OSes, or among all
	// bundled presets with RandomPreset.
	OS string
	// OneOf, with OS empty, limits the OSes an identity drawn from the fpgen
	// model or the bundled presets may claim, as Python's os list.
	OneOf []string
	// IntelMac is for an x86 CPU: a Mac drawn from the fpgen model has the
	// screen and cores an Intel Mac has.
	IntelMac bool
	// Unscaled is for a browser that renders at a devicePixelRatio of 1: an
	// identity drawn from the fpgen model is one recorded at 1, unless only
	// others fit Bound (#887).
	Unscaled bool
	// FirefoxVersion, if non-empty, is patched into the preset UA
	// (replaces Firefox/<n> and rv:<n>) — matches from_preset() in
	// python/src/camoufox/fingerprints.py.
	FirefoxVersion string
	// Rand controls all sampling. Pass nil for a fresh PRNG seeded
	// from the global source.
	Rand *rand.Rand
	// Headless is a launch with --headless, which renders at a devicePixelRatio
	// of 1: a preset screen recorded on a scaled display is swapped for one a
	// real device reports at 1. Launch sets it from WithHeadless.
	Headless bool
	// Display bounds a headful window by the host's monitor: for the identity's
	// devicePixelRatio (nil: none claimed), the monitor in CSS pixels at the
	// scale the window renders at. Nil leaves the window unbounded.
	Display func(ratio *float64) *Display
	// DevPixelsPerPx is the scale the caller's layout.css.devPixelsPerPx renders
	// at (0: the system's). A fingerprint's zoomed
	// devicePixelRatio moves to it, or is left out when it is no display mode,
	// so the page reports the ratio it renders at.
	DevPixelsPerPx float64
	// HostOS is the machine the browser runs on ("windows" | "macos" |
	// "linux"; config.HostOS). An identity of the host's own macOS or Windows
	// is native: the browser renders the real system fonts, so only that OS's
	// essential fonts are claimed, and it keeps the real HEVC decoder. Empty:
	// the host is unknown and every identity claims its OS's HEVC.
	HostOS string
	// HostCPUs is the host's logical CPU count; navigator.hardwareConcurrency is
	// that count snapped down into the plausible ones, unless PinCPUCores is set
	// or the caller set a navigator. key. 0 keeps the drawn count.
	HostCPUs int
	// PinCPUCores says the launch pins the browser to the count the identity
	// reports, so the drawn count is kept, capped by the host's.
	PinCPUCores bool
	// CPU, if set, is the CPU the caller named; the identity claims it.
	CPU *CPU
	// Preset, if set, is the device used instead of a drawn one, as Python's
	// fingerprint_preset dict.
	Preset *Preset
	// UnpinnedPreset says Preset does not pin the identity, as a context's preset
	// does not in Python: the salt is drawn like an unpinned identity's (#732).
	UnpinnedPreset bool
	// RandomPreset draws a bundled preset of OS instead of generating the
	// identity from the fpgen model, as Python's fingerprint_preset=True.
	RandomPreset bool
	// Bound is the screen a fingerprint generated from the fpgen model may
	// claim, as launch_options' screen_cons (nil: any): the caller's screen, or
	// else the monitor of a headful launch in its own pixels, unscaled. A model
	// with nothing inside it draws unbounded, and Display still clamps the
	// result. A headless launch with a Bound keeps its preset's screen.
	Bound *Screen
	// Generator, if set, draws the fingerprint of an identity no source
	// describes (no Fingerprint, Preset or RandomPreset) in place of a draw from
	// the fpgen model, within Bound.
	Generator func(targetOS string, bound *Screen) (Fingerprint, error)
	// Window, if set, is the outer window size (width, height) of an identity
	// drawn from the fpgen model, as Python's generate_fingerprint(window=),
	// positioned by setWindowSize. A Fingerprint, Preset or RandomPreset ignores
	// it, as Python does.
	Window *[2]uint32
	// Fingerprint, if set, is an fpgen fingerprint used instead of a preset, as
	// Python's fingerprint; it wins over Preset, as there. Its OS is its user
	// agent's, whatever OS says.
	Fingerprint Fingerprint
	// FreshSalt is the salt of an identity nothing pins (identity_salt() with no
	// argument); nil draws it from Rand. A pinned identity's salt comes from
	// Fingerprint, Preset (unless UnpinnedPreset) or the caller's config, as
	// IdentitySalt.
	FreshSalt *uint64
}

var ffVersionRE = regexp.MustCompile(`Firefox/\d+\.0`)
var rvVersionRE = regexp.MustCompile(`rv:\d+\.0`)

// applyWindow mirrors follow_baseline_protection, fill_window_size and
// clamp_window_dimensions (python/src/camoufox/fingerprints.py): claim the
// available screen and touch points the browser will report, then fit a
// maximised window inside that screen. kept is nil unless the caller set a
// screen or window key, and puts their values back. Presets carry no window size, and without
// this the browser keeps browser-init.patch's 1280x1040 on any screen (#166).
// Inner is left to the browser, which lays it out inside the real window. d is
// the headful monitor, nil for none.
func applyWindow(cfg *config.Config, targetOS string, d *Display, kept func()) {
	taken := launcher.BaselineTaskbarHeight[osKey(targetOS)]
	whole := cfg.ScreenWidth != nil && cfg.ScreenHeight != nil
	if whole {
		// The browser's baseline protection (nsRFPService) reports the whole
		// screen less a fixed taskbar for the claimed OS.
		cfg.ScreenAvailWidth = config.Uint32(*cfg.ScreenWidth)
		cfg.ScreenAvailHeight = config.Uint32(max(*cfg.ScreenHeight, taken+1) - taken)
	}
	if p := cfg.NavigatorMaxTouchPoints; p != nil && *p > 1 {
		cfg.NavigatorMaxTouchPoints = config.Uint32(launcher.BaselineMultiTouchPoints)
	}
	if kept != nil {
		kept()
	}
	var maxW, maxH uint32
	if d != nil {
		maxW, maxH = d.WindowWidth, d.WindowHeight
		// A caller's own geometry is bounded by the whole monitor.
		if maxH > taken && kept == nil {
			maxH -= taken
		}
		if d.MaxOuterHeight > 0 && (maxH == 0 || d.MaxOuterHeight < maxH) {
			maxH = d.MaxOuterHeight
		}
	}
	fillWindowSize(cfg, targetOS, maxW, maxH, kept != nil)
	// The screen can be larger than the monitor, so the window is fitted to
	// both. Beside a caller's geometry the monitor refuses, never shrinks, a
	// size already set (#671).
	if kept == nil {
		if w := cfg.WindowOuterWidth; w != nil && maxW > 0 && *w > maxW {
			cfg.WindowOuterWidth = config.Uint32(maxW)
		}
		if h := cfg.WindowOuterHeight; h != nil && maxH > 0 && *h > maxH {
			cfg.WindowOuterHeight = config.Uint32(maxH)
		}
	}
	if whole {
		if w := cfg.WindowOuterWidth; w != nil && *w > *cfg.ScreenAvailWidth {
			cfg.WindowOuterWidth = config.Uint32(*cfg.ScreenAvailWidth)
		}
		if h := cfg.WindowOuterHeight; h != nil && *h > *cfg.ScreenAvailHeight {
			cfg.WindowOuterHeight = config.Uint32(*cfg.ScreenAvailHeight)
		}
	}
}

// keepGeometry returns a func that puts back every value applyWindow and
// clampWindowPosition write that the caller set.
func keepGeometry(cfg *config.Config) func() {
	restore := []func(){
		keep(&cfg.NavigatorMaxTouchPoints),
		keep(&cfg.ScreenAvailWidth), keep(&cfg.ScreenAvailHeight),
		keep(&cfg.WindowOuterWidth), keep(&cfg.WindowOuterHeight),
		keep(&cfg.WindowScreenX), keep(&cfg.WindowScreenY),
	}
	return func() {
		for _, r := range restore {
			r()
		}
	}
}

// keep returns a func that writes back the value field holds now, if any.
func keep[T any](field **T) func() {
	if *field == nil {
		return func() {}
	}
	v := **field
	return func() { c := v; *field = &c }
}

// fillWindowSize is fingerprints.py fill_window_size: a missing outer size is
// the available screen the browser will report, which a caller's screen can
// make smaller than the preset's screen.avail* (#671). maxW and maxH are the
// headful monitor's bounds, 0 for none. keepViewport leaves an axis unset when
// it could not hold the caller's window.inner* plus the chrome, so no launch is
// refused over a size nobody set.
func fillWindowSize(cfg *config.Config, targetOS string, maxW, maxH uint32, keepViewport bool) {
	fill := func(outer **uint32, inner, screen, avail *uint32, taken, chrome, monitor uint32) {
		if *outer != nil {
			return
		}
		var bound uint32
		if screen != nil && *screen > 0 {
			bound = max(*screen, taken+1) - taken
		}
		if avail != nil && *avail > 0 && (bound == 0 || *avail < bound) {
			bound = *avail
		}
		if monitor > 0 && monitor < bound {
			bound = monitor
		}
		if bound > 0 && !(keepViewport && inner != nil && *inner+chrome > bound) {
			*outer = config.Uint32(bound)
		}
	}
	fill(&cfg.WindowOuterWidth, cfg.WindowInnerWidth, cfg.ScreenWidth, cfg.ScreenAvailWidth, 0, 0, maxW)
	fill(&cfg.WindowOuterHeight, cfg.WindowInnerHeight, cfg.ScreenHeight, cfg.ScreenAvailHeight,
		launcher.BaselineTaskbarHeight[osKey(targetOS)], browserChromeHeight, maxH)
}

// setWindowSize is fingerprints.py handle_window_size: the outer window of the
// fingerprint is the size asked for, centred vertically on its screen, and
// horizontally offset from the centre by the drawn screenX. The inner size is
// not set: fpgen.yml maps none (daijro/camoufox#666), so none reaches the config.
func setWindowSize(fp Fingerprint, width, height uint32) {
	screen, _ := fp["screen"].(map[string]any)
	window, _ := fp["window"].(map[string]any)
	if window == nil {
		window = map[string]any{}
		fp["window"] = window
	}
	// A screen of unknown size centres a window of this one, as Python's `or`.
	screenDim := func(key string, fallback uint32) int {
		if v, _ := screen[key].(float64); v != 0 {
			return int(v)
		}
		return int(fallback)
	}
	screenX, _ := window["screenX"].(float64)
	// >>1 floors a negative margin, as Python's //2 does.
	window["screenX"] = screenX + float64((screenDim("width", width)-int(width))>>1)
	window["screenY"] = float64((screenDim("height", height) - int(height)) >> 1)
	window["outerWidth"], window["outerHeight"] = float64(width), float64(height)
}

// clampWindowPosition is fingerprints.py clamp_window_position: a window is not
// placed partly off its own screen, as fpgen's drawn position, a screen clamped
// to the display, or a window larger than the screen would otherwise leave it.
// It stays inside the monitor d too, nil for none: CamoufoxWindow.sys.mjs moves
// the real window there.
func clampWindowPosition(cfg *config.Config, d *Display) {
	pin := func(pos *int32, screen, outer *uint32, monitor uint32) {
		if pos == nil || screen == nil || outer == nil || *screen == 0 || *outer == 0 {
			return
		}
		bound := *screen
		if monitor > 0 {
			bound = min(bound, monitor)
		}
		*pos = max(0, min(*pos, int32(bound)-int32(*outer)))
	}
	var maxW, maxH uint32
	if d != nil {
		maxW, maxH = d.WindowWidth, d.WindowHeight
	}
	pin(cfg.WindowScreenX, cfg.ScreenWidth, cfg.WindowOuterWidth, maxW)
	pin(cfg.WindowScreenY, cfg.ScreenHeight, cfg.WindowOuterHeight, maxH)
}

// Generate draws the identity (from the fpgen model, or the source opts
// names) and writes it onto the provided Config.
// Fields already populated on cfg are not overwritten — the identity's values
// are applied as defaults. This mirrors merge_into() semantics from
// python/src/camoufox/utils.py.
func Generate(cfg *config.Config, opts Options) error {
	rng := opts.Rand
	if rng == nil {
		rng = rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	}
	pf, err := loadPresets(opts.FirefoxVersion)
	if err != nil {
		return err
	}
	salt, pinned, err := PinnedSalt(cfg, opts)
	if err != nil {
		return err
	}
	callerScreen, err := DomainSet(cfg, "screen.", "window.")
	if err != nil {
		return err
	}
	// Before anything is drawn onto cfg, so it holds the caller's values alone.
	var kept func()
	if callerScreen {
		kept = keepGeometry(cfg)
	}
	callerNavigator, err := DomainSet(cfg, "navigator.")
	if err != nil {
		return err
	}
	callerMedia, err := DomainSet(cfg, "mediaDevices:")
	if err != nil {
		return err
	}
	callerVoices, err := DomainSet(cfg, "voices", "voices:speechd")
	if err != nil {
		return err
	}
	callerArch, err := DomainSet(cfg, "navigator.platform", "navigator.oscpu")
	if err != nil {
		return err
	}
	drawsWindow := false
	if opts.Fingerprint == nil && opts.Preset == nil && !opts.RandomPreset {
		// launch_options' default: a fingerprint generated from fpgen, bounded
		// by the display, then taken as a caller's fingerprint is.
		gen := opts.Generator
		if gen == nil {
			gen = func(targetOS string, b *Screen) (Fingerprint, error) {
				var bound Screen
				if b != nil {
					bound = *b
				}
				return generateFingerprint(pyrandom.New(rng.Uint64()), oses(targetOS, opts.OneOf), bound, opts.IntelMac, opts.Unscaled)
			}
		}
		if opts.Fingerprint, err = gen(opts.OS, opts.Bound); err != nil {
			return err
		}
		if opts.Window != nil {
			setWindowSize(opts.Fingerprint, opts.Window[0], opts.Window[1])
			drawsWindow = true
		}
	}
	targetOS, sourceRatio, err := applySource(cfg, pf, opts, rng)
	if err != nil {
		return err
	}
	// A window the caller asked for is theirs beside a screen key, as utils.py's.
	if drawsWindow && kept != nil {
		width, height, rest := keep(&cfg.WindowOuterWidth), keep(&cfg.WindowOuterHeight), kept
		kept = func() { rest(); width(); height() }
	}
	// Before the core count, which never is one only another maker's CPU reports.
	if opts.CPU != nil {
		if err := WriteCPU(cfg, *opts.CPU, TargetOS(cfg.NavigatorUserAgent, opts.HostOS)); err != nil {
			return err
		}
	}
	if !callerArch {
		fixNavigatorArch(cfg, targetOS)
	}
	if !callerScreen {
		if err := repairSourceScreen(cfg, opts, targetOS); err != nil {
			return err
		}
	}
	if !callerNavigator && opts.HostCPUs > 0 {
		claimed, err := identityOf(cfg) // a caller's cpu: key may be in Extra
		if err != nil {
			return err
		}
		arch, _ := claimed["cpu:arch"].(string)
		maker, _ := claimed["cpu:manufacturer"].(string)
		cfg.NavigatorHardwareConcurrency = config.Uint32(coreCount(cfg.NavigatorHardwareConcurrency,
			opts.HostCPUs, opts.PinCPUCores, arch, maker, targetOS))
	}
	// Its own stream, drawn whether or not it is used, so a seeded identity
	// draws the same fonts and voices headless and headful.
	screenRng := rand.New(rand.NewPCG(rng.Uint64(), rng.Uint64()))
	setAppVersion(cfg, cfg.NavigatorUserAgent)
	// launch_options resamples only when screen is None.
	if opts.Headless && opts.Bound == nil && !callerScreen {
		resampleScreenForDPR1(cfg, pf.Presets[presetKey(targetOS)], sourceRatio, screenRng)
	}
	var d *Display
	if opts.Display != nil {
		d = opts.Display(cfg.WindowDevicePixelRatio)
	}
	// A screen or window the caller set is theirs: the screen is not shrunk to
	// the monitor, and the drawn values are fitted around theirs.
	if d != nil && !callerScreen {
		clampScreenToDisplay(cfg, d)
	}
	applyWindow(cfg, targetOS, d, kept)
	clampWindowPosition(cfg, d)
	if kept != nil {
		kept()
	}
	// Mirrors python/src/camoufox/utils.py:1675: the block is pinned explicitly, so
	// an empty voice list (linux ships none) cannot fall through to the host's
	// native voices (#166).
	if cfg.VoicesBlockIfNotDefined == nil {
		cfg.VoicesBlockIfNotDefined = config.Bool(true)
	}
	if !pinned {
		// From Rand, so a launch with WithRand draws the same identity each time.
		salt = rng.Uint64()
		if opts.FreshSalt != nil {
			salt = *opts.FreshSalt
		}
	}
	// One seed for every per-identity draw, from the final UA, platform, screen
	// and cores, as launch_options draws them.
	seed := uint64(IdentitySeed(cfg, salt))
	if len(cfg.Fonts) == 0 {
		native := targetOS == opts.HostOS && targetOS != "linux"
		fonts, err := RandomFontSubset(targetOS, native, seed)
		if err != nil {
			return err
		}
		cfg.Fonts = fonts
	}
	// utils.py draws voices only when the caller set neither key, an empty list included.
	if !callerVoices && osKey(targetOS) == "lin" && cfg.VoicesSpeechd == nil && len(cfg.Voices) == 0 {
		// A Linux identity's ~14000 voices go to the browser as their grid, from
		// the release its fonts came from.
		grid, err := SpeechdGrid(seed)
		if err != nil {
			return err
		}
		cfg.VoicesSpeechd = &grid
	}
	if !callerVoices && osKey(targetOS) != "lin" && len(cfg.Voices) == 0 {
		// Drawn after the locale is known: the Windows list is the display
		// language's pack, so an fr-FR identity has French voices.
		voices, err := RandomVoices(targetOS, VoiceLocale(cfg), seed)
		if err != nil {
			return err
		}
		cfg.Voices = voices
	}
	// An empty enumerateDevices() is a headless tell, so the identity gets a
	// machine's devices unless the caller described its own.
	if !callerMedia {
		setMediaDevices(cfg, seed)
	}

	// Per-OS media codec matrix (#6): keep canPlayType / isTypeSupported /
	// decodingInfo coherent with the spoofed OS instead of leaking the host's
	// real decoder support. On the host's own OS the real decoder answers, so a
	// claim could only be wrong there (#612).
	if targetOS != opts.HostOS && len(cfg.MediaCanPlayType) == 0 && len(cfg.MediaDecodingInfo) == 0 &&
		!cfg.Has("mediaCapabilities:canPlayType") && !cfg.Has("mediaCapabilities:decodingInfo") {
		cfg.MediaCanPlayType, cfg.MediaDecodingInfo = mediaCodecProfile(targetOS)
	}

	// CSS media features (#8): default to the standard monitor, so a
	// wide-gamut or HDR display does not leak. The colour scheme is the host's,
	// as camoufox.cfg leaves it (#612).
	if cfg.CSSColorGamut == "" && !cfg.Has("cssMedia:colorGamut") {
		cfg.CSSColorGamut = "srgb"
	}
	if cfg.CSSDynamicRange == "" && !cfg.Has("cssMedia:dynamicRange") {
		cfg.CSSDynamicRange = "standard"
	}

	// screen.orientation (#20): derive from the spoofed dimensions so the real
	// host orientation doesn't leak. Desktop presets are landscape (width >=
	// height) → landscape-primary; angle 0 for the primary orientation.
	if cfg.ScreenOrientation == "" && !cfg.Has("screen:orientation") {
		cfg.ScreenOrientation = "landscape-primary"
		if cfg.ScreenWidth != nil && cfg.ScreenHeight != nil && *cfg.ScreenHeight > *cfg.ScreenWidth {
			cfg.ScreenOrientation = "portrait-primary"
		}
	}
	if cfg.ScreenOrientationAngle == nil {
		cfg.ScreenOrientationAngle = config.Uint32(0)
	}
	return nil
}

// ClaimsHEVC reports whether a Firefox on targetOS decodes HEVC.
func ClaimsHEVC(targetOS string) bool { return targetOS == "windows" || targetOS == "macos" }

// mediaCodecProfile returns the per-OS answers for OS-distinguishing media
// codecs, keyed by the codec substring matched in a queried media type. HEVC
// (hvc1/hev1) is decodable in Firefox on Windows/macOS via the system decoder
// but not on Linux, so a cross-OS profile must spoof it consistently across
// canPlayType, isTypeSupported, and decodingInfo.
func mediaCodecProfile(targetOS string) (map[string]string, map[string]config.MediaDecodeInfo) {
	hevc := ClaimsHEVC(targetOS)
	canPlay := make(map[string]string, 2)
	dec := make(map[string]config.MediaDecodeInfo, 2)
	for _, c := range []string{"hvc1", "hev1"} {
		if hevc {
			canPlay[c] = "probably"
			dec[c] = config.MediaDecodeInfo{Supported: true, Smooth: true, PowerEfficient: true}
		} else {
			canPlay[c] = ""
			dec[c] = config.MediaDecodeInfo{Supported: false}
		}
	}
	return canPlay, dec
}

func pickPreset(pf *presetsFile, targetOS string, rng *rand.Rand, oneOf []string) (*Preset, error) {
	var bucket []Preset
	if targetOS == "" && len(oneOf) == 0 {
		for _, ps := range pf.Presets {
			bucket = append(bucket, ps...)
		}
	}
	for _, name := range oses(targetOS, oneOf) {
		bucket = append(bucket, pf.Presets[presetKey(name)]...)
	}
	if len(bucket) == 0 {
		return nil, fmt.Errorf("fingerprint: no presets for OS %q", targetOS)
	}
	p := bucket[rng.IntN(len(bucket))]
	return &p, nil
}

// oses is the OSes an identity may claim: targetOS, or else oneOf (none: any).
func oses(targetOS string, oneOf []string) []string {
	if targetOS != "" {
		return []string{targetOS}
	}
	return oneOf
}

// Display is the monitor a headful window opens on, as the bounds
// clamp_screen_to_display and clamp_window_dimensions take: CSS pixels at the
// window's scale, and the outer height macOS's menu bar and Dock leave (0: none).
type Display struct {
	MaxWidth, MaxHeight, MaxOuterHeight uint32
	// WindowWidth and WindowHeight bound the window: MaxWidth and MaxHeight,
	// a pixel less where their product with the scale passes the monitor's.
	WindowWidth, WindowHeight uint32
	// Measured marks a monitor's bounds. Unset, they are the caller's screen:
	// a request about the claim, which shrinks it to any shape.
	Measured bool
}

// clampScreenToDisplay is fingerprints.py clamp_screen_to_display: a screen
// larger than the monitor shrinks to it. A measured monitor that is portrait or
// square shrinks none, and none where that would leave it too narrow for a
// desktop (#699, #700); a landscape screen cut on a landscape monitor stays
// landscape. applyWindow fits the window to the monitor either way
// (daijro/camoufox#499), and the available screen follows this one.
func clampScreenToDisplay(cfg *config.Config, d *Display) {
	if d.Measured && d.MaxWidth > 0 {
		if d.MaxHeight >= d.MaxWidth {
			return
		}
		if w := cfg.ScreenWidth; w != nil && min(*w, d.MaxWidth) < launcher.MinDesktopScreenWidth {
			return
		}
	}
	if cfg.ScreenWidth != nil && d.MaxWidth > 0 && *cfg.ScreenWidth > d.MaxWidth {
		cfg.ScreenWidth = config.Uint32(d.MaxWidth)
	}
	if cfg.ScreenHeight != nil && d.MaxHeight > 0 && *cfg.ScreenHeight > d.MaxHeight {
		cfg.ScreenHeight = config.Uint32(d.MaxHeight)
	}
}

// HostCoreCount is the count a launch that does not pin reports on a host of n
// usable cores.
func HostCoreCount(n int) uint32 { return coreCount(nil, n, false, "", "", "") }

// ClaimedCores is the navigator.hardwareConcurrency the browser receives, from
// its named field or Extra, or 0 for none.
func ClaimedCores(cfg *config.Config) (int, error) {
	c, err := identityOf(cfg)
	if err != nil {
		return 0, err
	}
	n, _ := integer(c["navigator.hardwareConcurrency"])
	return int(n), nil
}

// LowestCoreCount is the smallest count a launch claims on its own,
// PLAUSIBLE_CORE_COUNTS[0].
func LowestCoreCount() int { return int(launcher.PlausibleCoreCounts[0]) }

// coreCount is fix_hardware_concurrency. A page times parallel workers and
// measures the cores the browser may use, so the identity reports the host's
// count. A launch that pins the browser keeps the drawn count instead, capped by
// the host's. Either is snapped down into the counts real machines ship with.
func coreCount(drawn *uint32, host int, pin bool, arch, maker, targetOS string) uint32 {
	fits := func(int) bool { return true }
	if pin && drawn != nil && *drawn >= 1 {
		host = min(host, int(*drawn))
		// A count only Intel reports is no count for another maker's CPU, and one
		// no Mac reports is no count for a Mac.
		fits = func(c int) bool { return coresFitCPU(c, arch, maker) && coresFitOS(c, targetOS) }
	}
	counts := launcher.PlausibleCoreCounts
	out := counts[0]
	for _, c := range counts {
		if int(c) <= host && fits(int(c)) {
			out = c
		}
	}
	return out
}

// fixNavigatorArch is fingerprints.py fix_navigator_arch: fpgen now and then
// pairs a Linux user agent with another OS's platform and oscpu, which a page
// cross-checks, so a Linux identity takes both from its user agent's arch.
func fixNavigatorArch(cfg *config.Config, targetOS string) {
	if osKey(targetOS) != "lin" {
		return
	}
	for _, arch := range []string{"Linux x86_64", "Linux i686"} {
		if strings.Contains(cfg.NavigatorUserAgent, arch) {
			cfg.NavigatorPlatform, cfg.NavigatorOscpu = arch, arch
			return
		}
	}
}

// VoiceLocale is the locale launch_options picks an identity's voices by.
func VoiceLocale(cfg *config.Config) string {
	if cfg.LocaleLanguage == "" {
		return cfg.NavigatorLanguage
	}
	if cfg.LocaleRegion == "" {
		return cfg.LocaleLanguage
	}
	return cfg.LocaleLanguage + "-" + cfg.LocaleRegion
}

// Salt is the identity salt Generate uses for cfg, the caller's config, and
// opts: the source's or the config's when one pins the identity, else
// opts.FreshSalt, which a fresh identity then needs. It is what seeds the
// identity's later draws (IdentitySeed), such as DrawGPU's.
func Salt(cfg *config.Config, opts Options) (uint64, error) {
	salt, pinned, err := PinnedSalt(cfg, opts)
	switch {
	case err != nil || pinned:
		return salt, err
	case opts.FreshSalt == nil:
		return 0, fmt.Errorf("fingerprint: a fresh identity's salt is drawn by Generate; pass FreshSalt to know it")
	}
	return *opts.FreshSalt, nil
}

// PinnedSalt is launch_options' choice of salt: from the fingerprint, else the
// preset, else the caller's config when it names a user agent. pinned is false
// for an identity nothing pins (an UnpinnedPreset one too), whose salt is drawn
// fresh. cfg is hashed as it stands, so a caller that draws nothing takes it
// before the launch writes into it.
func PinnedSalt(cfg *config.Config, opts Options) (salt uint64, pinned bool, err error) {
	var from any
	switch {
	case opts.Fingerprint != nil:
		from = map[string]any(opts.Fingerprint)
	case opts.Preset != nil && opts.UnpinnedPreset:
		return 0, false, nil
	case opts.Preset != nil:
		from = opts.Preset
	case cfg.NavigatorUserAgent != "":
		raw, err := cfg.Marshal()
		if err != nil {
			return 0, false, err
		}
		from = json.RawMessage(raw)
	default:
		return 0, false, nil
	}
	salt, err = IdentitySalt(from)
	return salt, true, err
}

// DomainSet is utils.py is_domain_set: whether the caller set a key under one
// of the names ending in "." or ":", or one of the other names itself, as a
// named field or through Extra.
func DomainSet(cfg *config.Config, names ...string) (bool, error) {
	raw, err := cfg.Marshal()
	if err != nil {
		return false, err
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return false, err
	}
	for _, name := range names {
		if !strings.HasSuffix(name, ".") && !strings.HasSuffix(name, ":") {
			if _, ok := keys[name]; ok {
				return true, nil
			}
			continue
		}
		for k := range keys {
			if strings.HasPrefix(k, name) {
				return true, nil
			}
		}
	}
	return false, nil
}

// resampleScreenForDPR1 is fingerprints.py resample_screen_for_dpr1: a preset's
// screen is CSS pixels for the ratio it was recorded at, and headless reports 1,
// so 960x540 recorded at 2 would read as a size no device ships at 1. The screen
// is drawn instead from the bundle's own screens recorded at 1; the available
// screen follows it in applyWindow.
func resampleScreenForDPR1(cfg *config.Config, presets []Preset, sourceRatio float64, rng *rand.Rand) {
	if sourceRatio == 0 || math.Abs(sourceRatio-1) < 0.02 {
		return
	}
	var pool []PresetScreen
	for _, p := range presets {
		if r := p.Screen.DevicePixelRatio; p.Screen.Width > 0 && r != 0 && math.Abs(r-1) < 0.02 {
			pool = append(pool, p.Screen)
		}
	}
	if len(pool) == 0 {
		return
	}
	s := pool[rng.IntN(len(pool))]
	cfg.ScreenWidth, cfg.ScreenHeight = config.Uint32(uint32(s.Width)), config.Uint32(uint32(s.Height))
}

func applyPreset(cfg *config.Config, p *Preset, ffVersion string) {
	nav := p.Navigator
	if nav.UserAgent != "" && cfg.NavigatorUserAgent == "" && !cfg.Has("navigator.userAgent") {
		ua := nav.UserAgent
		if ffVersion != "" {
			ua = ffVersionRE.ReplaceAllString(ua, "Firefox/"+ffVersion+".0")
			ua = rvVersionRE.ReplaceAllString(ua, "rv:"+ffVersion+".0")
		}
		cfg.NavigatorUserAgent = ua
	}
	// from_preset sets appVersion from the preset's own user agent, so it stays
	// the preset's beside a caller's user agent.
	setAppVersion(cfg, nav.UserAgent)
	if nav.Platform != "" && cfg.NavigatorPlatform == "" && !cfg.Has("navigator.platform") {
		cfg.NavigatorPlatform = nav.Platform
	}
	if nav.HardwareConcurrency > 0 && cfg.NavigatorHardwareConcurrency == nil {
		cfg.NavigatorHardwareConcurrency = config.Uint32(uint32(nav.HardwareConcurrency))
	}
	if oscpuUnset := cfg.NavigatorOscpu == "" && !cfg.Has("navigator.oscpu"); oscpuUnset && nav.Oscpu != "" {
		cfg.NavigatorOscpu = nav.Oscpu
	} else if oscpuUnset && nav.Platform != "" {
		switch {
		case nav.Platform == "MacIntel":
			cfg.NavigatorOscpu = "Intel Mac OS X 10.15"
		case nav.Platform == "Win32":
			cfg.NavigatorOscpu = "Windows NT 10.0; Win64; x64"
		case strings.Contains(strings.ToLower(nav.Platform), "linux"):
			cfg.NavigatorOscpu = "Linux x86_64"
		}
	}
	if nav.MaxTouchPoints != nil && cfg.NavigatorMaxTouchPoints == nil {
		cfg.NavigatorMaxTouchPoints = config.Uint32(uint32(*nav.MaxTouchPoints))
	}

	scr := p.Screen
	if scr.Width > 0 && cfg.ScreenWidth == nil {
		cfg.ScreenWidth = config.Uint32(uint32(scr.Width))
	}
	if scr.Height > 0 && cfg.ScreenHeight == nil {
		cfg.ScreenHeight = config.Uint32(uint32(scr.Height))
	}
	if scr.ColorDepth > 0 {
		if cfg.ScreenColorDepth == nil {
			cfg.ScreenColorDepth = config.Uint32(uint32(scr.ColorDepth))
		}
		if cfg.ScreenPixelDepth == nil {
			cfg.ScreenPixelDepth = config.Uint32(uint32(scr.ColorDepth))
		}
	}
	if scr.AvailWidth > 0 && cfg.ScreenAvailWidth == nil {
		cfg.ScreenAvailWidth = config.Uint32(uint32(scr.AvailWidth))
	}
	if scr.AvailHeight > 0 && cfg.ScreenAvailHeight == nil {
		cfg.ScreenAvailHeight = config.Uint32(uint32(scr.AvailHeight))
	}

	if p.WebGL.UnmaskedVendor != "" && cfg.WebGLVendor == "" && !cfg.Has("webGl:vendor") {
		cfg.WebGLVendor = p.WebGL.UnmaskedVendor
	}
	if p.WebGL.UnmaskedRenderer != "" && cfg.WebGLRenderer == "" && !cfg.Has("webGl:renderer") {
		cfg.WebGLRenderer = p.WebGL.UnmaskedRenderer
	}
	if p.Timezone != "" && cfg.Timezone == "" && !cfg.Has("timezone") {
		cfg.Timezone = p.Timezone
	}
}

// OSFromPlatform is platform_to_os: the OS a navigator.platform value presents.
func OSFromPlatform(plat string) string {
	switch {
	case plat == "MacIntel":
		return "macos"
	case plat == "Win32":
		return "windows"
	case strings.Contains(strings.ToLower(plat), "linux"):
		return "linux"
	default:
		return "macos"
	}
}
