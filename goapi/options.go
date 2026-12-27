package camoufox

import (
	"math/rand/v2"
	"slices"
	"time"

	"github.com/lang315/camoufox/goapi/pkg/config"
	"github.com/lang315/camoufox/goapi/pkg/fingerprint"
	"github.com/lang315/camoufox/goapi/pkg/proxy"
)

// launchConfig is the internal accumulation point for functional
// options. Fields are populated by With* functions and consumed by
// Launch.
type launchConfig struct {
	executablePath   string
	headless         bool
	debug            bool
	args             []string
	env              []string
	firefoxUserPrefs map[string]any
	// callerRenderedScale is the scale the caller's layout.css.devPixelsPerPx
	// renders at (0: the system's), set by planLaunch.
	callerRenderedScale float64
	virtualDisplay      string
	managedDisplay      bool
	virtualGPU          bool
	gpu                 string
	requireGPU          *bool
	headlessGPU         *string
	renderNode          string // the environment entry that names a headless launch's GPU, if Launch adds one
	automaticNode       string // the render node planLaunch may add it for, when the caller named none
	display             *Display
	screen              *Screen
	window              *[2]uint32
	userDataDir         string

	os             []string
	cpu            *fingerprint.CPU
	firefoxVersion string
	webglConfig    *gpu
	preset         *fingerprint.Preset
	randomPreset   bool
	fingerprint    fingerprint.Fingerprint
	iKnow          bool
	rand           *rand.Rand
	locale         []string

	blockImages      bool
	blockWebRTC      bool
	blockWebGL       bool
	disableCOOP      bool
	enableCache      bool
	fonts            []string
	customFontsOnly  bool
	pinCPUCores      bool
	allowAddonNewTab bool

	customFingerprint bool // disables auto preset injection
	skipFingerprint   bool
	cfg               *config.Config

	// Written into the launch's copy of the config, never the caller's (planLaunch).
	mainWorldEval bool
	canvasNoise   *struct {
		density  float64
		strength uint32
	}
	webrtcLocalIPv4 string
	webrtcLocalIPv6 string

	canvasPlaceholder *bool // nil: the rendering plan's default (rendering.go)
	// The rendering plan's answer, which planLaunch sets (rendering.go).
	canvasCovered  bool
	claimedHostGPU *gpu
	// Whether the identity's WebGL device has WebGL2 (nil: none was drawn).
	webgl2Enabled *bool

	proxy        *proxy.Proxy
	geoIP        *bool  // nil: on for a proxy, as planLaunch decides
	geoIPAddr    string // the IP geoip places, in place of the public one
	geoIPDB      string // the database that places it; empty: the active one
	geoIPTimeout time.Duration

	addons        []string
	ublock        bool
	excludeAddons []DefaultAddon

	humanize *Humanize
}

// Option mutates a launchConfig. Pass to Launch.
type Option func(*launchConfig)

// WithExecutablePath sets the path to the Camoufox firefox binary. Required
// unless CAMOUFOX_EXECUTABLE_PATH names one: a launch without this option
// uses that variable when it is set and not blank, as the Python and
// TypeScript launchers do.
func WithExecutablePath(path string) Option {
	return func(c *launchConfig) { c.executablePath = path }
}

// Display is the monitor a headful window opens on, in the pixels the host's
// display settings report: points on macOS and Windows, device pixels on Linux,
// as Python's display probe reads them. VisibleHeight is macOS's space between
// the menu bar and the Dock, or 0.
type Display struct {
	Width, Height, VisibleHeight uint32
}

// WithDisplay names the monitor a headful window opens on, in place of the one
// goapi measures: the roomiest of the host's monitors, in CSS pixels (macOS also
// its visible frame, Windows scaled by its DPI, Linux through xrandr on X11).
// A host that cannot be measured leaves a headful launch without WithDisplay
// unbounded, as the Python launcher's display probe does.
//
// A drawn window is shrunk to fit, unless the caller set a screen.* or window.*
// key. So is the screen on a landscape monitor, when the result is landscape and
// at least 1024 wide; a portrait or square monitor shrinks no screen. A window that still needs more pixels than the monitor has (or,
// with VisibleHeight, more height than it shows) fails the launch. On a Linux
// host the window's scale (what layout.css.devPixelsPerPx, else
// window.devicePixelRatio, renders at) multiplies its size. Headless launches and
// WithVirtualDisplay ignore it and measure nothing. WithScreen takes the place
// of its width and height.
func WithDisplay(d Display) Option { return func(c *launchConfig) { c.display = &d } }

