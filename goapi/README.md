# camoufox/goapi — Native Go client for Camoufox

Pure-Go launcher and Juggler-protocol driver for the [Camoufox](https://github.com/daijro/camoufox)
patched Firefox build. No Python, no Node, no `playwright-go` dependency.

## Status

**v0.1 — smoke-tested end-to-end** against Camoufox 150.0.2-beta.25 on
macOS arm64. v0.1 adds the WebRTC + canvas patch-companion options
(`WithCanvasNoise`, `WithWebRTCLocalIP`). The C++ patches that consume these
options live in `browser/patches/canvas-spoofing.patch` and `browser/patches/webrtc-ip-spoofing2.patch`
and require a Firefox source rebuild via `make -C browser dir && make -C browser build`.

Without `WithExecutablePath`, `Launch` uses the binary that the
`CAMOUFOX_EXECUTABLE_PATH` environment variable names (when it is set and not
blank), as the Python and TypeScript launchers do; the option wins when both
are given. With neither, `Launch` installs the browser on first use and runs it
(see "Fetching the browser").

The bare `WithExecutablePath(...)` flow still works against the stock
Camoufox release; the new keys are silently ignored by a binary that
doesn't have the matching patches applied.

Also: 150.0.2-beta.25 release tested. The `example/basic` flow (launch → newPage → goto
example.com → evaluate `navigator.userAgent` → screenshot a 1280×720
PNG) round-trips with `WithOS("windows")` returning a Windows UA, which
confirms FD 3/4 pipe wiring, `--juggler-pipe` framing, CAMOU_CONFIG
chunked env-var injection, and the Browser/Page/Runtime RPC paths.

Still v0: only a single platform proven. No Windows pipe transport.
Linux untested. WebGL/Network domains shipped but not exercised.

The package implements the launch path and Juggler RPC core:

- `pkg/browser` — finds the browser build in the cache directory the three launchers share, and downloads it when there is none
- `pkg/juggler` — pipe transport (FDs 3/4, `\0`-delimited JSON), dispatcher, sessions
- `pkg/config` — full `CAMOU_CONFIG` schema (mirrors `browser/settings/properties.json`) and env-var chunking
- `pkg/proxy` — proxy struct, the public-IP lookup (the hosts `ip.py` tries, through the proxy when one is set) and the `ip-api.com` lookup a proxied context's exit uses
- `pkg/geoip` — places an IP with the MaxMind database Python and TypeScript use, kept in the cache directory the three launchers share
- `pkg/myuri` — Go port of myuri's mouse, wheel and typing planners, run by `WithHumanize`
- `pkg/fingerprint` — the identity: fpgen draws, presets, fonts, voices, media devices and coherence
- `camoufox` — top-level public API: `Launch`, `Browser`, `BrowserContext`, `Page`

An identity claims one whole font list recorded from a real machine of its OS, and a Linux
identity's voices are the ones of the Ubuntu release that list shows. An identity pinned with an
older version, which put its list together from parts, therefore gets another font list, and on
Linux other voices, than it had there
([`font-lists-are-recorded-whole`](../ci/tribal-rules.yml)).

An identity's fonts, voices and media devices are drawn from its seed, as the Python launcher draws them, with
CPython's own generator: an identity pinned with `WithFingerprint`, `WithPreset` or a `WithConfig`
that names a user agent presents the same lists on every launch and in both launchers. An identity
nothing pins is salted from the launch's random source, so `WithRand` reproduces it. GeoIP changes neither the salt nor the
fonts, media devices, WebGL values or canvas seed. The locale geoip draws for the exit's country, and a bare `WithLocale`
draws, comes from the same seed, so a pinned identity behind one country claims one language on every launch, and its
voices, which follow the locale, stay the same. A fresh identity still draws the language by its share of the country's
population, among the languages Firefox ships a build for; a country with none is `ErrUnknownTerritory` (`geoip-locale-draw-keeps-the-languages-firefox-ships`): pass `WithLocale`, set `locale:language` and `locale:region` in the config, leave `WithGeoIP` unset and set `geolocation:latitude` and `geolocation:longitude` in the config, or pass `WithGeoIP(false)`. A context's locale (`WithContextProxy`) is not seeded: it is drawn from a random seed, and the context is placed at the exit before its identity is drawn. `NewContext` takes no locale, so at such an exit set the proxy on the launch instead.
Where the lookup runs, a caller's `geolocation:latitude` and `geolocation:longitude` replace the looked-up position, and
one of the two alone is `ErrInvalidPropertyType` before the lookup: set both, or drop it.
`Launch` fills in a copy of a `WithConfig` Config and writes nothing into the caller's.
`WithMainWorldEval` writes `allowMainWorld` after the salt and the caller's keys are taken, where Python writes `main_world_eval`; `WithCanvasNoise` and `WithWebRTCLocalIP`, which have no Python option, write theirs there too, so none of them moves a pinned identity's draws.

The salt hashes how each number is written, and Python's `1920.0` and `1920` are two identities. A `Fingerprint` holds
`float64`, which the salt writes as an integer, so here they are one: a fingerprint saved with `json.Marshal` and
reloaded with `json.Unmarshal` keeps its salt, and an fpgen fingerprint saved by Python (integral floats such as
`audio.values.*.maxValue` and `webgl2.params.*`) has another salt here than there, so it draws other fonts, voices and
media devices. Do not decode a `Fingerprint` with `Decoder.UseNumber` to match Python: the launch reads a number as
`float64`, and a `json.Number` reads as 0, which loses the window's `screenX`. A `Config` decodes with `UseNumber` itself,
and a `Preset` is typed, so neither has a spelling to keep (#683, #738).

goapi has no `slow_mo` and no `timeout`, the two Playwright launch options Python's `launch_options()` passes through. Every call takes a
`context.Context`, and its deadline or cancellation bounds the call, `Launch` included. `slow_mo` only slows each call down to make a run
watchable, so it is left to a debugger. The difference is deliberate: `ci/conformance-diffs.yml` lists both under the
`goapi-has-no-slow-mo-or-timeout` rule in `ci/tribal-rules.yml`.

goapi has no `launch_server`. Python and TypeScript serve the browser as a Playwright endpoint through Node's playwright-core;
goapi drives the browser itself over the Juggler pipe and has no Playwright server, so a served browser is left to those launchers
(`goapi-has-no-launch-server` in `ci/tribal-rules.yml`, #592).

On Linux, `Launch` points the browser at a runtime fontconfig (`FONTCONFIG_FILE`) built from
`fontconfig/<os>/fonts.conf` beside the binary, so it renders only the bundled fonts of the
identity's OS rather than the host's. The file is written to `$XDG_CACHE_HOME/camoufox/fontconfig/`
(`~/.cache` by default). A `FONTCONFIG_FILE` passed through `WithEnv` takes precedence. A bundle
without `fonts.conf` fails the launch. `pkg/fingerprint/data/font-lists.json` must match
`python/src/camoufox/font-lists.json`; a test enforces it.

A page reads the canvas and WebGL pixels the host renders, whatever the identity claims, so
`Launch` plans the rendering as the Python launcher does (#196, #581). An identity on the host's OS
with no GPU named (no `WithPreset`, no `WithWebGLConfig`, no WebGL vendor and renderer in `WithConfig`) claims the GPU the
browser reports on this machine. `Launch` reads it once per process, by starting the browser
without an identity. When fpgen has recorded that GPU, the canvas keeps the fork's seeded noise.
A named GPU that equals the
host's is claimed the same way; with `WithCanvasPlaceholder` set, or when reading the host's GPU fails (a line on the
warning output), a named GPU counts as another one. Any other identity gets `privacy.resistFingerprinting`'s random canvas placeholder and no noise
seed. `WithCanvasPlaceholder(false)` reads the host's canvas with the fork's seeded noise for any
identity, and `true` covers every one. `Browser.CanvasCovered()` reports which the launch chose. WebGPU is enabled where Firefox ships it for the claimed
device, with the host's adapter only when the identity claims the host's hardware GPU.

The identity is generated from the fpgen model by default, as Python's is: goapi embeds the model
Python pins and draws from it with a byte-exact port of fpgen's sampler (`internal/fpgen`), bounded by
the monitor a headful window opens on: the host's, which goapi measures without cgo (Windows through user32, Linux through `xrandr` on X11, macOS through AppKit), or the one `WithDisplay` names.
A portrait or square monitor bounds only the window: the claimed screen is neither drawn to fit it
nor shrunk. A headful launch on a landscape monitor shrinks the claimed screen only when the result is
landscape and at least 1024 wide. Otherwise (a ratio of 2 on a 1920x1080 monitor, say) the screen
keeps its size and only the window is fitted, so a page that goes fullscreen measures a monitor unlike
the claimed one. A Linux host's monitor is measured at the window's scale: the
`layout.css.devPixelsPerPx` pref when set, else the identity's `devicePixelRatio` as written to that pref (six significant digits: 5/3 is `1.66667`). Either is taken at the scale Gecko renders it at, 60 app units per CSS pixel divided by the pref and rounded, so `2.66667` counts as 60/22. The pref must be a finite number written as a string: `-1`, `0` and `""` are Firefox's "the system's" and are dropped, so the launch writes the ratio it claims; any other value, a number included, fails the launch.
`WithScreen(camoufox.Screen{MinWidth: 1920, MaxHeight: 1200})` bounds the screen instead, headless and
headful, as Python's `screen=Screen(...)`: it takes the place of the monitor's size, and a zero field
is open. The draw honours both axes and never fails on the bound: when no recorded screen of the OS
fits, the whole bound is dropped without a message and the draw is unbounded, as in Python; a drawn screen smaller than 1366x768 is then raised to it. A preset or
`WithFingerprint` is not drawn to it. A headful launch also shrinks the screen and window to the
maxima, whatever shape that leaves the screen (macOS's visible height still applies to the window), and `WithVirtualDisplay` bounds the draw
only. `WithWindow(1280, 720)` fixes the outer window of a drawn identity, as Python's
`window=(1280, 720)`: it is centred vertically on the drawn screen and offset horizontally from the
centre by the drawn `window.screenX`, then shrunk to fit the screen like any
other window, and on a headful launch the monitor. With a `screen.*` or `window.*` key in the Config,
the drawn window and available screen are still fitted to the screen claimed, yours or the drawn one,
and no value of yours changes, a `WithWindow` size included; the screen is not shrunk to the monitor,
nor is a window size the identity carries. A headful launch then fails a window size the identity carries (yours, or a drawn
one) that the monitor cannot hold. A size a preset or `WithFingerprint` leaves out is still fitted to
the monitor. An axis that could not hold a `window.inner*` of yours stays unset. A screen drawn at
a browser zoom is moved to the display's own scale, and the window with it. A preset,
`WithFingerprint` and `WithNoFingerprint` ignore `WithWindow`. The first draw in a process unpacks the model's
`values.dat` (211 MB) into `<cache>/fpgen` (the TypeScript launcher's directory) or
`$CAMOUFOX_FPGEN_DATA`, and checks it against the pinned sha256 in every process, as
Python does. Beside it goes the install the TypeScript launcher leaves (the model's three files and its
`.pinned-model` stamp), so neither launcher reinstalls the model under the other. `WithRandomPreset()` draws a bundled
preset instead, as Python's `fingerprint_preset=True`, and `WithPreset(p)` names the device, as
Python's `fingerprint_preset` dict. `WithFingerprint(fp)` builds it from an fpgen fingerprint, as Python's
`fingerprint`: `fingerprint.Fingerprint` decodes from the JSON fpgen generates, `fpgen.yml` maps it
onto the config, its OS is its user agent's whatever `WithOS` says, and it wins over `WithPreset`. An
identity whose source named no GPU draws one as Python's `sample_webgl_for_screen` does: weighted as
fpgen records Firefox on its OS, among the GPUs its screen, cores and CPU can stand beside, seeded by
the identity. The identity then claims one WebGL device fpgen recorded behind its GPU, named, drawn or
the host's, as Python's `webgl.py` does: its WebGL1 and WebGL2 extensions, parameters and shader
precisions, corrected for the shipped Firefox as `to_config` corrects them, with
`webgl.enable-webgl2` set to whether the device has WebGL2. A GPU fpgen never recorded fails the
launch, since no recorded data stands behind it. `WithWebGLConfig(vendor, renderer)` names the GPU as
Python's `webgl_config` does: it needs `WithOS` or `WithCPU`, takes that GPU's recorded device and covers the
canvas unless it is the host's own. A vendor or renderer the Config or a preset already holds keeps its name over the
pinned device's parameters, so the two can then describe different GPUs, as in Python. With several `WithOS`
names one is drawn, and the launch fails if the pair is not recorded there. With WebGL on, it also fails for a
pair never recorded from Firefox on that OS and for a CPU the GPU contradicts. It cannot combine with
`WithNoFingerprint`. `ci/tests/test_goapi_identity_draw_vectors.py` and
`ci/tests/test_goapi_webgl_vectors.py` hold the draws of a GPU the Config names or goapi draws to pythonlib's. A
fingerprint that is not desktop Firefox fails the launch
and any other prints a leak warning; `WithIKnowWhatImDoing` accepts the first and silences the leak
warnings Python's `i_know_what_im_doing` silences. `pkg/fingerprint/data/fpgen.json` must match
`python/src/camoufox/fpgen.yml`; `ci/tests/test_goapi_fpgen_map.py` enforces it.

A drawn Linux identity is Ubuntu's Firefox (`X11; Ubuntu; Linux x86_64`), matching its fonts and voices; a user agent from `WithConfig`, a preset or `WithFingerprint` is kept.

Every identity claims the CPU its page computes as, `cpu:arch` and `cpu:manufacturer`, and the launch sets
`general.cpu_identity` to match (and `media.libvpx.realtime_only` for ARM Windows and Linux), as Python does:
the GPU decides where it can, then a core count only Intel ships (which never makes an ARM CPU x86), and any
other x86 identity draws its vendor at Firefox's own x86 split, seeded by the identity. `WithCPU(fingerprint.CPU{Arch: "x86", Manufacturer: "amd"})`
names it, as Python's `cpu=`; either side may be left empty, and a manufacturer alone implies its architecture.
The launch fails for a CPU no machine of the identity's OS has (an AMD Mac), and for one its GPU or core count
contradicts. With no `WithOS`, the OS is drawn among those that can have the CPU; `WithOS("macos", "linux")`, as Python's
`os=[...]`, draws one of the OSes it lists, among those that can have the CPU when there is one. A Mac on an x86 CPU,
named or drawn, gets a screen and core count an Intel Mac has. On a host with 22 or 23 logical CPUs, a count no
Intel Mac has, an x86 `WithCPU` draws no Mac, and `WithOS("macos")` alone fails with that reason. A
`navigator.hardwareConcurrency` the caller sets is judged instead, and no count is judged with another `navigator.` key
set or with `WithPinCPUCores(true)` on Linux or Windows. `WithCPU` cannot combine with `WithNoFingerprint`.
`ci/tests/test_goapi_cpu_vectors.py` holds this to pythonlib's.

The launch also fails, as Python's does, for an empty `cpu:arch`, `cpu:manufacturer` or `navigator.userAgent`: no
browser reports one. An empty value reaches it in `Config.Extra`, which is where `config.Config`'s `UnmarshalJSON` puts
one it decodes from JSON, because the named field would read it as unset. A preset decoded from JSON whose own
`userAgent` is `""` fails a launch and `NewContext` too; in a Go literal, an empty field is unset.

**Core count.** A page times parallel workers and measures the cores the browser may use, so
`navigator.hardwareConcurrency` is the host's count, snapped down into the counts real machines ship with
(4, 6, 8, 10, 12, 14, 16, 18, 20, 22, 24, 28, 32). `WithPinCPUCores(true)`, Python's `pin_cpu_cores=True`, keeps the
drawn count instead, capped by the host's, on Linux and Windows. It is off by default. A pin the system refuses (a restricted
container) prints a `LeakWarning`, and the launch goes on unpinned. A launched Apple Silicon Mac
claims a count Apple ships: one Apple does not ship becomes the next lower one (18 is 16, 22 is 20), and one below 8
becomes 8. A Mac's pinned draw lands on a count a Mac reports: a 22 drawn, or capped by the host, becomes 20. A count
you set stays. A launched Apple Silicon Mac on a host with fewer than 8 logical CPUs claims 8 and prints a
`LeakWarning`; `WithCPU(fingerprint.CPU{Arch: "x86"})` gives an Intel Mac, which exists with 4 and 6.

On Linux and Windows the browser, with every process it starts, runs on as many of the host's cores as the identity
reports when that is fewer than the launching process may use: adjacent cores from a random start. This happens with
the option off too, as in Python, on a host with 5, 7, 9, 11, 13, 15, 17, 19, 21, 23, 25-27, 29-31 or more than 32
cores (a 64-core host reports 32 and the browser gets 32), and for a lower `navigator.hardwareConcurrency` the caller
set. Any `navigator.` key the caller sets (`navigator.doNotTrack` alone, say) keeps the drawn count instead of the
host's, as in Python, so the browser is then pinned to the drawn one with the option off. A host with 1-3 cores reports 4 and nothing is pinned. macOS has no affinity API, so nothing is pinned there.
A pin the OS refuses is silent, as in Python: the browser runs on every core while the identity reports fewer.
Launches need no lock: Linux pins only the thread that starts the browser, Windows only the new process.
`ci/tests/test_goapi_core_count_vectors.py` holds the counts to pythonlib's.

**Fonts.** `WithFonts("Arial", "Helvetica")` adds families to the identity's font list, as Python's `fonts=`:
after the drawn list, or after `Config.Fonts` when that is set (those skip the draw), without repeating a family
(a family differing only in case is another family), and not checked against the bundle. A launch that passes
`WithFonts` claims the identity's list as well; pass `WithCustomFontsOnly()` to claim only yours. With
`WithNoFingerprint()` no draw runs, so the list is `Config.Fonts` plus yours. No names is no option. For a Windows
identity the scrollbars follow the list: one with a Windows 11 font gets overlay scrollbars and one without gets
Windows 10's classic ones, unless `ui.useOverlayScrollbars` is set with `WithFirefoxUserPref`. A drawn list
is one or the other: about one in six has no Windows 11 font. `WithCustomFontsOnly()`, Python's `custom_fonts_only`, claims the `WithFonts` families alone, sets
`gfx.bundled-fonts.activate` to 0 (over a caller's value), prints a leak warning, and fails the launch without
`WithFonts`.

**GeoIP.** The database downloads on first use and is refreshed once it is a week old; a failed refresh keeps the local
copy, with a warning. `WithGeoIP(true)` places the public IP (through the proxy, or the host's own connection); `WithGeoIPAddress("8.8.8.8")`
places the given IPv4 or IPv6 address instead, as Python's `geoip="<ip>"` does, with no public-IP lookup and that address as
the WebRTC IP. It fails with `ErrInvalidIP` for a string that is no address and `ErrUnknownIPLocation` for one the database lacks;
an empty address is `WithGeoIP(false)`. `WithGeoIPDatabase("MaxMind GeoLite2")` names the database every lookup of the launch reads
(`geoip_db`; the names of `python/src/camoufox/repos.yml`, in any case), without making it the active one; an unknown name fails
the launch. The last of `WithGeoIP` and `WithGeoIPAddress` wins. A timezone that a `WithPreset` preset
carries stays over the exit's, as in Python.

**Locale.** `WithLocale("fr-FR")` is Python's `locale=`: it replaces the config's and geoip's `locale:language`,
`locale:region` and `locale:script` as one unit, and the launch asks for that UI language and search region. A language
with no default script (`zh`) leaves no `locale:script`, so `zh-TW` is asked for as `zh-TW`. Likewise geoip adds none of
the three to a config that sets any `locale:*` key, `navigator.language` or `headers.Accept-Language`. A territory (`"CA"`, upper case)
draws a language of it, and a language (`"de"`, lower case) draws a region, with a leak warning, each from the identity's seed. A country the language-tags registry has no region for (Kosovo, `"XK"`) draws its language alone, written as `locale:language` and `navigator.language` with no `locale:region`, as Python does (#562). Several tags
(`WithLocale("en-US", "fr-FR", "de")`) make the first the Intl locale and write the list to `locale:all`. One
argument is treated as Python's `str` and split on commas; several as its list, whose elements are not split. An invalid tag fails the launch with `ErrInvalidLocale`. A `WithLocale`, or any locale the config sets (`locale:*`, `navigator.language`, `headers.Accept-Language`), skips geoip's locale draw, so a geoip launch from a country none of whose languages Firefox ships a build for no longer fails; its timezone, geolocation and WebRTC IP still come from the exit. A bare territory of that kind given to `WithLocale` still fails with `ErrUnknownTerritory`.

**The host's display, theme and decoders.** As Python does, so a page reads the identity and not the machine:
every identity claims `cssMedia:colorGamut` `srgb` and `cssMedia:dynamicRange` `standard`, `screen:orientation`
and its angle follow the screen's shape, and an identity of another OS than the host's claims that OS's HEVC
(`mediaCapabilities:canPlayType` and `:decodingInfo`; an identity of the host's own OS keeps the real
decoder). Each `NewContext` identity answers HEVC by its own OS in the same way, as Python's does, unless a
Config key sets `mediaCapabilities:*`, which then answers in every context. The colour scheme is the host's. The launch pins `dom.quotaManager.temporaryStorage.fixedLimit` to half
the disk a stock profile lives on, as `utils.py` does, so a throwaway profile on a tmpfs does not read a RAM-sized
disk; `ci/tests/test_goapi_quota_vectors.py` holds that arithmetic. A Config key or `WithFirefoxUserPref` wins.
goapi sets no HTTP/3, session-history or `ui.font.*` pref: Firefox and `font-system-fonts-css2.patch` already
answer them (`goapi-sets-no-pref-firefox-already-answers` in `ci/tribal-rules.yml`).

**Breaking change:** `config.Config.DisableTheming` is gone, as Firefox removed the `disableTheming` key in
156.0.1-beta.37 (`browser/settings/properties.json` keeps it, marked removed). A caller that sets the field no longer
compiles; delete the line.

**Blocking and caching.** As the Python arguments of the same names: `WithBlockImages()` loads no image,
`WithBlockWebRTC()` turns WebRTC off (geoip then writes no WebRTC IP), `WithBlockWebGL()` turns WebGL off (no GPU is
probed or drawn), `WithDisableCOOP()` turns Cross-Origin-Opener-Policy off so a cross-origin iframe's checkbox can be
clicked, `WithEnableCache()` caches previous pages and requests, and `WithAllowAddonNewTab()` lets an addon open
tabs. A pref set with `WithFirefoxUserPref` wins over each but `WithBlockWebGL`. With `WithUserDataDir`, a launch
without `WithBlockImages`, `WithBlockWebRTC` or `WithDisableCOOP` puts the stock value back over the one an earlier
launch left in the profile's `prefs.js`. `allow_webgl` is not an argument of Python's `launch_options()`, so goapi has
no option for it.

**Leak warnings.** A launch prints the leak warnings of `python/src/camoufox/warnings.yml` to stderr,
as `camoufox: LeakWarning: <text>`, on the inputs Python raises them for: a config value Camoufox
draws itself (navigator, locale, geolocation and timezone, User-Agent header, screen and window,
`navigator.maxTouchPoints`, `instantAnimations`), `WithFirefoxVersion`, `WithFingerprint`, an Apple Silicon Mac
claiming more cores than the host has, a proxy off
localhost with `WithGeoIP(false)` and no spoofed position, the canvas placeholder, IPv6 that geolocates elsewhere, and a
value coherence keeps as the caller set it, `WithBlockImages`, `WithBlockWebGL`, `WithDisableCOOP` and
`WithCustomFontsOnly`. The texts name goapi's options. An `audio:seed` in
`Config.Extra` is dropped with Python's `FutureWarning`. Python's warning for
`is_mobile`, which goapi has no option for, is not raised.

**Config passthrough.** A `config.Config` decoded from JSON keeps every key: one `Config` has no field for,
and a value of another type than its field holds, go to `Config.Extra`, as `launch_options()` passes the keys of its
`config` dict. A float with no fraction (`1920.0`) is an integer. The launch checks the caller's config against the
build's `properties.json`, as `validate_config` does, and returns `ErrInvalidPropertyType` for a value of another type
than the property declares, a `voices` entry that lacks a field, a malformed `voices:speechd`, or a `timezone` that is
not an IANA name, spelled exactly (`Europe/Paris`), or a GMT offset (`GMT+5:30`); a preset's zone is held to the same rule,
at launch and in `NewContext`. A key the build does
not know, or has removed, passes unchecked. A build with no
`properties.json` fails the launch. A launch moves a key in `Extra` that `Config` has a field for into that field, so
`Extra: {"navigator.hardwareConcurrency": 2}` is read and kept as `NavigatorHardwareConcurrency` is. Setting both fails
the launch, naming both; an empty `Extra` value (`""`, `[]`) is as unset as an empty field for that check, so it does not. A key the
caller sets empty is kept as Python keeps it, and no draw fills it: `"voices": []` leaves the identity no voices, a
`mediaDevices:` key stops the device draw, a `timezone` or `locale:` key stops geoip's (an empty `timezone` is no zone, and fails the launch), and `navigator.appVersion`,
`cssMedia:*`, `screen:orientation`, the `webGl:` and `webGl2:` keys and `webrtc:ipv4` stay as set. A JSON `Config` holds
such a value in `Extra`, and an empty list or map in a field (`Voices: []config.Voice{}`) is recorded there at launch;
a string field set to `""` in Go reads as unset, so set it through `Extra`. `fonts: []` is drawn, as Python does. A value the
field does not hold (`"fonts": [1]`, a bool for a number) fails the launch with `ErrInvalidPropertyType`, naming the key
and the field's type. A key the build has removed is not moved and not checked. Options that write a key follow
Python: `WithMainWorldEval(true)` is `set_into(config, 'allowMainWorld', True)`, so an `allowMainWorld` in the
caller's `Config`, as a field or in `Extra`, wins and `false` sets nothing; `WithCanvasNoise` and `WithWebRTCLocalIP`
have no Python option, so theirs win over the caller's keys. None of them writes the caller's `Config`.
`ci/tests/test_goapi_config_validation_vectors.py` holds the type rules to pythonlib's.

**Coherence.** Every identity passes the whole-identity checks of `python/src/camoufox/coherence.py`,
ported rule for rule in `pkg/fingerprint/coherence.go`, whatever built it. A value the rest of the
identity rules out is repaired where the right value is determined: an Apple Silicon Mac reports a
colorDepth of 30, and a touch-point count above 10 becomes 0. A GPU a preset brought that
the identity cannot have, such as an Intel Mac GPU beside a core count no Intel Mac reports, is dropped
and drawn again from those that fit. A value set in `WithConfig` is kept as passed, with a leak
warning naming it that `WithIKnowWhatImDoing` does not silence. So is a user agent in `WithConfig` that names
another Firefox version than the build that runs. A fingerprint's devicePixelRatio that no
display mode of its OS offers, or that Firefox would report at another ratio (a mode's nominal 1.75, which
renders at 60/34), moves to the nearest display mode's rendered ratio, or to `layout.css.devPixelsPerPx`
when that is set, with the screen rescaled. A pref that renders at no display mode leaves
`window.devicePixelRatio` out of the config, so the page reports the ratio it renders at. A portrait
or phone-sized screen turns landscape and is lifted to 1366x768.
`ci/tests/test_goapi_coherence_vectors.py` holds the rules to pythonlib's results, and
`ci/tests/test_goapi_warnings_data.py` holds `data/warnings.json` to `warnings.yml`.

**Parity with the Python launcher.** The `conformance` CI gate (`ci/run_conformance.py`) gives goapi
the input of every scenario `ci/golden/launch_golden.py` records from Python's `launch_options()`
(`TestEmitConformancePlans` writes the plan `Launch` would start), and compares the two key by key.
What goapi does not do yet, or cannot be told, is listed in `ci/conformance-diffs.yml` with its issue, or with the rule in `ci/tribal-rules.yml` that makes the difference deliberate.

A launch has no ad blocker, as stock Firefox has none. `WithUBlock()` loads the uBlock Origin its build bundles
under `addons/` after the addons `WithAddons` names, as Python's `ublock=True` does, and page requests then wait
for its filter lists on every launch. A build that bundles none still launches, with a `RuntimeWarning` naming the
path. `WithExcludeAddons(camoufox.UBO)` has no effect without `WithUBlock()`.

## Features

- **Phase 1** — dialog, navigation (Goto/NavigateGuarded), console/pageerror/crash events, keyboard, mouse (move/click/wheel), permissions, hover, scroll-into-view, bounding-box, element screenshot, wait state machine
- **Phase 2** — file upload, download, file-chooser intercept, accessibility tree, touch events, frame URL/Name
- **Phase 3** — XPath query, shadow DOM pierce, mutation observer, resilient selector (CSS/XPath/Text/TestID), navigation guard with bot-wall detection, React fiber props
- **Phase 4** — scroll (ScrollTo/ScrollBy/ScrollToBottom with jitter), dismiss overlays, fill form (label/name/placeholder/aria-label matching), extract text, page summary (title/headings/main text), localStorage/sessionStorage, StorageState snapshot, page state snapshot

## Quickstart

```go
import (
    "context"
    "github.com/lang315/camoufox/goapi"
)

func main() {
    ctx := context.Background()
    b, err := camoufox.Launch(ctx,
        camoufox.WithExecutablePath("/path/to/camoufox/firefox"),
        camoufox.WithOS("windows"),
        camoufox.WithHeadless(true),
    )
    if err != nil { panic(err) }
    defer b.Close()

    bc, _ := b.NewContext(ctx)
    p, _ := bc.NewPage(ctx)
    _, _ = p.Goto(ctx, "https://example.com")
    ua, _ := p.Evaluate(ctx, "navigator.userAgent")
    println(ua.(string))
}
```

## Virtual display

On Linux, `WithManagedDisplay()` is Python's `headless="virtual"`: `Launch` starts an Xvfb, runs a headful browser
on it, and `Close` stops it. It needs `Xvfb` and `setpriv` (util-linux) on `PATH`, the `xvfb` and `util-linux`
packages on Debian and Ubuntu. Xvfb has no GPU, so canvas and WebGL render in software. `setpriv` has the kernel stop
Xvfb if the launcher dies without closing, by `SIGKILL` too. Where `/tmp/.X11-unix` is not writable (WSLg mounts it
read-only), Xvfb listens on its abstract socket only, on a free number from :99 to :199. `WithVirtualGPU` fails where that folder is on a read-only mount.

```go
b, err := camoufox.Launch(ctx, camoufox.WithExecutablePath(exe), camoufox.WithManagedDisplay())
if err != nil { panic(err) }
defer b.Close()
```

It cannot be combined with `WithHeadless(true)` or `WithVirtualDisplay`, which points at an X server you run yourself.
`CAMOUFOX_VIRTUAL_DISPLAY_SIZE` (`<width>x<height>` or `<width>x<height>x<depth>`, default `1x1x24`) sets the screen
of Xvfb; the identity's screen does not come from it. `CAMOUFOX_VIRTUAL_DISPLAY_COMPOSITE=0` turns off the
Composite extension, which Playwright up to 1.57 needs to record video.

## Virtual GPU display

On Linux, `WithVirtualGPU(gpu)` is Python's `headless="virtual-gpu"`: `Launch` starts a headless Xorg server bound to one
GPU, runs a headful browser on it, and `Close` stops it, so canvas and WebGL render on that card where `WithManagedDisplay`
renders in software. The identity claims the GPU that renders, and two cards render differently, so the card is named,
never guessed. `gpu` is an index into the host's GPUs in PCI address order, a render or card node (`renderD128`,
`/dev/dri/card0`), a PCI address or part of one (the stable choice), `vendor:device` ids, or a vendor name; `""` reads
`CAMOUFOX_GPU`. A host with one GPU needs neither, and several GPUs with none named fail with `ErrAmbiguousGpuSelection`.

```go
b, err := camoufox.Launch(ctx, camoufox.WithExecutablePath(exe), camoufox.WithVirtualGPU("0000:03:00.0"))
if err != nil { panic(err) }
defer b.Close()
```

It needs `Xorg`. Without root it also needs the setuid `Xorg.wrap` to start Xorg as root for any user, and the card's
config in `/etc/X11`. `camoufox gpu-setup <gpu> | sudo sh` (the [command line](#the-camoufox-command)) does both, and every
failure that setup would fix ends with that command. Launch turns on Firefox's GPU prefs (`gfx.webrender.all`, `layers.acceleration.force-enabled`,
`gfx.x11-egl.enabled`, `gfx.canvas.accelerated`, `gfx.canvas.accelerated.force-enabled`) that `WithFirefoxUserPref` has
not set, and after the browser starts it draws a WebGL frame and waits up to 30 s (`CAMOUFOX_GPU_WAIT_S`) for the card
to show work, in a page of a context of its own (the profile's context with `WithUserDataDir`). A browser that never rendered on the card fails the launch with `ErrGpuSoftwareFallback`;
`WithRequireGPU(false)` warns instead. Xorg runs with `-sharevts`, and a launch that moves the console to another VT
puts it back and fails with `ErrGpuVtTakeover`.

`WithVirtualGPU` cannot be combined with `WithHeadless(true)`, `WithManagedDisplay` or `WithVirtualDisplay`, and
`WithRequireGPU` applies to it only.

A launch with no real desktop (`WithHeadless(true)`, `WithManagedDisplay`, `WithVirtualDisplay` or `WithVirtualGPU`) renders at a `devicePixelRatio` of 1,
so an identity it draws, and that of each of its contexts, is a machine recorded at 1, as in Python. Another ratio in the
`layout.css.devPixelsPerPx` pref or in `window.devicePixelRatio`, or a `WithScreen` bound that only other machines fit, leaves the draw open to all of them.

On a launch with no real desktop, a Linux identity gets Ubuntu GNOME's system colours, drag
threshold and scrollbar-track click, through `ui.*` prefs, and a Windows identity on a Linux host gets Windows'
(Windows 11's or Windows 10's, by its fonts; a Windows host answers its own). A macOS identity gets none. A pref
you set wins. A headful launch keeps the host's theme. The look belongs to the launch, so a context of another
OS on it reads the same colours.

### Headless on a Linux GPU

`WithHeadless(true)` on Linux names a card's render node to the browser in `CAMOU_HEADLESS_RENDER_NODE`, and an identity on
the host's OS claims the GPU the browser then draws on, with or without a display.

- **A card you name** with `WithGPU(gpu)` (Python's `gpu=`, with the selectors above) or `CAMOUFOX_GPU` is used as it is.
  `Launch` fails when no card or several match, and with `ErrGpuSoftwareFallback` when this user cannot open its render node
  (usually the `render` group is missing).
- **With none named** it is the only GPU, else the one the host booted on, and only where that costs the launch nothing. When
  this user cannot open the card, or an identity on the host's OS cannot claim its GPU (fpgen never recorded it, `WithCPU` or
  `WithWebGLConfig` contradicts it, or the card gives no hardware WebGL), no card is named, and headless WebGL is the
  display's, or llvmpipe without one. Finding out takes a second GPU probe, one more start of the browser per process.
  A card whose probe fails is not tried again in that process. That probe takes at most half of the time left in `ctx`,
  and running out of it counts as a failure: a slow card under a short deadline is not used again in that process.
- **An identity of another OS** claims nothing of the card, so `Launch` names the card without probing it. If its driver does
  not work headless, set `CAMOU_HEADLESS_RENDER_NODE` to an empty value, which restores software.
- **A named card that draws in software**, whoever named it, is a warning where `Launch` probes the GPU.
- **Several GPUs, none the boot card and none named:** `Launch` names no card either, and warns. A launch `WithNoFingerprint`
  names only a card you name.
- **`WithEnv("CAMOU_HEADLESS_RENDER_NODE=/dev/dri/renderD128")`** wins over `CAMOUFOX_GPU` and the automatic choice,
  unchecked. An empty value is software. Beside a `WithGPU` that is another card it is an error.
- **A GPU that is not on PCI** (a Raspberry Pi's) counts as none.
- **A browser older than v159.0-beta.35-fork.10** ignores the name, and the identity claims what it draws on.

**What a user will notice:** `CAMOUFOX_GPU`, which only `WithVirtualGPU` read before, now applies to `WithHeadless(true)` on
Linux too. A value that names no usable card fails a launch that used to ignore it, whatever OS the identity has, and also
where there is no `/dev/dri`, as in a container without the device. Unset it there.
An identity on the host's OS now claims the real GPU, so `NewContext` refuses a preset that names llvmpipe there.

## One browser, many identities

`NewContext` with any `ContextOption` gives the context its own identity, as Python's `NewContext`: a device drawn for it, or a preset's, handed to the browser by an init script that runs before any page script, with its own user agent, viewport, timezone and locale. `NewContext(ctx)` with no option presents the launch's identity.

```go
b, err := camoufox.Launch(ctx, camoufox.WithExecutablePath(exe), camoufox.WithCanvasPlaceholder(true),
    camoufox.WithOS("windows", "linux"))
if err != nil { panic(err) }
defer b.Close()

win, _ := b.NewContext(ctx, camoufox.WithContextOS("windows"))
mac, _ := b.NewContext(ctx,
    camoufox.WithContextOS("macos"),
    camoufox.WithContextProxy(proxy.Proxy{Server: "http://proxy.example:8080"}),
)
```

- `WithOS("windows", "linux")` keeps every Mac out of the launch's draw. A browser drawn as an Apple Silicon Mac has no Windows context.
- `WithContextOS("")` draws any OS; `WithContextPreset` takes a recorded device instead. Its
  fonts and voices are drawn fresh for each context, unless it is of the launch's OS (see the font list below), as Python's `NewContext` does.
- `WithContextProxy` routes the context through the proxy and places it where the proxy exits: the exit IP's timezone, a locale of its country, its address for WebRTC and its position, looked up through the proxy. The lookup runs for every proxied context, and `NewContext` fails when it fails; `WithContextWebRTCIP` and `WithContextGeolocation` replace the last two of its answers.
- A browser launched on its host's OS with the canvas mode left to the launcher renders its canvas as the host, so its contexts claim the host's OS and GPU, and `NewContext` fails for another. Launch with `WithCanvasPlaceholder(true)` to mix OSes.
- A context claims the CPU architecture its browser computes as (`general.cpu_identity`, set by the launch's identity or `WithCPU`), as Python's `NewContext` does: it draws a GPU that sits beside that CPU, an OS that CPU runs when none is given (an x86 browser gives a macOS context an Intel Mac, an ARM one an Apple Silicon Mac), and `NewContext` fails, with Python's reason, when no recorded GPU fits or a preset or the host's GPU claims the other architecture. Launch a separate browser for an identity with another CPU.
- A context claims the `navigator.hardwareConcurrency` its browser's launch reports, as every context runs on the same cores; a preset's count is replaced. A context whose machine does not have that count takes the next lower one it has (an Apple Silicon Mac claims 20 for 22, an Intel Mac with Intel graphics 16), and an Apple Silicon Mac claims 8 below 8. A `WithNoFingerprint` launch with no count of its own records none, so its contexts keep their draws.
- The launch's font list is a whitelist for the whole process, so a context of the launch's own OS claims it, with the Linux voices that go with it. A context of another OS draws its own list: the fonts in it that the launch dropped cannot render, and `NewContext` prints a warning naming them.

## Pages a context opens

A `window.open` popup or a `target=_blank` link opens a page the caller never asked for. `BrowserContext.Pages` lists every open page of the context, `NewPage`'s included, and `OnPage` runs a function for each new one:

```go
popups := make(chan *camoufox.Page, 1)
cancel := bc.OnPage(func(p *camoufox.Page) { popups <- p })
defer cancel()

_ = p.Click(ctx, "a[target=_blank]")
popup := <-popups // still on about:blank; it navigates to the link afterwards
```

`Launch` starts the browser with `-silent`, as Playwright does: no window opens until `NewPage`, so a context's `Pages` holds only the pages it opened afterwards. A startup window made the first `NewPage` wait seconds on Windows (#454).

The browser is built without Firefox's startup cache (#561). With `WithUserDataDir`, a relaunch therefore rebuilds XUL prototypes and their scripts, the system-script bytecode the script preloader does not hold, and the self-hosted JavaScript bytecode; `scriptCache.bin`, `urlCache.bin` and `webext.sc.lz4` are still kept.

A page leaves `Pages` when the browser closes it. `OnPage` fires once the page's main execution context exists, so the function may `Evaluate`.

## Main-world evaluation

`Page.Evaluate` runs in an isolated world: it sees the DOM but not the page's own
JavaScript globals or the properties page scripts set on DOM nodes. Script running in
the page's world is visible to the page, so isolation is the default and main-world
evaluation is an opt-in, per call. Launch with `WithMainWorldEval(true)` and prefix the
expression with `mw:`, as with pythonlib's `main_world_eval`:

```go
b, err := camoufox.Launch(ctx,
    camoufox.WithExecutablePath("/path/to/camoufox/firefox"),
    camoufox.WithMainWorldEval(true),
)
// ...
v, err := p.Evaluate(ctx, "mw:typeof window.myPageGlobal")
```

Without the option an `mw:` expression fails with `Main world evaluation is disabled`.
Only values come back: a DOM node is returned as the string `"ref: <Node>"`.
An object reached twice comes back as the same value in both places; one that contains
itself fails with `camoufox: main-world result contains a cycle`.

## Element handles from an expression

`Page.QuerySelector` is not the only way to get an `ElementHandle`:

```go
// Any expression that yields a node, run in the same isolated world as Evaluate.
form, err := p.EvaluateElement(ctx, `document.querySelector("input").form`)
if err != nil || form == nil { /* nil, nil: the expression gave null or undefined */ }

// A JS function expression, called with the element as its first argument.
id, err := form.Evaluate(ctx, `el => el.id`)

// element.querySelector; nil, nil when nothing inside the element matches.
field, err := form.QuerySelector(ctx, "[name=email]")
```

An `mw:` expression (with `WithMainWorldEval(true)`) runs once in the page's own world, and
the element it yields comes back as an isolated-world handle; taking the handle runs no
page code. This is how to take an element found through state only the page's scripts can
read. A main-world object that is not a node, or a symbol, is an error naming
`page.evaluate()`.

`EvaluateElement` fails loudly instead of returning a handle that is not an element: a
number, string or plain object is an error, a node that is not an element (a text node, a comment, the
document) is an error, and so is an element of an iframe's document, because a handle
carries the main frame and `Click` would aim its frame-relative coordinates at the main
page. `ElementHandle.Evaluate` decodes the value as `Page.Evaluate` does.

## Humanized input

The browser does not humanize input: each input call is one native event, and no `humanize*`
config key reaches it. goapi humanizes in the driver, as the Python and TypeScript launchers do
([`docs/humanize.md`](../docs/humanize.md)), with `pkg/myuri`, a Go port of
[myuri](https://github.com/JWriter20/Myuri)'s smart actions: paths, clicks, typing and wheel turns as
the people it was fitted to make them on the identity's OS, and the decisions around a click (scroll
into view, the point, whether the press would land on the element, trying again when it does not).

```go
// myuri on every channel
b, err := camoufox.Launch(ctx, camoufox.WithExecutablePath(bin), camoufox.WithHumanize(&camoufox.Humanize{}))

// per channel, replayable: the same seed makes a launch send the same calls
seed := uint64(1234)
camoufox.WithHumanize(&camoufox.Humanize{
    Scroll: &camoufox.Engine{Name: "raw"}, // goapi's own calls; "myuri" is the default
    Seed:   &seed,
    // myuri's settings, by the names of its README; any subset
    Settings: map[string]any{"typing": map[string]any{"wpm": 70}},
})
```

Without `WithHumanize` every channel is raw: goapi sends what it always has. An engine name other
than `"myuri"` (or its alias `"cursory"`) or `"raw"`, an unknown or mistyped key in `Settings`, or a
seed of 2^32 or more, makes `Launch` return an error. The OS myuri
models is the identity's (`WithOS`, or the config's user agent).

`Settings` are [myuri's settings](https://github.com/JWriter20/Myuri#settings) (speeds, overshoot,
typing mistakes and pauses), with the names it gives them in TypeScript; the Python launcher spells
the same keys in snake_case. The seed draws one person around them for the whole browser, each value
within ±`variation` (0.2) of the one set, so a seed types, moves and scrolls at one speed;
`{"variation": 0}` plays them exactly. A Camoufox identity points with a mouse, the one scroll
device the port has: `scroll.device: "trackpad"` is an error.

**Breaking change:** `Engine.WPM` is gone, as myuri 5 dropped its `wpm` option for settings. Write
`Settings: map[string]any{"typing": map[string]any{"wpm": 70}}` on the `Humanize` instead. It is the
speed the seed draws around, not the one a keyboard types at, unless `variation` is 0.

| Channel | Routed when it is myuri |
|---|---|
| `Mouse` | `Mouse.Move`, `Mouse.Click`, `Mouse.DblClick`, `Page.MouseClick`, `Page.Click`, `ElementHandle.Click` and `Hover` |
| `Keyboard` | `Keyboard.Type` and `Press`, `Page.Type`, `ElementHandle.Type` |
| `Scroll` | `Mouse.Wheel`, `ElementHandle.ScrollIntoViewIfNeeded`, and the scroll into view before a click, hover or `Type` |

`Keyboard.Type` ignores `WithDelay` and `Keyboard.Press` takes chords such as `Control+a` when
myuri types: the pace is myuri's. goapi has no Locator, so the `ElementHandle` methods are where the
Python and TypeScript launchers humanize Locator's. `Mouse.Wheel` turns at the `(x, y)` it is given:
a myuri mouse is moved there first, a raw one is not; it returns when its last notch has been sent. A click
that misses its element is tried again for 30 s, then returns an error wrapping the reason.
`ScrollTo`, `ScrollBy`, `ScrollToBottom`, `Mouse.Down` and `Up`, `Keyboard.Down` and `Up`, touch and
drag are always goapi's own. One stream, from the seed or a random one per launch, serves every page
of the browser, so two pages never replay the same draws; each page has its own cursor, and runs one
humanized call at a time. A humanized call that fails or is cancelled midway releases the keys and
buttons it pressed.

The port's planners are pinned to myuri 5.1.6 by golden traces recorded from the JS library, and
the whole humanized scenario of `browser/tests/humanize/sequence-default.json` (myuri's own parts,
seed 1234) is pinned against the Python and TypeScript launchers. Their other shared scenario,
`sequence.json`, is not, because it needs caller-replaced parts, `fill`, `position=` and `trial=`,
which goapi does not have.

## Errors

A launch or context failure that Python raises as a named exception matches the same name with `errors.Is`. The error keeps its own message, and matches the exceptions it descends from too, as Python's `except LocaleError` catches `UnknownIPLocation`.

```go
_, err := camoufox.Launch(ctx, camoufox.WithExecutablePath(exe), camoufox.WithOS("beos"))
if errors.Is(err, camoufox.ErrInvalidOS) { /* ... */ }
```

| Go | Python | Returned when |
|---|---|---|
| `ErrInvalidIP` | `InvalidIP` | a string is not an IPv4 or IPv6 address, or the public or proxy exit IP lookup fails, ip-api refusing it included (`proxy.ErrUnknownLocation` matches it) |
| `ErrInvalidProxy` | `InvalidProxy` | a proxy `Server` does not parse |
| `ErrInvalidOS` | `InvalidOS` | `WithOS` names an OS that is not lowercase, or not `windows`, `macos` or `linux` |
| `ErrInvalidAddonPath` | `InvalidAddonPath` (a `FileNotFoundError`) | a `WithAddons` path is not a directory, or has no `manifest.json` |
| `ErrInvalidPropertyType` | `InvalidPropertyType` | a `WithConfig` value is not of the type `properties.json` declares, or a `timezone` is not one ICU loads |
| `ErrNonFirefoxFingerprint` | `NonFirefoxFingerprint` | a `WithFingerprint` is not desktop Firefox's |
| `ErrCamoufoxNotInstalled` | `CamoufoxNotInstalled` | the installed build `Launch` found has no executable |
| `ErrMissingRelease` | `MissingRelease` | no release of the default repository holds a build for this OS and CPU in the supported range |
| `ErrCorruptedDownload` | `CorruptedDownload` | a downloaded build is not the sha256 GitHub publishes for it |
| `ErrUnsupportedOS` | `UnsupportedOS` | the host OS is not Windows, macOS or Linux |
| `ErrUnsupportedArchitecture` | `UnsupportedArchitecture` | no build is published for the host's CPU on its OS |
| `ErrLocale` | `LocaleError` | any of the three below |
| `ErrUnknownIPLocation` | `UnknownIPLocation` (a `LocaleError`) | the GeoIP database has no entry for an IP; `geoip.ErrUnknownLocation` matches it too |
| `ErrInvalidLocale` | `InvalidLocale` (a `LocaleError`) | a locale is invalid, or one has no data to draw from, where `locale=` raises a plain `ValueError` (`ann`, a territory that lists no language); `ErrUnknownTerritory` is one |
| `ErrUnknownTerritory` | `UnknownTerritory` (an `InvalidLocale`) | geoip names a country with no locale data, or none in a language Firefox ships a build for, and the caller set no locale; `WithLocale` names a bare territory that has none |
| `ErrCannotFindXvfb` | `CannotFindXvfb` | `WithManagedDisplay` finds no `Xvfb`, or no `setpriv`, on `PATH` |
| `ErrCannotExecuteXvfb` | `CannotExecuteXvfb` | Xvfb does not start, or does not report a display within 30 s |
| `ErrVirtualDisplayNotSupported` | `VirtualDisplayNotSupported` | `WithManagedDisplay` on a host other than Linux, or a malformed `CAMOUFOX_VIRTUAL_DISPLAY_SIZE` |
| `ErrVirtualDisplayError` | `VirtualDisplayError` | any of the display errors in this table; `ErrGpuDisplayError` and the Xvfb errors match it |
| `ErrGpuDisplayError` | `GpuDisplayError` (a `VirtualDisplayError`) | any of the `WithVirtualGPU` errors below |
| `ErrNoGpuFound` | `NoGpuFound` | the host has no GPU render node with a PCI address (every non-Linux host: `WithVirtualGPU` looks for the GPU first) |
| `ErrGpuNotFound` | `GpuNotFound` | the GPU selector matches no GPU |
| `ErrAmbiguousGpuSelection` | `AmbiguousGpuSelection` | several GPUs exist and none was named, or the selector matches several |
| `ErrCannotFindXorg` | `CannotFindXorg` | `WithVirtualGPU` finds no `Xorg` on `PATH` |
| `ErrCannotExecuteXorg` | `CannotExecuteXorg` | Xorg does not start, exits right after starting, or has no installed config without root |
| `ErrGpuVtTakeover` | `GpuVtTakeover` | Xorg switched the active console VT |
| `ErrGpuSoftwareFallback` | `GpuSoftwareFallback` | the browser never rendered on the GPU |

The rest of Python's exceptions have no goapi counterpart yet. `InvalidPropertyType` has none for `voices`: a
`config.Voice` always holds its five fields, so an incomplete voice is a compile-time impossibility.

## Fetching the browser

A `Launch` with no `WithExecutablePath` and no `CAMOUFOX_EXECUTABLE_PATH` runs a
build from the cache directory the Python and TypeScript launchers use
(`~/Library/Caches/camoufox`, `$XDG_CACHE_HOME/camoufox` or `~/.cache/camoufox`,
`%LOCALAPPDATA%\camoufox\camoufox\Cache`), and downloads one into it when the
cache has none: the release asset for the host from the repository `repos.yml`
names as the default, checked against the sha256 GitHub publishes for it and
unpacked as `browsers/<repo>/<version>-<build>-<sha8>/`. A build the other
launchers installed is used as it is, and one goapi installed is theirs.

- **The pairing.** `pkg/browser/data/browser-pin.json` is the same file as pythonlib's,
  and a copy of goapi whose file names a build runs exactly that build, without recording
  it in config.json. goapi has no
  module release yet (no `goapi/v*` tag; #774), so every copy, `go get` included,
  carries `{}`: it runs the newest installed build, or fetches the newest release in
  the repository's version range.
- **config.json.** The build in use is the one Python's `get_active_path` picks: the
  library pin, unless config.json holds a `channel` or `pinned` choice, then its
  `active_version`, then the newest install. While the pin decides, a launch, `list` and
  `active` name the paired build and no launch or install changes `active_version`, which
  upstream's `camoufox` package, sharing the folder, launches from. Python and goapi read and write the same
  `config.json` and `repo_cache.json`, and `.0.5_FLAG` is there before an install
  or a write puts anything in the cache, instead of Python's `remove_incompatible_data`: a launch never deletes the cache, and of the commands only
  `camoufox remove` with no build does. A launch that finds no
  active build fetches the library pin's build, or the newest in the default repository when
  config.json chose a channel or build or the library has no pin, as Python's `camoufox_path` does.
- **Concurrent launches.** goapi and Python change `config.json` one at a time, under a lock on
  `.config.lock` in the cache, and every launcher replaces the file whole. The wait for the lock
  ends after 10 s, or with the caller's context. TypeScript takes no lock, because Node has none:
  of two changes made at once, one of them by TypeScript, one can still be lost. A `config.json`
  that cannot be read is an error, not an empty one. On a filesystem without file locks a change
  is made without one, with a warning. A cache that cannot be written still launches the install
  its `config.json` names.
- **What it does not do.** It does not check a build's interface or version floor
  (`CONSTRAINTS` in `__version__.py`), which Python refuses to launch below; it records the
  interface the release declares in `version.json`, as Python does, so Python's own check sees
  it. A cache in the flat layout from before 0.5 (a `version.json` at its root) is not read. The
  `python_library` range `repos.yml` keys each browser range by is the library's own version,
  which a Go module has no counterpart for: the newest range is used.
- **No published sha256.** A release asset without a digest installs after a warning on
  stderr, as Python does on stdout. A digest that does not match is
  `ErrCorruptedDownload`, and nothing is installed.
- **Errors.** A host no build is published for is `ErrUnsupportedOS` or
  `ErrUnsupportedArchitecture`; a repository with no matching asset, `ErrMissingRelease`.
  `GITHUB_TOKEN`, when set, authenticates every request of the fetch.

## The camoufox command

`go install github.com/lang315/camoufox/goapi/cmd/camoufox@latest` installs the command
`python -m camoufox` has, over the same cache: what it prints and what it writes into
`config.json` and `repo_cache.json` are held to pythonlib's by vectors
(`testdata/browser-cli-vectors.json`).

| Command | Does |
|---|---|
| `camoufox fetch [version]` | installs the paired, chosen or newest build; `version` is `version-build`, `repo/version-build` or `repo/channel/version-build`, with a leading `v` dropped, and a prerelease asks first |
| `camoufox path` | prints the cache directory |
| `camoufox list [installed\|all] [--path]` | lists installed builds, or every build of every synced repository |
| `camoufox active` | prints the build in use |
| `camoufox set <specifier>` | follows a channel (`lang315/stable`) or pins a build (`lang315/stable/156.0.1-beta.33`); `--release` goes back to the paired build |
| `camoufox remove [specifier] [-y]` | removes one installed build, or with none the whole data directory (the cache, GeoIP database included), after asking |
| `camoufox sync [--spoof-os os] [--spoof-arch arch]` | lists the builds of every repository into `repo_cache.json` |
| `camoufox version` | the packages (this library and Go), the browser in use, the GeoIP database and the storage the cache takes |
| `camoufox gpu-setup [gpu]`, `camoufox gpu-xorg-config [gpu]` | print the root script and the Xorg config `WithVirtualGPU` needs |
| `camoufox mcp [flags]` | serves a browser to an MCP client over stdio ([below](#mcp-server)) |

A question reads a line from standard input as `click.confirm` does, with a default of no: `y` or `yes`
is yes, `n`, `no` or an empty line is no, and anything else prints `Error: invalid input` and asks again.
When the input ends before an answer, `remove` prints `Aborted.` and exits with status 1, and the
prerelease question of `fetch` counts it as no (`Installation cancelled.`, status 1). A failure goes to
standard error with exit status 1.

What differs from Python's command:

- `set` without a specifier fails and names `camoufox list`: there is no interactive menu, and no `remove --select`.
- Not implemented: `server`, `test` and `set --geoip`. `fetch` installs the browser only: the GeoIP database is
  downloaded when a launch first needs it, and goapi embeds the fingerprint model.
- A message that tells the reader to upgrade names `go install github.com/lang315/camoufox/goapi/cmd/camoufox@latest`
  (the command) and `go get -u github.com/lang315/camoufox/goapi` (a library).
- Some output differs in its words. `version` prints a Packages block with `Camoufox (goapi)` and `Go` rows
  where Python prints its Python Packages. `fetch` prints its own progress lines for the download and the
  install, and when the build is already there it has no `Use --replace` hint, because `fetch` has no
  `--replace`. A failed `gpu-setup` or `gpu-xorg-config` prints `Error: ` and goapi's own message, whose wording
  is not Python's.
- Where Python prints a failure and exits 0 (`set` with an unknown specifier, `remove` of a build that is not
  installed), so does this command.

## MCP server

`camoufox mcp` is a [Model Context Protocol](https://modelcontextprotocol.io/specification) server over stdio,
for an agent on the same machine. It is a general browser, with no tool for a particular site. Give the client
the path of the Go binary (`go env GOPATH`, then `bin`): the Python package installs a `camoufox` command of its
own, which has no `mcp`.

```json
{
  "mcpServers": {
    "camoufox": {
      "command": "/home/me/go/bin/camoufox",
      "args": ["mcp", "--profile", "/home/me/camoufox-profile"],
      "env": {}
    }
  }
}
```

On Windows the command is `C:\\Users\\me\\go\\bin\\camoufox.exe`, with backslashes doubled as JSON wants.

| Flag | Does |
|---|---|
| `--executable-path path` | the browser to run; without it `CAMOUFOX_EXECUTABLE_PATH`, else the paired build, downloaded on first use |
| `--os windows\|macos\|linux` | the identity's OS; any without it |
| `--proxy server` | `http://host:port` or `socks5://host:port`. Credentials go in `CAMOUFOX_PROXY_USERNAME` and `CAMOUFOX_PROXY_PASSWORD` (the client's `env`), because other users of a machine can read a command line. A proxy turns geoip on, as `WithProxy` does |
| `--profile dir` | keeps cookies and identity between runs; without it both are thrown away |
| `--xvfb` | Linux: a headful browser on an Xvfb of its own, in place of headless |
| `--cookie-values` | the `cookies` tool returns values as well |

| Tool | Arguments | Does |
|---|---|---|
| `navigate` | `url`, `tab` | loads it, and returns the tab's id, URL and title |
| `snapshot` | `tab` | the tab's id, URL, title, visible text, and the elements a person can act on, each with a `ref` |
| `click` | `ref` | clicks the element |
| `type` | `ref`, `text` | focuses the element and inserts the text at its cursor |
| `scroll` | `dx`, `dy`, `tab` | scrolls the window |
| `screenshot` | `tab` | a PNG of the viewport |
| `evaluate` | `expression`, `tab` | evaluates JavaScript in the isolated world |
| `tabs` | `action` (`list`, `new`, `select`, `close`), `url`, `tab` | lists and manages tabs; popups are listed too |
| `cookies` | | names, domains, paths and flags |
| `wait` | `selector` and `state` (`visible`), or `ms` (at most 30000), `tab` | waits |

The browser starts on the first tool call and lives as long as the process: its tabs and refs carry over from one
call to the next, in both eras of the protocol, although the 2026-07-28 one is itself stateless. It closes when
stdin closes or the process gets an interrupt, `SIGTERM` or `SIGHUP`, whether or not the client still reads
stdout.

**Tabs.** A `tab` argument is a tab's id, from `tabs`, `navigate` or `snapshot`; without it a call takes the
current tab. A client that shares the server between several agents should pass it, because the current tab is
one for the whole process. When the current tab closes by itself, the next call that relies on it fails and
names the tab that is current from then on, so a call meant for one page does not run on another. Tool calls run one at a time, each for at most a
minute, the browser's start excluded. A browser that exits is reported to the next call, and the one after that
starts a new browser. A page's `alert`, `confirm` and `prompt` are dismissed. Only protocol messages go to
stdout; warnings go to stderr.

The protocol revisions served are 2026-07-28, and 2025-11-25, 2025-06-18 and 2024-11-05 through `initialize`.
2025-03-26 is not: it alone requires JSON-RPC batches. A client that asks for it is offered 2025-11-25.

**The profile.** `--profile dir` holds `profile/`, the browser's, and `identity.json` (mode 0600): the fpgen
fingerprint and the seed drawn on the first run. Later runs present the same machine, with the Firefox version of
the browser that then runs. A directory with files and no readable `identity.json` is refused, not given a new
identity, and so is a second process on one directory, or an `--os` other than the identity's. Delete the
directory to start over. The directory holds live cookies; on Windows the file mode restricts nothing, so keep it
where only your account reads. Each run prints the warning a caller's own fingerprint gets.

**Limits.** A page can carry text that tries to steer the agent. So `navigate` and a new tab take `http`, `https`
and `about:blank` only, `cookies` leaves values out, and `evaluate` refuses `mw:`. These reduce the exposure and
do not remove it. An expression runs in the isolated world and does not see the page's variables by default, but
it can deliberately reach the page's world (`window.wrappedJSObject`, or a `script` element it adds), and the
page can notice that. `evaluate` can still read a cookie that is not `HttpOnly`, or a page's storage, and send it
anywhere, and `navigate` reaches `localhost` and the local network. Do not give the server a profile signed in to
anything the agent's task does not need.

- `snapshot` returns at most 200 elements and 20,000 characters of text, with `truncated` set when it cut. It does
  not read frames or shadow roots, and never a password field's value. It writes nothing to the page.
- A tab busy in a script is listed without URL and title. `navigate` may not get it away from that page and
  then times out; close it with `tabs`.
- `type` inserts text and sends no key, so no Enter: submit a form by clicking its button.
- A ref belongs to the tab it was read in: `click` and `type` act there, whichever tab is current. It holds until
  that tab's next snapshot or navigation.

## Licence

Camoufox is MPL-2.0, but `pkg/myuri` is a port of [myuri](https://github.com/JWriter20/Myuri) and
[cursory-js](https://github.com/JWriter20/cursory-js) and stays LGPL-3.0-or-later. goapi links it into every
binary that imports goapi. Under LGPL section 4 you keep its notices, ship the licence texts
([`LICENSE`](pkg/myuri/LICENSE), [`COPYING`](pkg/myuri/COPYING), [`NOTICE`](pkg/myuri/NOTICE)) with your
binary, and let a user relink your program against a modified `pkg/myuri`, which this module's source gives
them. The rest of goapi is unaffected.

## Calling back into Go from the page

`Page.ExposeBinding` installs `window[name]` in the same isolated world as `Evaluate` and
`WatchMutations`, then runs a script there on every document. The script calls
`window[name](payload)` to hand a string to a Go function; JSON-encode anything structured.

```go
cancel, err := p.ExposeBinding(ctx, "report", `
    document.addEventListener("step", function (e) { window.report(String(e.detail)); }, true);
`, func(payload string) { fmt.Println("page said:", payload) })
if err != nil { panic(err) }
defer cancel()
```

`fn` runs on the connection's read loop: it must return promptly and must not call the browser, so hand work to a goroutine (calls arrive in page order).

The binding is not visible to the page: page script and a `mw:` init script read
`typeof window.report` as `"undefined"`. A main-world script reaches it by dispatching
a `CustomEvent` on `document`, as above; that event is visible to the page, so it is a
trace the caller accepts. On a new document the binding and its script run before any
init script, so a `mw:` init script may dispatch at once. On the document current when
`ExposeBinding` is called, earlier events are not delivered. A name is bound once per
page, and `cancel` stops delivery only: Juggler cannot remove `window.report`.

`BrowserContext.ExposeBinding(ctx, name, script, fn)` does the same for every page of a
context: the pages open now, pages `NewPage` opens later and popups, whose first document
runs `script` before `OnPage` reports the page. `fn` is `func(p *Page, payload string)`, so
it can tell a popup from its opener. A name is bound once per context, and a page of the
context cannot bind a name the context holds, nor the context a name an open page holds.

`BrowserContext.SetBypassCSP(ctx, true)` turns off Content-Security-Policy enforcement for
the context's next navigations, so a page served with `connect-src 'none'` can still
reach a local server such as a devtools backend.

## Architecture

```
camoufox.Launch
  └─ build Config from options (pkg/config)
  └─ generate fingerprint (pkg/fingerprint)
  └─ resolve geo (on by default with a proxy): the public IP, through the proxy or directly (pkg/proxy), placed with the MaxMind database (pkg/geoip)
  └─ serialize Config → CAMOU_CONFIG_N env vars
  └─ launch prefs → CAMOU_PREFS_N env vars, applied by camoufox.cfg at startup
  └─ exec(camoufox_bin --juggler-pipe ...) with ExtraFiles for FDs 3,4
  └─ pkg/juggler.Connection(stdoutPipe, stdinPipe)
       └─ Browser.enable → ready
```

## References

Wire protocol traced from:
- `browser/additions/juggler/pipe/nsRemoteDebuggingPipe.cpp` — pipe framing (`\0`-delimited)
- `browser/additions/juggler/protocol/Dispatcher.js` — message envelope
- `browser/additions/juggler/protocol/Protocol.js` — domain method/event schemas
- `browser/additions/juggler/components/Juggler.js` — `--juggler-pipe` flag
- `browser/settings/properties.json` — CAMOU_CONFIG schema
- `python/src/camoufox/utils.py:get_env_vars` — chunking limits
