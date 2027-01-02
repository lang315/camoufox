<div align="center">

# camoufox (Python)

#### The Python launcher for the Camoufox anti-detect browser.

</div>

`camoufox` drives the Camoufox browser through Playwright. On every launch it
draws a complete device identity from [fpgen](https://github.com/scrapfly/fingerprint-generator),
a model of real-world traffic, checks that the parts agree with each other, and
hands it to the browser, which spoofs it in C++. With a proxy it also matches
timezone, locale, geolocation and the WebRTC IP to the proxy's exit IP.

A drawn Linux identity is Ubuntu's Firefox (`X11; Ubuntu; Linux x86_64`), matching its fonts and voices; a user agent from `config`, a preset or a saved fingerprint is kept.

The TypeScript package ([`typescript/`](https://github.com/daijro/camoufox/tree/main/typescript)) is a port of this one
with the same options. Notes for AI coding agents are in
[`AGENTS.md`](https://github.com/daijro/camoufox/blob/main/AGENTS.md#using-camoufox).

## Install

```bash
pip install -U camoufox
camoufox fetch
```

| Requirement | Value |
|---|---|
| Python | 3.11 to 3.14 |
| Playwright | below 1.63 (installed as a dependency) |
| GeoIP database | the [GeoIP All-in-One](https://github.com/daijro/geoip-all-in-one) database, downloaded on first use and refreshed once it is a week old (a failed refresh keeps the local copy, with a warning). The `geoip` extra is an empty alias kept for old install commands. |

`camoufox fetch` installs the browser build this release is paired with, and
fpgen's model, pinned by sha256. Without it, the first launch downloads both.
It reads the build's release with one GitHub API call and exits non-zero
when it installs nothing. On a shared CI runner, set `GITHUB_TOKEN` to raise
GitHub's API rate limit. A download whose connection fails before any answer,
or that the host answers with a 429 or a 5xx, is retried four times over about
75 s before it fails; any other HTTP error fails at once.
Run `fetch` as the user that owns the Python environment if the browser will
run as someone else, for example while building a Docker image.
`camoufox remove` deletes everything that was downloaded.

## Usage

Camoufox returns ordinary Playwright objects, so existing Playwright code works
once the launch is changed.

### Sync and async

```python
from camoufox.sync_api import Camoufox

with Camoufox(headless=True) as browser:
    page = browser.new_page()
    page.goto("https://example.com")
```

```python
import asyncio
from camoufox.async_api import AsyncCamoufox

async def main():
    async with AsyncCamoufox(headless=True) as browser:
        page = await browser.new_page()
        await page.goto("https://example.com")

asyncio.run(main())
```

### Proxy with a matching location

```python
from camoufox.sync_api import Camoufox

with Camoufox(
    proxy={"server": "http://proxy.example.com:8080", "username": "user", "password": "pass"},
) as browser:
    page = browser.new_page()
    page.goto("https://example.com")
```

A launch with a proxy looks up the exit IP through it, then sets timezone,
locale, geolocation and the WebRTC IP from it. A failed lookup fails the
launch. Pass an IP string as `geoip` to skip the lookup, or `geoip=False` to
keep the identity's values, with a `LeakWarning`. A proxy whose server contains
`localhost`, or a config that sets `geolocation:latitude` and
`geolocation:longitude`, is not looked up. Where the lookup runs (`geoip` set, or turned on by a
proxy),
both coordinates replace the looked-up position, and one of the two alone
raises `InvalidPropertyType` before the lookup: set both, or drop it.

Without a proxy, sites can reach this machine over IPv6. IPv6 stays on when the
machine's IPv6 address geolocates where the IPv4 identity does. Otherwise, the
browser behaves as on an IPv4-only network, and a `LeakWarning` says why.

### Persistent profile

```python
from camoufox.sync_api import Camoufox

with Camoufox(persistent_context=True, user_data_dir="profiles/alice") as context:
    page = context.new_page()
    page.goto("https://example.com")
```

With `persistent_context=True` the context manager yields a `BrowserContext`,
not a `Browser`.

### One browser, many identities

`NewContext()` gives each context its own identity (navigator, screen, WebGL,
fonts, voices, timezone, WebRTC IP), applied through
`add_init_script` before any page script runs.

```python
from camoufox.sync_api import Camoufox, NewContext

with Camoufox(headless=True, canvas_noise=True, os="windows") as browser:
    alice = NewContext(browser, os="windows")
    bob = NewContext(
        browser,
        os="macos",
        proxy={"server": "http://proxy.example.com:8080", "username": "user", "password": "pass"},
    )
    alice.new_page().goto("https://example.com")
    bob.new_page().goto("https://example.com")
```

| `NewContext` argument | Effect |
|---|---|
| `preset` | Use this fingerprint preset dict instead of an fpgen draw. |
| `os` | `"windows"`, `"macos"` or `"linux"` for the drawn identity. On a browser without canvas noise, the host's OS, and anything else raises `ValueError`. |
| `ff_version` | Firefox major version claimed in the User-Agent. Defaults to the browser's own. |
| `webrtc_ip` | IPv4 or IPv6 address WebRTC reports. |
| `proxy` | Per-context proxy, in Playwright's format. The context is placed where the proxy exits: `webrtc_ip`, `timezone_id`, `locale` and `geolocation` each default to the exit IP's, looked up through the proxy unless all four are given, and `InvalidIP` is raised if the lookup fails. |
| `geolocation` | `{"latitude": ..., "longitude": ...}`; also grants the `geolocation` permission. |
| anything else | Passed to Playwright's `new_context()`, overriding the generated value. |

`AsyncNewContext()` is the async twin.

Each context answers HEVC (`hvc1`, `hev1`) by its own OS: the host's decoder
for the host's OS, hardware-decoded for another Windows or macOS, unsupported
for another Linux. A launch whose `config` sets a `mediaCapabilities:*` key
keeps that answer in every context. So does a browser reached with `connect`,
or launched with your own `launch(**launch_options())`: its contexts answer as
the launch does. `NewContext()` takes no codec keys: the ones in
`generate_context_fingerprint`'s `config_overrides` are not applied.

Canvas noise belongs to the browser, not the context (see
[The canvas on another OS](#the-canvas-on-another-os)). On a browser without it,
every context claims the host's OS and GPU too, since its canvas renders there.
Contexts with other OSes, like the ones above, need `canvas_noise=True`.

The CPU belongs to the browser too. Every context computes canvas, Web Audio,
Opus, wasm and NaNs as the launch's CPU (its `general.cpu_identity`), so a
context claims that CPU's architecture: its GPU is drawn to fit it, a context
with no `os` gets an OS that CPU runs, and a `preset` claiming the other
architecture raises `ValueError`. A browser with an x86 CPU gives a macOS context
an Intel Mac. fpgen records no ARM GPU for Windows (0 of 11) or Linux (0 of 15),
so a browser launched as an Apple Silicon Mac raises `ValueError` for a Windows
or Linux context, and its contexts with no `os` are Macs. A `canvas_noise=True`
launch without `os` can draw an ARM Mac (10 of 60 on an arm64 Mac host), so
pass `os` at launch to mix OSes.

The cores belong to the browser as well. A page measures them, and every context
runs on the same ones, so a context claims the `navigator.hardwareConcurrency`
its launch reports: pinned, or set in `config`, included. A preset's count is
replaced. A context whose machine does not have that count takes the next lower
one it has: an Apple Silicon Mac claims 20 for 22, an Intel Mac with Intel
graphics 16. An Apple Silicon Mac has no fewer than 8, so it claims 8 below that,
and a launch of one on such a host prints a `LeakWarning` (`cpu={'arch': 'x86'}`
gives an Intel Mac, which exists with 4 and 6). A browser reached with
`connect` (a `launch_server` one included), or launched with your own
`launch(**launch_options())`, keeps the count each context drew.

A context of the launch's own OS claims the launch's font list, because the
browser loads no other family, and on Linux the voices that go with it. A list
you gave the launch in `fonts` is included. That holds for a context from a preset
too. A context of another OS draws its own list: a family the launch left out does
not render there. A browser reached with `connect` or launched with your own
`launch(**launch_options())` keeps each context's draw.

The browser's own OS also decides some things for all its contexts. A browser
launched as Windows on a Linux or macOS host (`os="windows"`, or drawn so)
computes `Math` as the Windows CRT does and uses Windows' keyboard shortcuts
(on a Linux host; on macOS only the editor caret style), middle-click and
scrollbars ([docs/HOST-PARITY.md](../docs/HOST-PARITY.md)).
Those are browser settings, so a macOS context on it has them too, and a
Windows context on a browser launched as another OS has the host's. `NewContext`
does not refuse the mix. Pass `os` at launch for the OS whose behaviour matters,
or use one browser per OS.
A context of another OS on a browser launched as the host's OS draws only the
host's fonts that its list admits
([docs/fonts-gating.md](../docs/fonts-gating.md#a-context-of-another-os-in-a-host-os-launch-320)).

On an arm64 host, a Windows identity claims an Intel or AMD CPU, and a NaN made at run
time reads x86's `0xfff8...` as on Windows Firefox on x64, for most operations (measured
on Apple silicon; Linux arm64 uses the same instruction set but was not measured). This
is narrowed, not closed: `Math.sqrt` of a negative number after the JIT still reads
arm64's `0x7ff8...`, and `Infinity % 2` reads `0xfff8...` unverified against stock
([docs/HOST-PARITY.md](../docs/HOST-PARITY.md), #453).

### The canvas on another OS

A page can draw a canvas or a WebGL scene and read the pixels back. Those pixels
come from the real OS, driver and GPU, whatever the identity claims.

- **On the host's OS**, the launcher starts the browser once, unspoofed and with
  the same display, reads the GPU Firefox reports, and the identity claims it.
  The pixels then agree with the identity. A host that renders in software (no
  working GPU driver, as on most servers) claims its software renderer, such as
  `llvmpipe` on Linux. Firefox reads the name and the pixels from one GL context,
  so a machine with a broken driver reports the software renderer too, and a GPU
  name over software pixels never happens on a real machine. Naming that same
  GPU yourself (`webgl_config`, a preset's GPU, or both `webGl:vendor` and
  `webGl:renderer` in `config`) changes nothing: the launcher reads the host's
  once and claims it. With `canvas_noise` set, or if the read fails (a
  `FallbackWarning`), a named GPU counts as another one.
- **On another OS, or with another GPU** (`webgl_config`, a preset's GPU, or a
  host GPU fpgen never recorded), the pixels would show the real one. Camoufox
  then turns on the canvas protection of `privacy.resistFingerprinting`, and
  only that:
  canvas and WebGL readback return random data, as in LibreWolf, Tor Browser
  and Mullvad Browser. Stock Firefox does not do this, so the launch prints a
  `LeakWarning`; the browser reads as a privacy-hardened Firefox rather than a
  stock one.

`canvas_noise=True` turns the protection on for any OS, `canvas_noise=False`
never.

Where the protection is off, this fork adds seeded canvas noise instead, so two
browsers or two contexts on one host do not render the same canvas: each launch
sends its own `canvas:seed`, and each `NewContext()` its own seed through
`setCanvasSeed`. Where the protection is on, no seed is sent, because the
readback is random already.

WebGPU follows the same rule. `navigator.gpu` exists only where Firefox on the
claimed device has it (Windows and Apple Silicon Macs), and the adapter is the
host's only when the identity claims the host's GPU. Otherwise
`requestAdapter()` returns `null`, as Firefox does for a blocked or software GPU.

### Headless modes

| `headless=` | What runs | Notes |
|---|---|---|
| `False` (default) | A normal window | Needs a display. |
| `True` | Firefox headless | Camoufox patches the headless tells it knows about. Pages are drawn on the host's GPU. On Linux that is the card `gpu=` or `CAMOUFOX_GPU` names, else the only GPU or the one the host booted on where the identity can claim it, with or without a display; see [Headless on a Linux GPU](#headless-on-a-linux-gpu). |
| `"virtual"` | A headed browser on a private Xvfb display | Linux only, needs `Xvfb` and `setpriv` (util-linux). Handled by `Camoufox`, `AsyncCamoufox`, `NewBrowser` and `launch_server`. The display is 1x1 unless `CAMOUFOX_VIRTUAL_DISPLAY_SIZE` (e.g. `1920x1080x24`) says otherwise. Xvfb has no GPU: canvas and WebGL render in software. Where `/tmp/.X11-unix` is not writable (WSLg mounts it read-only), Xvfb listens on its abstract socket only, on a free number from :99 to :199. |
| `"virtual-gpu"` | A headed browser on a private, headless Xorg server bound to one GPU | Linux only, needs Xorg and the card's driver. Canvas and WebGL render on the card. Handled like `"virtual"`. See [The GPU display](#the-gpu-display). It cannot start where `/tmp/.X11-unix` is on a read-only mount (WSLg). |

On a launch with no real desktop (`headless=True`, `"virtual"` or `"virtual-gpu"`), a Linux identity gets Ubuntu GNOME's system colours, drag
threshold and scrollbar-track click, through `ui.*` prefs, and a Windows identity on a Linux host gets Windows'
(Windows 11's or Windows 10's, by its fonts; a Windows host answers its own). A macOS identity gets none. A pref
you set wins. A headful launch keeps the host's theme. The look belongs to the launch, so a context of another
OS on it reads the same colours.

A launch with no real desktop renders at a `devicePixelRatio` of 1, so an identity it draws, and that of each of its
contexts, is a machine recorded at 1: a Mac has a 2560x1440 monitor, say, and never a MacBook's 1512x982. A
`layout.css.devPixelsPerPx` pref or a `window.devicePixelRatio` other than 1 that you
set keeps the draw open to every recorded machine, and so does a `screen` bound that only others fit.

#### Headless on a Linux GPU

`headless=True` names the card's render node to the browser in
`CAMOU_HEADLESS_RENDER_NODE`, and an identity on the host's OS claims the GPU the
browser then draws on.

- **A card you name** with `gpu=` or `CAMOUFOX_GPU`, which take
  the selectors below, is used as it is.
  The launch fails when no card or several match, and when this user cannot open
  the card's render node (`GpuSoftwareFallback`; usually the `render` group is
  missing).
- **With none named** it is the only GPU, else the one the host booted on, and
  only where that costs the launch nothing. No card is named when this user
  cannot open it, or when an identity on the host's OS cannot claim its GPU
  (fpgen never recorded it, your `cpu` or `webgl_config` contradicts it, or it
  gives no hardware WebGL). Headless WebGL is then the display's, or llvmpipe
  without one. Finding out takes a second GPU probe, one more start of the
  browser per process. A card whose probe fails is not tried again in that process.
- **An identity of another OS** claims nothing of the card, so the launch names
  the card without probing it. If its driver does not work headless, set
  `CAMOU_HEADLESS_RENDER_NODE` to an empty value, which restores software.
- **A named card that draws in software**, whoever named it, is a `LeakWarning`
  where the launch probes the GPU.
- **Several GPUs, none the boot card and none named:** the launch names no card
  either, and warns.
- **`CAMOU_HEADLESS_RENDER_NODE` in the browser's environment** wins over
  `CAMOUFOX_GPU` and the automatic choice, unchecked. An empty value is software.
  Beside a `gpu=` that is another card it raises `ValueError`.
- **A GPU that is not on PCI** (a Raspberry Pi's) counts as none.
- **A browser older than v159.0-beta.35-fork.10** ignores the name, and the
  identity claims what that browser draws on.

**What a user will notice:** `CAMOUFOX_GPU`, which only `"virtual-gpu"` read
before, now applies to `headless=True` on Linux too. A value that names no usable
card fails a launch that used to ignore it, whatever OS the identity has
(`os='windows'` too), and also where there is no `/dev/dri`, as in a container
without the device. Unset it there. An
identity on the host's OS now claims the real GPU, so `NewContext` refuses a preset
that names llvmpipe there.

#### The GPU display

```python
from camoufox.sync_api import Camoufox

with Camoufox(headless="virtual-gpu", gpu="0000:01:00.0", os="linux") as browser:
    page = browser.new_page()
```

- **The card is named, never guessed.** `gpu=` (or `CAMOUFOX_GPU`) takes a PCI
  address, which is the stable choice, or an index in PCI address order, a
  render or card node (`renderD128`, `/dev/dri/card1`), `vendor:device` ids
  (`10de:2c02`) or a vendor name (`nvidia`). With several GPUs and no selector
  the launch raises `AmbiguousGpuSelection`; `GpuNotFound` and `NoGpuFound`
  mean what they say. `python -m camoufox gpu-xorg-config` lists the GPUs when
  the choice is ambiguous.
- **Without root, set the machine up once per card.** Xorg then runs through
  the setuid `Xorg.wrap`, which takes a config only from `/etc/X11` and needs
  `allowed_users=anybody` and `needs_root_rights=yes` in
  `/etc/X11/Xwrapper.config`. Stock Debian and Ubuntu ship
  `allowed_users=console`, which refuses a launch from ssh, systemd or a
  container. One command installs Xorg and the wrapper (with `apt-get`;
  elsewhere it says what to install), sets those two lines and installs the
  card's config. It is safe to run again:
  ```bash
  python -m camoufox gpu-setup 0000:01:00.0 | sudo sh
  ```
  A launch that fails for want of any of this ends its error with that
  command. The settings let any local user start a root X server.
  `gpu-xorg-config` prints just the card's config. As root, nothing is
  installed: a temporary config is used instead.
- **It leaves your desktop alone.** The server drives no monitor, shares the
  current VT and exits when the browser closes. If the active VT changes while
  it starts, the launch switches back, stops the server and raises
  `GpuVtTakeover`.
- **The launch checks the browser renders on the card.** A page draws WebGL
  and the launch waits up to 30 s (`CAMOUFOX_GPU_WAIT_S`) for the kernel to
  account GPU work to the browser. If it never does, the browser is closed and
  `GpuSoftwareFallback` is raised; `require_gpu=False` warns instead. There is
  no fallback to Xvfb.
- **The identity claims that card.** On the host's OS the identity claims the
  GPU Firefox reports, read on this display, so it is the card's and not the
  desktop's (see [The canvas on another OS](#the-canvas-on-another-os)).
- The browser gets `DISPLAY` and the X11 backend, and nothing that chooses a
  GL driver. These prefs default on, and `firefox_user_prefs` wins:
  `gfx.webrender.all`, `layers.acceleration.force-enabled`,
  `gfx.x11-egl.enabled`, `gfx.canvas.accelerated` and
  `gfx.canvas.accelerated.force-enabled`.

Every error here is a `VirtualDisplayError`.

### Remote server

Run Camoufox in one process and connect from any language Playwright supports:

```python
from camoufox.server import launch_server

launch_server(headless=True, geoip=True, port=1234, ws_path="camoufox")
```

It prints the websocket endpoint. Connect with
`playwright.firefox.connect("ws://localhost:1234/camoufox")`. A persistent
context cannot be served.

### Your own Playwright instance

`NewBrowser()` launches on a Playwright instance you already have, and
`launch_options()` returns the keyword arguments for
`playwright.firefox.launch()`:

```python
from playwright.sync_api import sync_playwright
from camoufox import NewBrowser, launch_options

with sync_playwright() as playwright:
    browser = NewBrowser(playwright, os="linux", headless=True)
    browser.close()

    browser = playwright.firefox.launch(**launch_options(os="linux", headless=True))
    page = browser.new_context(no_viewport=True).new_page()
    browser.close()
```

Open a bare-launched browser's contexts with `no_viewport=True`. Playwright's
default viewport is 1280x720 whatever window the fingerprint spoofs, so a
spoofed window smaller than that gives a page `innerWidth > outerWidth`, which
no real browser can report (#164).

Prefer `NewBrowser()`: it also defaults new pages to `no_viewport` when the
window size is spoofed, and to the host's own color scheme and motion settings.

## Launch options

`Camoufox`, `AsyncCamoufox`, `NewBrowser`, `AsyncNewBrowser`, `launch_server`
and `launch_options` all take these keyword arguments. Any other keyword is
passed to Playwright's `firefox.launch()` (or `launch_persistent_context()`).

| Option | Type | Default | Effect |
|---|---|---|---|
| `os` | `str` or `list[str]` | fpgen's real-world mix | `"windows"`, `"macos"`, `"linux"`, or a list to pick from. |
| `headless` | `bool`, `"virtual"` or `"virtual-gpu"` | `False` | See [Headless modes](#headless-modes). |
| `gpu` | `str` or `int` | `CAMOUFOX_GPU`, or the only GPU | The card for `headless="virtual-gpu"`, and for `headless=True` on Linux (there, unset, also the one the host booted on). See [The GPU display](#the-gpu-display). Not taken with `from_options`, nor by `launch_options`, which reads `CAMOUFOX_GPU`. |
| `require_gpu` | `bool` | `True` | With `headless="virtual-gpu"`, fail the launch when the browser does not render on the card; `False` warns. Not taken by `launch_options`. |
| `proxy` | `dict` | none | Playwright proxy: `server`, `username`, `password`, `bypass`. A `socks5://` proxy can have a username and password too (RFC 1929), which Playwright alone refuses; the same holds for `NewContext()` and `new_context()`. |
| `geoip` | `bool` or `str` | on with a proxy, else off | `True` finds the public IP (through `proxy` if set); a string uses that IP. Sets timezone, locale, geolocation and the WebRTC IP. The locale's language is drawn from the identity's seed, as its fonts and voices are, so a pinned identity behind one country claims the same language on every launch. A country the language-tags registry has no region for (Kosovo, `XK`) claims its language alone: `locale:language` and `navigator.language`, with no region. The draw keeps only languages Firefox ships a build for, so a country none of whose languages has one raises `UnknownTerritory` (`geoip-locale-draw-keeps-the-languages-firefox-ships`): pass `locale`, leave `geoip` unset and set `geolocation:latitude` and `geolocation:longitude` in `config`, or pass `geoip=False`. A `NewContext` at such an exit takes a `locale`. Without a proxy, also decides whether IPv6 stays on. Unset, it is `True` with a proxy whose server does not contain `localhost`, unless `config` sets `geolocation:latitude` and `geolocation:longitude`. |
| `geoip_db` | `str` | the `camoufox set --geoip` choice | GeoIP database name, e.g. `"GeoIP AIO by daijro"`. |
| `locale` | `str` or `list[str]` | from `geoip`, else the drawn identity's | Locale(s), e.g. `"en-US"` or `["fr-FR", "en-US"]`. The first is used for `Intl`. A bare territory or language draws the rest from the identity's seed. Replaces geoip's language, region and script together. A `config` that sets any `locale:*` key, `navigator.language` or `headers.Accept-Language` gets no language, region or script from `geoip`. A caller's locale of any of those forms (or `locale` itself) skips `geoip`'s locale draw, so a `geoip` launch from a country none of whose languages Firefox ships a build for no longer fails; its timezone, geolocation and WebRTC IP still come from the exit. A bare territory of that kind given as `locale` still raises `UnknownTerritory`. |
| `humanize` | `bool \| dict` | off | Driver-side human input. The browser has none of its own: each Playwright input call is one event. `True` runs `myuri()` on every channel. A dict picks `myuri()`, `myuri(part=fn)` or `raw()` from `camoufox.humanize` per channel (`mouse`, `keyboard`, `scroll`; an omitted one is `myuri()`), plus an integer `seed` in [0, 2\*\*32) for its stream and myuri's `settings` (speeds, mistakes, pauses; [Human input](../README.md#human-input)). |
| `screen` | `camoufox.fingerprints.Screen` | the real display when headed | Bounds the generated screen: `Screen(max_width=1920, max_height=1080)`, honoured on both axes (a drawn screen smaller than 1366x768 is then raised to it; a macOS one below 1280x800 takes 1280x800). When no recorded screen of the OS fits, the whole bound is dropped without a message; a headed launch then still shrinks the screen to its maxima, capping each axis, so a Mac on a 1366x768 display usually claims 1366x768 (1280x768 for a drawn screen 1280 wide), neither of which is a recorded Mac screen. Without `screen`, a portrait or square display bounds only the window: the claimed screen is neither drawn to fit it nor shrunk. On a landscape display a headed launch shrinks the claimed screen only when the result is landscape and at least 1024 wide; otherwise (a ratio of 2 on a 1920x1080 display, say) the screen keeps its size and only the window is fitted, so a page that goes fullscreen measures a display unlike the claimed one. A Linux host's display is measured at the window's scale: your `layout.css.devPixelsPerPx` pref when set, else the identity's `devicePixelRatio` as written to that pref (six significant digits: 5/3 is `1.66667`). Either is taken at the scale Gecko renders it at, 60 app units per CSS pixel divided by the pref and rounded, so `2.66667` counts as 60/22. The pref must be a finite number written as a string: `-1`, `0` and `""` are Firefox's "the system's" and are dropped, so the launch writes the ratio it claims; any other value, a number included, fails the launch. |
| `window` | `(int, int)` | generated | Fixed outer window size. |
| `fonts` | `list[str]` | none | Extra font families, added after the identity's drawn list (a family it holds is not repeated). A launch that passes `fonts` claims the identity's list as well (the drawn one, or `config['fonts']`); pass `custom_fonts_only` to claim only yours. |
| `custom_fonts_only` | `bool` | `False` | Claim `fonts` alone, with no drawn list and no bundled OS fonts. Warns: the font set no longer matches the OS. |
| `addons` | `list[str]` | none | Paths to extracted Firefox addons (folders with a `manifest.json`). |
| `ublock` | `bool` | `False` | Load the uBlock Origin the browser bundles. Off by default: stock Firefox has no ad blocker, and a page can see one. With it, a launch holds every page request until uBlock Origin has its filter lists: about a second with a release's compiled lists, seconds without. |
| `exclude_addons` | `list[DefaultAddons \| str]` | none | Bundled addons `ublock` does not load, e.g. `[DefaultAddons.UBO]` or `["UBO"]`. No effect without `ublock`; accepted for code written when uBlock Origin was on by default. |
| `block_images` | `bool` | `False` | Block image loading. Warns: some WAFs detect it. |
| `block_webrtc` | `bool` | `False` | Disable WebRTC entirely. |
| `block_webgl` | `bool` | `False` | Disable WebGL. Warns: many WAFs check for it. `webgl.disabled: True` in `firefox_user_prefs` does the same for the launch plan (no host GPU probe, no GPU drawn), without the warning; only a real `True` counts. |
| `webgl_config` | `(vendor, renderer)` | drawn | Use one GPU fpgen has recorded for Firefox on `os` (see `camoufox.webgl.firefox_gpus`); any other pair raises `ValueError`. Needs `os`. |
| `cpu` | `{'arch': 'x86' or 'arm', 'manufacturer': str}` | follows the GPU and cores, else x86 drawn | The CPU the identity computes as: canvas, Web Audio, Opus, relaxed-SIMD wasm and NaN signs differ between x86-64 and ARM64, and canvas and Opus between Intel and AMD. A manufacturer alone implies its arch. Per OS: macos x86 `intel`, arm `apple`; windows x86 `intel`/`amd`, arm `qualcomm`; linux x86 `intel`/`amd`, arm `apple`, `qualcomm`, `broadcom`, `nvidia`, `ampere`, `rockchip`, `mediatek`, `amlogic`, `allwinner`. A pair no machine on the OS has, or one the GPU contradicts, raises `ValueError`; without `os`, the OS is drawn among those with a recorded GPU for the CPU. By default an Apple GPU is Apple ARM, an Intel iGPU or Intel Mac Intel, a Radeon iGPU AMD, and 10, 14, 18, 22 or 28 logical cores Intel (a count never makes an ARM `cpu` x86); otherwise x86, 81% Intel. An AMD `cpu` on a host with one of those counts raises `ValueError`: `navigator.hardwareConcurrency` is the host's count unless `pin_cpu_cores` pins the browser (Linux and Windows, off by default; macOS cannot), and a count below the host's is one a page measures, so the launcher never draws it. Pass an Intel `cpu`, or enable `pin_cpu_cores`, which draws a count an AMD CPU reports and pins the browser to it. A launched Apple Silicon Mac claims a count Apple ships: one Apple does not ship becomes the next lower one (18 is 16, 22 is 20), and one below 8 becomes 8. A Mac's pinned draw lands on a count a Mac reports: a 22 drawn, or capped by the host, becomes 20. A count you set stays. A Mac on an x86 CPU, whether `os` names it or it is drawn, gets a screen and core count an Intel Mac has. No Intel Mac has 22 logical cores, so on such a host (22 or 23) an x86 `cpu` draws no Mac, and `os='macos'` alone raises `ValueError`, unless `config` sets `navigator.hardwareConcurrency`; where the host can pin, `pin_cpu_cores` draws a count instead. ARM64 is emulated on an x86-64 host, and Intel or AMD x86-64 on an ARM64 host. An empty `cpu:arch` or `cpu:manufacturer` in `config` (or in `generate_context_fingerprint`'s `config_overrides`) raises `ValueError`: no machine reports one. |
| `canvas_noise` | `bool` | on for another OS or GPU | Random canvas and WebGL readback, as in LibreWolf. Warns. See [The canvas on another OS](#the-canvas-on-another-os). |
| `disable_coop` | `bool` | `False` | Turn off Cross-Origin-Opener-Policy so elements in cross-origin iframes (such as the Turnstile checkbox) can be clicked. Warns. |
| `main_world_eval` | `bool` | `False` | Allow `page.evaluate("mw:...")` and `mw:` init scripts to run in the page's own world. `page.evaluate_handle("mw:...")` returns a node of the page's document (detached or in a closed shadow root too) as a handle in the isolated world, and a primitive as a value; taking the handle runs no page code. Any other object, a symbol, and a node of another document are refused. |
| `allow_addon_new_tab` | `bool` | `False` | Let addons open tabs. |
| `enable_cache` | `bool` | `False` | Keep Firefox's page and request caches. Uses more memory. |
| `pin_cpu_cores` | `bool` | `False` | Linux and Windows: pin the browser to as many cores as `navigator.hardwareConcurrency` claims, so a page timing parallel workers measures the same number. Costs CPU and serializes concurrent launches. A pin the system refuses (a restricted container) is a `LeakWarning`, and the launch goes on unpinned. |
| `fingerprint` | fpgen fingerprint `dict` | drawn | Use this fpgen fingerprint instead of drawing one. Warns. One with no outer window size gets it from the available screen. |
| `fingerprint_preset` | `bool` or `dict` | `None` | Opt into a recorded real-device preset instead of fpgen: `True` picks a random bundled one, a dict uses that one. One with no window size gets it from the available screen. |
| `ff_version` | `int` | the browser's own | Firefox version to claim. Warns: a mismatch with the engine is detectable. |
| `config` | `dict` | none | Raw Camoufox properties ([`properties.json`](https://github.com/daijro/camoufox/blob/main/browser/settings/properties.json)). Overrides the generated identity; manual identity keys warn. A `timezone` here, in a preset or in `config_overrides` that is not an IANA name, spelled exactly (`Europe/Paris`), or a GMT offset (`GMT+5:30`) raises `InvalidPropertyType`. An empty one is refused here too, but in a preset or in `config_overrides` it claims no zone and is ignored. A value you set is always used; one no real machine with the rest of the identity reports prints a `LeakWarning` naming it, which `i_know_what_im_doing` does not silence. So is a user agent you set that names another Firefox version than the browser that runs. The exception is an empty `navigator.userAgent`: here, in `generate_context_fingerprint`'s `config_overrides` or as a preset's own, it raises `ValueError`, because no browser reports one. Playwright's own `user_agent=""` to `NewContext` is not a config key and is not refused. |
| `firefox_user_prefs` | `dict` | none | Extra Firefox prefs. |
| `args` | `list[str]` | none | Extra browser command-line arguments. |
| `env` | `dict` | a copy of the environment | Environment variables for the browser. |
| `executable_path` | `str` or `Path` | the installed build | Use this binary. `CAMOUFOX_EXECUTABLE_PATH` sets it too. Raises with `browser`. |
| `browser` | `str` | the paired build | Launch another installed build: `"official/beta.20"`, `"beta.20"` or `"134.0.2-beta.20"`. Never downloads; warns like `camoufox set`. |
| `virtual_display` | `str` | none | Use an existing X display, e.g. `":99"`. |
| `i_know_what_im_doing` | `bool` | `False` | Silence the leak warnings above. |
| `debug` | `bool` | `False` | Print the config sent to the browser. |

`NewBrowser` and `AsyncNewBrowser` also take `persistent_context` and
`from_options` (a dict from `launch_options()` to use as is).

**Fonts of an identity.** An identity claims one whole font list recorded from a real machine of its OS, and a Linux
identity's voices are the ones of the Ubuntu release that list shows. An identity pinned with an
older version, which put its list together from parts, therefore gets another font list, and on
Linux other voices, than it had there
([`font-lists-are-recorded-whole`](../ci/tribal-rules.yml)).

**Saving a pinned identity.** An identity pinned with `fingerprint`, `fingerprint_preset` or a `config`
naming `navigator.userAgent` draws the same fonts, voices, GPU and media devices on every launch, because
those draws are seeded from a hash of the pinned value (`identity_salt`), and the hash includes how each
number is written: `1920.0` and `1920` are two identities. Store and reload a saved identity with its
number spellings intact. `json.dump` and `json.loads` do. A tool that rewrites `1.0` as `1` changes the
salt, and with it every draw. fpgen fingerprints hold integral floats (`audio.values.*.maxValue`,
`webgl2.params.*`), so this is the common case, not a corner. A bundled preset holds no integral float, so
only a preset dict you saved yourself can carry one.

## CLI

`camoufox <command>`, or `python -m camoufox <command>`.

| Command | Options | What it does |
|---|---|---|
| `fetch [VERSION]` | | Install the paired build (or, after `set`, the latest in the chosen channel), or `VERSION` without making it active. A named or paired build is read from its own release; anything else syncs first. Exits non-zero when nothing is installed. |
| `sync` | `--spoof-os auto\|mac\|win\|lin`, `--spoof-arch auto\|x86_64\|i686\|arm64` | Refresh the list of available builds from every repository. |
| `set [SPECIFIER]` | `--geoip`, `--release` | Pin a build (`official/stable/134.0.2-beta.20`) or follow a channel (`official/stable`). No specifier opens a picker. `--geoip` picks the GeoIP database instead; `--release` goes back to the paired build. |
| `active` | | Print the active build. A build that is chosen but not downloaded is marked `(not fetched)`. |
| `list [installed\|all]` | `--path` | List installed builds, or every available one, as a tree. |
| `remove [VERSION]` | `--select`, `-y/--yes` | Remove one build, pick one interactively, or (with no argument) the whole data directory. |
| `version` | | Package versions (Camoufox, fpgen, Playwright), the active build and whether it is the latest in its channel, the GeoIP database, and storage paths and sizes. |
| `path` | | Print the data directory (`~/.cache/camoufox` on Linux). |
| `test [URL]` | `--executable-path PATH` | Open a headed browser with the Playwright inspector. |
| `server` | | Start a Playwright server with default options and print its websocket endpoint. |
| `gpu-setup [GPU]` | | Print the root script that sets this machine up for `headless="virtual-gpu"` on the card `GPU` names (or `CAMOUFOX_GPU`). Run it with `\| sudo sh`. |
| `gpu-xorg-config [GPU]` | | Print the Xorg config `headless="virtual-gpu"` needs for the card `GPU` names (or `CAMOUFOX_GPU`). |

`set` and `fetch` read builds from these repositories (`repos.yml`):

| Name | Repository |
|---|---|
| lang315 (default) | `lang315/camoufox`, this fork |
| Official | `daijro/camoufox` |
| CoryKing | `coryking/camoufox` |
| JWriter20 | `JWriter20/camoufox` |

https://github.com/user-attachments/assets/992b1830-6b21-4024-9165-728854df1473

### Which browser build is used

Each release of this package is paired with the one browser build it was built
and tested with. `camoufox fetch` installs that build and every launch uses it,
even when other builds are installed and even when the paired build is a
prerelease. A launch with the paired build missing downloads it first, so
upgrading the package never runs a browser it was not tested with. While the
pairing decides, neither a launch nor a `fetch` changes `active_version` in
`config.json`: another `camoufox` package that shares the data directory
launches whatever that names.

`camoufox set` overrides the pairing. The choice is kept, and each launch warns
that the build differs from the paired one. `camoufox set --release` goes back.
The `browser` launch option overrides it for one launch, the same way: the named
build must already be installed, and nothing is downloaded.

The choice is kept in `config.json` in the data directory. Programs that use
Camoufox at the same time change that file one at a time, under a lock on
`.config.lock` beside it, and wait up to 10 seconds for it. A `config.json` that
cannot be read is an error, never "nothing chosen".

Every browser release declares the interface it speaks, and the package refuses
one it cannot drive: `sync` leaves it out, `fetch` refuses it, and a launch
fails, each saying which package upgrade is needed. Once a sync has seen such a
build, every launch warns that the package needs upgrading.

A development checkout (installed from the repository, not from PyPI) is
paired with nothing and follows its channel, `lang315/stable` by default in this
fork (`official/stable` upstream).

The `lang315` repository is this fork's releases alone, with no upstream
fallback. A release need not carry every platform: `fetch` takes the newest one
with a package for yours. When none has one, `fetch` and a launch without
`executable_path` raise `MissingRelease` instead of installing a browser without
the fork's patches. `camoufox set official/stable` follows
upstream's browser. `camoufox fetch` tells two releases apart by the sha256 of
the asset, so a fork release that reuses the version and build of the installed
one still replaces it.

## Development

From the repository root:

```bash
python3 -m venv .venv
.venv/bin/pip install -r ci/requirements.txt -e python
.venv/bin/python python/scripts/pin-fpgen-model.py
.venv/bin/python -m ci.run_pythonlib
```

`ci.run_pythonlib` runs `python/tests/`, the same job CI runs. Which suite covers
which change is in [`AGENTS.md`](https://github.com/daijro/camoufox/blob/main/AGENTS.md#testing).

## Licence

MIT ([`LICENSE`](https://github.com/daijro/camoufox/blob/main/python/LICENSE)). The browser itself is MPL-2.0.