// Screen is a bound on the screen the identity claims, in CSS pixels as the
// model records screens, inclusive on both ends. Zero leaves a side open. When
// no recorded screen fits it, the bound is dropped.
type Screen = fingerprint.Screen

// WithScreen bounds the identity's screen, as Python's screen=Screen(...),
// headless and headful, in place of the monitor's size. A screen drawn from the
// fpgen model is drawn inside it on both axes; when no recorded screen of the
// OS is inside, the whole bound is dropped and the draw is unbounded, as
// Python's is. A drawn screen smaller than 1366x768 is then raised to it.
// A preset or WithFingerprint is not drawn to it. A headful launch also shrinks
// the screen (to any shape) and window to MaxWidth and MaxHeight, divided by the
// window's scale on a Linux host, and fails one whose window still needs more; the monitor's
// own size no longer bounds it, though macOS's visible height does. With
// WithScreen, a headless launch keeps a preset's scaled-display screen.
// WithVirtualDisplay bounds the draw only.
func WithScreen(s Screen) Option { return func(c *launchConfig) { c.screen = &s } }

// WithWindow fixes the outer window size of an identity drawn from the fpgen
// model, as Python's window=(width, height), positioned near the middle of the
// drawn screen and then fitted like any drawn window (goapi/README.md). WithFingerprint, WithPreset,
// WithRandomPreset and WithNoFingerprint ignore it.
func WithWindow(width, height uint32) Option {
	return func(c *launchConfig) { c.window = &[2]uint32{width, height} }
}

// WithHeadless toggles --headless on the browser CLI.
func WithHeadless(b bool) Option { return func(c *launchConfig) { c.headless = b } }

// WithOS is the identity's OS ("windows" | "macos" | "linux"), as Python's os=.
// Several draw one of them, with WithCPU only among those its CPU fits. None
// means any: weighted as the fpgen model records Firefox's OSes, or among all
// bundled presets WithRandomPreset.
func WithOS(oses ...string) Option { return func(c *launchConfig) { c.os = oses } }

// WithCPU is the CPU the identity computes as, Python's cpu=: an Arch ("x86" or
// "arm") and a Manufacturer ("intel", "amd", "apple", "qualcomm", ...), either of
// which may be left empty. A manufacturer alone implies its architecture. The
// launch fails for a CPU no real machine of the identity's OS has, and for one
// the identity's GPU or core count contradicts. Without WithOS, the OS is drawn
// among those that can have it.
func WithCPU(c fingerprint.CPU) Option { return func(lc *launchConfig) { lc.cpu = &c } }

// WithWebGLConfig is the GPU the identity claims, Python's webgl_config: a
// vendor and renderer as WEBGL_debug_renderer_info reports them, with the
// parameters fpgen recorded for it. It needs WithOS or WithCPU; with several
// OSes one is drawn. The launch fails for a pair never recorded from Firefox
// on that OS, unless WebGL is off. A vendor or renderer the Config or a preset
// already holds keeps its name over the pinned device's parameters, so the two
// can then describe different GPUs, as in Python. The canvas is covered, unless
// the pair is the host's own or WithCanvasPlaceholder(false).
func WithWebGLConfig(vendor, renderer string) Option {
	return func(c *launchConfig) { c.webglConfig = &gpu{vendor, renderer} }
}

// WithFirefoxVersion patches Firefox/<n>.0 and rv:<n>.0 in the
// preset's UA. Without it the version is the launched build's own, read
// from its application.ini; an identity claiming a version other than the
// one the browser runs is detectable.
func WithFirefoxVersion(v string) Option { return func(c *launchConfig) { c.firefoxVersion = v } }

// WithPreset uses p as the identity's device instead of a drawn preset, as
// Python's fingerprint_preset with a dict.
func WithPreset(p fingerprint.Preset) Option { return func(c *launchConfig) { c.preset = &p } }

// WithRandomPreset draws the identity's device from the bundled presets of the
// OS WithOS names (any OS without it), as Python's fingerprint_preset=True,
// instead of generating it from the fpgen model. WithPreset and
// WithFingerprint win over it.
func WithRandomPreset() Option { return func(c *launchConfig) { c.randomPreset = true } }

// WithFingerprint builds the identity from an fpgen fingerprint, as Python's
// fingerprint: its OS is its user agent's, and it wins over WithPreset and
// WithOS. One that is not desktop Firefox fails the launch, and any other
// prints a leak warning, unless WithIKnowWhatImDoing is passed.
func WithFingerprint(fp fingerprint.Fingerprint) Option {
	return func(c *launchConfig) { c.fingerprint = fp }
}

// WithIKnowWhatImDoing is Python's i_know_what_im_doing: it accepts a
// fingerprint that is not desktop Firefox and silences the leak warnings
// Python lets it silence (config values Camoufox draws itself,
// WithFirefoxVersion, the canvas placeholder, IPv6 that geolocates elsewhere).
// The proxy-without-geoip and kept-incoherent warnings stay.
func WithIKnowWhatImDoing() Option { return func(c *launchConfig) { c.iKnow = true } }

// WithRand supplies a deterministic PRNG. Skip for default
// crypto-seeded behavior.
func WithRand(r *rand.Rand) Option { return func(c *launchConfig) { c.rand = r } }

// WithConfig injects a fully-formed CAMOU_CONFIG payload. Any
// fingerprint generation done later applies as defaults on top, to the
// launch's copy: the caller's Config is not written to.
func WithConfig(cfg *config.Config) Option { return func(c *launchConfig) { c.cfg = cfg } }

// WithNoFingerprint disables automatic preset injection. Use when the
// caller has populated the Config manually.
// Set the Config's Fonts or pass WithFonts: without either the launch has no
// font spoofing and the page sees the host's fonts.
func WithNoFingerprint() Option { return func(c *launchConfig) { c.skipFingerprint = true } }

// WithProxy routes browser traffic through the given proxy.
func WithProxy(p proxy.Proxy) Option {
	return func(c *launchConfig) {
		pp := p
		c.proxy = &pp
	}
}

// WithGeoIP, when enabled, finds the public IP through the proxy, or over the
// host's own connection when none is set, as pythonlib's public_ip does; places
// it with the MaxMind database pythonlib uses; and fills the Config's timezone,
// geolocation and WebRTC IP from it, and its locale with one drawn for that IP's
// country as pythonlib's geoip draws it. Unset, it is on with a proxy whose
// server does not contain "localhost", unless the Config sets both
// geolocation:latitude and geolocation:longitude; WithGeoIP(false) keeps the
// identity's values, with a leak warning. Fields the
// caller set are kept; a locale field the caller set keeps the whole locale.
// Launch fails when the lookup fails, or for a country with no locale data
// (an unassigned code) unless the caller sets the locale. Kosovo, which the
// language-tags registry has no region for, claims its language with no region.
//
// With no proxy and an IPv4 address, the browser runs IPv4-only unless the
// host's public IPv6 address (asked once per process of api6.ipify.org, then
// v6.ident.me) geolocates to the same timezone and country, with a leak warning
// when it is elsewhere or cannot be placed.
func WithGeoIP(enable bool) Option {
	return func(c *launchConfig) { c.geoIP, c.geoIPAddr = &enable, "" }
}

// WithGeoIPAddress is WithGeoIP(true) for the given IPv4 or IPv6 address in
// place of the public one, as pythonlib's geoip="<ip>" is: no public-IP lookup,
// no proxy hop, and the WebRTC IP is the given one. An address that is none
// fails the launch with ErrInvalidIP, and one the database lacks with
// ErrUnknownIPLocation. An empty address is WithGeoIP(false), as Python's
// falsy geoip is.
func WithGeoIPAddress(ip string) Option {
	return func(c *launchConfig) {
		on := ip != ""
		c.geoIP, c.geoIPAddr = &on, ip
	}
}

// WithLocale sets the identity's locale, as pythonlib's locale= does: a tag
// ("fr-FR", "zh-Hans-CN"), a territory ("CA") or a language ("de"), a region
// drawn for either of the last two, with a leak warning for the language. One
// argument is treated as Python's str, split on commas; several as its list,
// whose elements are not split. The
// first is the Intl locale, and the list is written to locale:all. It replaces
// the Config's and geoip's locale:language, locale:region and locale:script as
// one unit: a language with no default script (zh) leaves no locale:script.
// An invalid tag fails the launch with ErrInvalidLocale. No argument, or one empty string, is unset.
func WithLocale(tags ...string) Option {
	return func(c *launchConfig) {
		if len(tags) == 1 && tags[0] == "" {
			tags = nil
		}
		c.locale = tags
	}
}

// WithGeoIPDatabase names the database every geoip lookup of the launch reads,
// as pythonlib's geoip_db does, in place of the active one, which it leaves
// unchanged. The names are those of pythonlib's repos.yml, in any case; an
// unknown one fails the launch. A deprecated database is used as named, with a
// warning.
func WithGeoIPDatabase(name string) Option { return func(c *launchConfig) { c.geoIPDB = name } }

// WithGeoIPTimeout caps each public-IP lookup (default 8s).
func WithGeoIPTimeout(d time.Duration) Option {
	return func(c *launchConfig) { c.geoIPTimeout = d }
}

// WithFingerprintOverride applies the supplied Options on top of the
// auto-generated fingerprint.
func WithFingerprintOverride(o fingerprint.Options) Option {
	return func(c *launchConfig) {
		c.os = nil
		if o.OS != "" {
			c.os = []string{o.OS}
		}
		c.firefoxVersion = o.FirefoxVersion
		c.rand = o.Rand
		c.customFingerprint = true
	}
}

// WithArgs appends raw firefox CLI args. The --juggler-pipe,
// --headless and -profile flags are managed by Launch and should not
// be passed here.
//
// Passing -profile or --profile is rejected by Launch rather than
// ignored. Launch prepends its own and Firefox honors the FIRST
// occurrence (measured -- with two -profile flags only the first
// directory is populated), so a caller-supplied one would never take
// effect, and the profile Firefox did use would be deleted on Close.
// Use WithUserDataDir to run against a specific profile directory.
//
// Launch adds -silent, so the browser opens no window until NewPage; a -silent here is
// not repeated. A URL argument makes Firefox open a window for it at launch, which is the
// startup window -silent avoids.
func WithArgs(args ...string) Option {
	return func(c *launchConfig) { c.args = append(c.args, args...) }
}

// WithEnv appends additional environment entries in "KEY=VALUE" form.
func WithEnv(env ...string) Option {
	return func(c *launchConfig) { c.env = append(c.env, env...) }
}

// WithFirefoxUserPref sets a Firefox about:config preference. Multiple
// calls accumulate. The value must be a string, an integer or a boolean:
// browser/settings/camoufox.cfg applies the prefs at startup and can set no
// other kind, so Launch refuses any other value. It must also be the pref's own
// kind, or the browser quits: a float pref such as layout.css.devPixelsPerPx is
// a string ("1.25").
func WithFirefoxUserPref(name string, value any) Option {
	return func(c *launchConfig) {
		if c.firefoxUserPrefs == nil {
			c.firefoxUserPrefs = make(map[string]any)
		}
		c.firefoxUserPrefs[name] = value
	}
}

// WithDebug enables verbose logging from the goapi launcher and
// passes --debug to the browser via CAMOU_CONFIG.debug.
func WithDebug(b bool) Option { return func(c *launchConfig) { c.debug = b } }

// WithVirtualDisplay points the browser at an X11 display
// (e.g. ":99"). Useful on Linux with Xvfb running headfully.
func WithVirtualDisplay(display string) Option {
	return func(c *launchConfig) { c.virtualDisplay = display }
}

// WithManagedDisplay is Python's headless="virtual": Launch starts an Xvfb,
// runs a headful browser on it, and Close stops it. Linux only; it needs Xvfb
// and setpriv (util-linux) on PATH, and combines with neither WithHeadless(true)
// nor WithVirtualDisplay. CAMOUFOX_VIRTUAL_DISPLAY_SIZE (WxH or WxHxDEPTH,
// default 1x1x24) and CAMOUFOX_VIRTUAL_DISPLAY_COMPOSITE=0 configure it.
func WithManagedDisplay() Option {
	return func(c *launchConfig) { c.managedDisplay = true }
}

// WithVirtualGPU is Python's headless="virtual-gpu": Launch starts a headless
// Xorg server on one GPU, runs a headful browser on it, and Close stops it, so
// canvas and WebGL render on that card rather than in software. gpu names the
// card: an index into the host's GPUs in PCI address order, a render or card
// node, a PCI address or part of one, vendor:device ids, or a vendor name; ""
// reads CAMOUFOX_GPU. A host with one GPU needs neither. Linux only; it needs
// Xorg, and without root its setuid Xorg.wrap set up to start it (the README
// has the setup command). Launch turns on Firefox's GPU prefs the caller has
// not set. It combines with none of WithHeadless(true),
// WithManagedDisplay and WithVirtualDisplay.
func WithVirtualGPU(gpu string) Option {
	return func(c *launchConfig) { c.virtualGPU, c.gpu = true, gpu }
}

// WithGPU is Python's gpu= for WithHeadless(true) on Linux: the card the browser
// draws on, named as for WithVirtualGPU. Without it that is CAMOUFOX_GPU's, the
// host's only GPU, or the one it booted on. Launch fails for a card this user
// cannot open, and when CAMOU_HEADLESS_RENDER_NODE in the browser's environment
// names another.
func WithGPU(gpu string) Option {
	return func(c *launchConfig) { c.headlessGPU = &gpu }
}

// WithRequireGPU is Python's require_gpu, for WithVirtualGPU: with true, the
// default, Launch fails with ErrGpuSoftwareFallback when the browser never
// rendered on the GPU; with false it warns and goes on.
func WithRequireGPU(require bool) Option {
	return func(c *launchConfig) { c.requireGPU = &require }
}

// WithUserDataDir runs the browser against a caller-owned profile directory
// instead of a throwaway one. State (cookies, localStorage, prefs) then
// persists across launches. Launch creates a directory that does not exist,
// and goapi never deletes it.
//
// Without this, each Launch gets a fresh temp profile that Close removes.
// That default exists because a shared profile links sessions that callers
// expect to be independent -- see issue #50.
func WithUserDataDir(dir string) Option {
	return func(c *launchConfig) { c.userDataDir = dir }
}

// WithUBlock loads the uBlock Origin the browser bundles. It is off by default:
// stock Firefox has no ad blocker, and a page can see one.
func WithUBlock() Option {
	return func(c *launchConfig) { c.ublock = true }
}

// WithExcludeAddons names the bundled addons WithUBlock does not load. It has no
// effect without WithUBlock.
func WithExcludeAddons(addons ...DefaultAddon) Option {
	return func(c *launchConfig) { c.excludeAddons = append(c.excludeAddons, addons...) }
}

// WithAddons supplies a list of paths to unpacked Firefox extensions.
func WithAddons(paths ...string) Option {
	return func(c *launchConfig) { c.addons = append(c.addons, paths...) }
}

// WithFonts is Python's fonts=: it adds the families to the identity's font
// list, the drawn one or the Config's, after it and without repeats. With
// WithNoFingerprint no draw runs, so the list is the Config's fonts plus these.
// With WithCustomFontsOnly they are the whole list. No names is no option.
func WithFonts(fonts ...string) Option {
	return func(c *launchConfig) { c.fonts = slices.Clone(fonts) }
}

// WithPinCPUCores is Python's pin_cpu_cores. A page times parallel workers and
// measures the cores the browser may use, so the identity reports the host's
// count. With true, on Linux and Windows, it keeps the drawn count, capped by
// the host's, and the browser is pinned to that many cores.
//
// Whatever this says, the drawn count is also kept when the caller set any
// navigator. key, and a browser on Linux or Windows is pinned when the identity
// reports fewer cores than the process may use, as Python's is.
func WithPinCPUCores(pin bool) Option { return func(c *launchConfig) { c.pinCPUCores = pin } }

// WithCustomFontsOnly is Python's custom_fonts_only: it sets the
// gfx.bundled-fonts.activate pref to 0, over a caller's value. It needs
// WithFonts and prints a leak warning, unless WithIKnowWhatImDoing is passed.
func WithCustomFontsOnly() Option { return func(c *launchConfig) { c.customFontsOnly = true } }

// WithBlockImages blocks all images, Python's block_images. It prints a leak
// warning, unless WithIKnowWhatImDoing is passed.
func WithBlockImages() Option { return func(c *launchConfig) { c.blockImages = true } }

// WithBlockWebRTC turns WebRTC off, Python's block_webrtc; WithGeoIP then
// writes no WebRTC IP.
func WithBlockWebRTC() Option { return func(c *launchConfig) { c.blockWebRTC = true } }

// WithBlockWebGL turns WebGL off, Python's block_webgl: no GPU is probed or
// drawn. It prints a leak warning, unless WithIKnowWhatImDoing is passed.
func WithBlockWebGL() Option { return func(c *launchConfig) { c.blockWebGL = true } }

// WithDisableCOOP turns Cross-Origin-Opener-Policy off, Python's disable_coop,
// so elements in cross-origin iframes (the Turnstile checkbox) can be clicked.
// It prints a leak warning, unless WithIKnowWhatImDoing is passed.
func WithDisableCOOP() Option { return func(c *launchConfig) { c.disableCOOP = true } }

// WithEnableCache caches previous pages and requests, Python's enable_cache, at
// the cost of memory.
func WithEnableCache() Option { return func(c *launchConfig) { c.enableCache = true } }

// WithAllowAddonNewTab lets addons open tabs, Python's allow_addon_new_tab.
func WithAllowAddonNewTab() Option { return func(c *launchConfig) { c.allowAddonNewTab = true } }

// WithCanvasNoise tunes the canvas pixel-perturbation pipeline added
// by browser/patches/canvas-spoofing.patch. density is the fraction of RGB
// channels touched per readback (default 0.0005 = 1 in 2000); strength
// is the absolute LSB delta (default 1). Larger values produce visible
// banding in headful mode — Brave's low-impact default is the safe
// starting point.
func WithCanvasNoise(density float64, strengthLSB uint32) Option {
	return func(c *launchConfig) {
		c.canvasNoise = &struct {
			density  float64
			strength uint32
		}{density, strengthLSB}
	}
}

// WithCanvasPlaceholder chooses whether canvas readback returns
// privacy.resistFingerprinting's random placeholder (#196). By default the
// rendering plan decides (rendering.go): an identity on the host's OS with no
// GPU named, or the host's own, claims the host's GPU and is not covered, and
// any other identity, whose canvas the host's real pixels would contradict, is.
// false reads the host's canvas with the fork's seeded noise for any identity (pythonlib's
// canvas_noise=False); true covers every identity.
func WithCanvasPlaceholder(on bool) Option {
	return func(c *launchConfig) { c.canvasPlaceholder = &on }
}

// WithMainWorldEval allows Page.Evaluate expressions prefixed with "mw:" to
// run in the page's own global (pythonlib's main_world_eval). Evaluation is
// isolated by default because script running in the page's world is visible
// to the page; this enables the "mw:" prefix, which opts out per call. Without it an "mw:" expression
// fails with "Main world evaluation is disabled". As in Python, an allowMainWorld
// the caller's Config sets is kept, and false sets nothing.
func WithMainWorldEval(enable bool) Option {
	return func(c *launchConfig) { c.mainWorldEval = enable }
}

// WithWebRTCLocalIP wires the dead config keys webrtc:localipv4 /
// webrtc:localipv6 from browser/patches/webrtc-ip-spoofing2.patch. When set,
// RFC1918 / ULA candidates in SDP are replaced with the supplied local
// addresses instead of falling back to the public spoof. Pass empty
// strings to leave a slot unset.
func WithWebRTCLocalIP(ipv4, ipv6 string) Option {
	return func(c *launchConfig) {
		if ipv4 != "" {
			c.webrtcLocalIPv4 = ipv4
		}
		if ipv6 != "" {
			c.webrtcLocalIPv6 = ipv6
		}
	}
}
