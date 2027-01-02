<div align="center">

# camoufox (TypeScript)

#### The Node.js launcher for the Camoufox anti-detect browser.

</div>

`camoufox` drives the Camoufox browser through `playwright-core`. On every
launch it draws a complete device identity from
[`fpgen-js`](https://www.npmjs.com/package/fpgen-js), the TypeScript port of
[scrapfly's fpgen](https://github.com/scrapfly/fingerprint-generator), checks that the
parts agree with each other, and hands it to the browser, which spoofs it in
C++. With a proxy it also matches timezone, locale, geolocation and the
WebRTC IP to the proxy's exit IP.

A drawn Linux identity is Ubuntu's Firefox (`X11; Ubuntu; Linux x86_64`), matching its fonts and voices; a user agent from `config`, a preset or a saved fingerprint is kept.

It is a port of the Python package ([`python/`](https://github.com/daijro/camoufox/tree/main/python)) and does not call
Python. Both launchers read the same `properties.json`, write the same
`CAMOU_CONFIG`, share one browser install directory, and draw the same
identities: a pinned identity looks the same from either language. Notes for
AI coding agents are in [`AGENTS.md`](https://github.com/daijro/camoufox/blob/main/AGENTS.md#using-camoufox).

## Install

```bash
npm install camoufox playwright-core
npx camoufox fetch
```

| Requirement | Value |
|---|---|
| Node.js | 22.15 or newer |
| `playwright-core` | peer dependency, below 1.63 |
| GeoIP | built in; the [GeoIP All-in-One](https://github.com/daijro/geoip-all-in-one) database downloads on first use and is refreshed once it is a week old (a failed refresh keeps the local copy, with a warning) |

`camoufox fetch` installs the browser build this release is paired with.
Without it, the first launch downloads it.
It reads the build's release with one GitHub API call and exits non-zero
when it installs nothing. On a shared CI runner, set `GITHUB_TOKEN` to raise
GitHub's API rate limit. A download whose connection fails before any answer,
or that the host answers with a 429 or a 5xx, is retried four times over about
75 s before it fails; any other HTTP error fails at once.

## Usage

`Camoufox()` returns a Playwright `Browser` (or a `BrowserContext` for a
persistent profile), so existing Playwright code works once the launch is
changed.

```javascript
import { Camoufox } from "camoufox";

const browser = await Camoufox({ headless: true });
const page = await browser.newPage();
await page.goto("https://example.com");
await browser.close();
```

Playwright-Python has a sync and an async API, so the Python package has both.
`playwright-core` has one, so here every function returns a promise.
`AsyncCamoufox`, `AsyncNewBrowser` and `AsyncNewContext` are aliases kept for
parity with Python.

### Proxy with a matching location

```javascript
import { Camoufox } from "camoufox";

const browser = await Camoufox({
    proxy: { server: "http://proxy.example.com:8080", username: "user", password: "pass" },
});
```

A launch with a proxy looks up the exit IP through it, then sets timezone,
locale, geolocation and the WebRTC IP from it. A failed lookup fails the
launch. Pass an IP string as `geoip` to skip the lookup, or `geoip: false` to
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

```javascript
import { Camoufox } from "camoufox";

const context = await Camoufox({ persistent_context: true, user_data_dir: "./profiles/alice" });
const page = await context.newPage();
await page.goto("https://example.com");
await context.close();
```

### One browser, many identities

`NewContext()` gives each context its own identity (navigator, screen, WebGL,
fonts, voices, timezone, WebRTC IP), applied through
`addInitScript` before any page script runs.

```javascript
import { Camoufox, NewContext } from "camoufox";

const browser = await Camoufox({ headless: true, canvas_noise: true, os: "windows" });
const alice = await NewContext(browser, { os: "windows" });
const bob = await NewContext(browser, {
    os: "macos",
    proxy: { server: "http://proxy.example.com:8080", username: "user", password: "pass" },
});
await (await alice.newPage()).goto("https://example.com");
await (await bob.newPage()).goto("https://example.com");
await browser.close();
```

| `NewContext` option | Effect |
|---|---|
| `preset` | Use this fingerprint preset object instead of an fpgen draw. |
| `os` | `"windows"`, `"macos"` or `"linux"` for the drawn identity. On a browser without canvas noise, the host's OS, and anything else throws `ValueError`. |
| `ff_version` | Firefox major version claimed in the User-Agent. Defaults to the browser's own. |
| `webrtc_ip` | IPv4 or IPv6 address WebRTC reports. |
| `proxy` | Per-context proxy, in Playwright's format. The context is placed where the proxy exits: `webrtc_ip`, `timezoneId`, `locale` and `geolocation` each default to the exit IP's, looked up through the proxy unless all four are given, and `InvalidIP` is thrown if the lookup fails. |
| `geolocation` | `{ latitude, longitude }`; also grants the `geolocation` permission. |
| anything else | Passed to Playwright's `browser.newContext()` (camelCase, e.g. `timezoneId`), overriding the generated value. |

Each context answers HEVC (`hvc1`, `hev1`) by its own OS: the host's decoder
for the host's OS, hardware-decoded for another Windows or macOS, unsupported
for another Linux. A launch whose `config` sets a `mediaCapabilities:*` key
keeps that answer in every context. So does a browser reached with `connect`,
or launched with your own `launch(await launchOptions())`: its contexts answer
as the launch does. `NewContext()` takes no codec keys: the ones in
`generateContextFingerprint`'s `config_overrides` are not applied.

Canvas noise belongs to the browser, not the context (see
[The canvas on another OS](#the-canvas-on-another-os)). On a browser without it,
every context claims the host's OS and GPU too, since its canvas renders there.
Contexts with other OSes, like the ones above, need `canvas_noise: true`.

The CPU belongs to the browser too. Every context computes canvas, Web Audio,
Opus, wasm and NaNs as the launch's CPU (its `general.cpu_identity`), so a
context claims that CPU's architecture: its GPU is drawn to fit it, a context
with no `os` gets an OS that CPU runs, and a `preset` claiming the other
architecture throws `ValueError`. A browser with an x86 CPU gives a macOS context
an Intel Mac. fpgen records no ARM GPU for Windows (0 of 11) or Linux (0 of 15),
so a browser launched as an Apple Silicon Mac throws `ValueError` for a Windows
or Linux context, and its contexts with no `os` are Macs. A `canvas_noise: true`
launch without `os` can draw an ARM Mac (10 of 60 on an arm64 Mac host), so
pass `os` at launch to mix OSes.

The cores belong to the browser as well. A page measures them, and every context
runs on the same ones, so a context claims the `navigator.hardwareConcurrency`
its launch reports: pinned, or set in `config`, included. A preset's count is
replaced. A context whose machine does not have that count takes the next lower
one it has: an Apple Silicon Mac claims 20 for 22, an Intel Mac with Intel
graphics 16. An Apple Silicon Mac has no fewer than 8, so it claims 8 below that,
and a launch of one on such a host prints a `LeakWarning` (`cpu: { arch: "x86" }`
gives an Intel Mac, which exists with 4 and 6). A browser reached with
`connect` (a `launchServer` one included), or launched with your own
`firefox.launch`, keeps the count each context drew.

A context of the launch's own OS claims the launch's font list, because the
browser loads no other family, and on Linux the voices that go with it. A list
you gave the launch in `fonts` is included. That holds for a context from a preset
too. A context of another OS draws its own list: a family the launch left out does
not render there. A browser reached with `connect` or launched with your own
`firefox.launch` keeps each context's draw.

The browser's own OS also decides some things for all its contexts. A browser
launched as Windows on a Linux or macOS host (`os: "windows"`, or drawn so)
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
  and Mullvad Browser. Stock Firefox does not do this, so the launch emits a
  `LeakWarning`; the browser reads as a privacy-hardened Firefox rather than a
  stock one.

`canvas_noise: true` turns the protection on for any OS, `canvas_noise: false`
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

| `headless:` | What runs | Notes |
|---|---|---|
| `false` (default) | A normal window | Needs a display. |
| `true` | Firefox headless | Camoufox patches the headless tells it knows about. Pages are drawn on the host's GPU. On Linux that is the card `gpu` or `CAMOUFOX_GPU` names, else the only GPU or the one the host booted on where the identity can claim it, with or without a display; see [Headless on a Linux GPU](#headless-on-a-linux-gpu). |
| `"virtual"` | A headed browser on a private Xvfb display | Linux only, needs `Xvfb` and `setpriv` (util-linux). Handled by `Camoufox()`, `NewBrowser()` and `launchServer()`. The display is 1x1 unless `CAMOUFOX_VIRTUAL_DISPLAY_SIZE` (e.g. `1920x1080x24`) says otherwise. Xvfb has no GPU: canvas and WebGL render in software. Where `/tmp/.X11-unix` is not writable (WSLg mounts it read-only), Xvfb listens on its abstract socket only, on a free number from :99 to :199. |
| `"virtual-gpu"` | A headed browser on a private, headless Xorg server bound to one GPU | Linux only, needs Xorg and the card's driver. Canvas and WebGL render on the card. Handled like `"virtual"`. It cannot start where `/tmp/.X11-unix` is on a read-only mount (WSLg). |

A launch with no real desktop renders at a `devicePixelRatio` of 1, so an identity it draws, and that of each of its
contexts, is a machine recorded at 1: a Mac has a 2560x1440 monitor, say, and never a MacBook's 1512x982. A
`layout.css.devPixelsPerPx` pref or a `window.devicePixelRatio` other than 1 that you
set keeps the draw open to every recorded machine, and so does a `screen` bound that only others fit.

```javascript
import { Camoufox } from "camoufox";

const browser = await Camoufox({ headless: "virtual-gpu", gpu: "0000:01:00.0", os: "linux" });
```

The card is named by `gpu` or `CAMOUFOX_GPU`, never guessed. Without root,
set the machine up once per card. This installs Xorg and its setuid wrapper,
lets the wrapper start Xorg for any user and installs the card's config. A
launch that fails for want of it ends its error with this command:

```bash
npx camoufox gpu-setup 0000:01:00.0 | sudo sh
```

The launch checks that the browser renders on the card, and the identity claims
that card. The Python README explains the selectors, the checks and the
errors: [The GPU display](https://github.com/daijro/camoufox/blob/main/python/README.md#the-gpu-display).

On a launch with no real desktop (`headless: true`, `"virtual"` or `"virtual-gpu"`), a Linux identity gets Ubuntu GNOME's system colours, drag
threshold and scrollbar-track click, through `ui.*` prefs, and a Windows identity on a Linux host gets Windows'
(Windows 11's or Windows 10's, by its fonts; a Windows host answers its own). A macOS identity gets none. A pref
you set wins. A headful launch keeps the host's theme. The look belongs to the launch, so a context of another
OS on it reads the same colours.

#### Headless on a Linux GPU

`headless: true` names the card's render node to the browser in
`CAMOU_HEADLESS_RENDER_NODE`, and an identity on the host's OS claims the GPU the
browser then draws on.

- **A card you name** with `gpu` or `CAMOUFOX_GPU`, which take
  the selectors the [Python README](https://github.com/daijro/camoufox/blob/main/python/README.md#the-gpu-display) lists, is used as it is.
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
  Beside a `gpu` that is another card it raises `ValueError`.
- **A GPU that is not on PCI** (a Raspberry Pi's) counts as none.
- **A browser older than v159.0-beta.35-fork.10** ignores the name, and the
  identity claims what that browser draws on.

**What a user will notice:** `CAMOUFOX_GPU`, which only `"virtual-gpu"` read
before, now applies to `headless: true` on Linux too. A value that names no usable
card fails a launch that used to ignore it, whatever OS the identity has
(`os: "windows"` too), and also where there is no `/dev/dri`, as in a container
without the device. Unset it there. An
identity on the host's OS now claims the real GPU, so `NewContext` refuses a preset
that names llvmpipe there.

### Remote server

```javascript
import { launchServer } from "camoufox";

const server = await launchServer({ headless: true, port: 1234, ws_path: "camoufox" });
console.log(server.wsEndpoint());
```

Connect from any Playwright client with `firefox.connect(endpoint)`. A
persistent context cannot be served.

### Your own Playwright instance

`NewBrowser()` launches on a `BrowserType` you pass, and `launchOptions()`
returns the options for `firefox.launch()`:

```javascript
import { firefox } from "playwright-core";
import { NewBrowser, launchOptions } from "camoufox";

const browser = await NewBrowser(firefox, { os: "linux", headless: true });
await browser.close();

const plain = await firefox.launch(await launchOptions({ os: "linux", headless: true }));
await plain.close();
```

Prefer `NewBrowser()`: it also defaults new pages to no viewport when the
window size is spoofed, and to the host's own color scheme and motion settings.
`launchOptions()` returns Playwright's camelCase keys (`executablePath`,
`firefoxUserPrefs`). It, and so `Camoufox()`, `NewBrowser()` and `launchServer()`,
throws on a camelCase key of the same name in its options: pass `executable_path`
or `firefox_user_prefs`. It does not handle `headless: "virtual"` or
`"virtual-gpu"`.

### Human input

The browser does not humanize input: each Playwright call reaches the page as one native-looking event ([docs/humanize.md](../docs/humanize.md)). Humanization belongs to the driver. The `humanize` option picks an engine per channel, run in your own process:

```ts
import { Camoufox, myuri, raw } from "camoufox";

// `humanize: true` is myuri() on every channel
const browser = await Camoufox({
	humanize: {
		scroll: raw(),
		seed: 1234,
		settings: { mouse: { speedFactor: 2 }, typing: { wpm: 90 } },
	},
});
await browser.close();
```

- `myuri()` is [myuri](https://github.com/JWriter20/Myuri)'s smart actions, fitted to recordings of people on each OS and drawn for the launch identity's OS: the path, the press, the typing and the wheel turns, and the decisions around a click (scroll the element into view, choose the point, check that the press lands, try again when it does not). The package depends on it (`@jwriter20/myuri`), pinned to the release it was tested with.
- `cursory()` is another name for `myuri()`: myuri runs cursory's paths.
- `raw()` is Playwright as it is.
- A channel an object leaves out is `myuri()`. `humanize: null` or `false`, the default, is `raw()` everywhere.
- `settings` are [myuri's settings](https://github.com/JWriter20/Myuri#settings): mouse, scroll and typing speed, overshoot, typing mistakes and pauses. Pass any subset; the rest keep myuri's defaults, and an unknown key or a value of the wrong type throws before launch. The `seed` draws one person around them, each speed within ±`variation` (0.2) of the value set; `{ variation: 0 }` plays them exactly.

### Replacing a part

Each piece of myuri is a part you can replace with a function of yours, in your own process. The rest stay myuri's, so a scroll of your own still serves myuri's clicks, and your move still ends where myuri presses.

```ts
import { setTimeout as sleep } from "node:timers/promises";
import { Camoufox, myuri } from "camoufox";

const browser = await Camoufox({
	humanize: {
		// a pause to look, then myuri's path
		mouse: myuri({
			move: async (page, x, y, { default: path, rng }) => {
				await sleep(100 + 200 * rng());
				await path();
			},
		}),
		// Playwright's own scroll; `default()` would be myuri's wheel turns
		scroll: myuri({
			intoView: (page, locator) => locator.scrollIntoViewIfNeeded(),
		}),
		settings: { typing: { wpm: 70 } },
		seed: 1234,
	},
});
const page = await browser.newPage();
await page.setContent('<button id="submit" style="margin-top:3000px">Send</button>');
await page.locator("#submit").click();
await browser.close();
```

| Channel | Part | Called as | myuri's part |
|---|---|---|---|
| `mouse` | `move` | `fn(page, x, y, ctx)` | a path from the cursor to (x, y) |
| | `press` | `fn(page, button, clickCount, ctx)` | the dwell, then each press and its hold |
| | `point` | `fn(page, box, attempt, ctx)`, returns `[x, y]` | where in the element's visible box to aim; `attempt` counts the misses |
| | `reaches` | `fn(page, locator, x, y, pressing, ctx)`, returns `null` or why it misses | whether a press at (x, y) lands on the element: not covered, enabled |
| `scroll` | `intoView` | `fn(page, locator, ctx)` | wheel turns until the element is in view, waiting for each scroll to land |
| | `wheel` | `fn(page, dx, dy, ctx)` | one scroll split into wheel notches |
| `keyboard` | `type` | `fn(page, text, ctx)` | keys at a person's rhythm, with the mistakes they make |
| | `key` | `fn(page, key, ctx)` | one key or chord (`"Enter"`, `"Control+a"`) |

`ctx` is `{ default, rng, play }`:

- `default(...args)` runs myuri's part, with the same arguments when given none. A part that only adjusts myuri wraps it.
- `rng()` returns a float in [0, 1) from the humanize seed's stream: one stream per browser, number for number what the Python launcher draws for that seed.
- `play(steps)` dispatches steps at their times, in ms from the start of the call: `["move", x, y, t]`, `["down" | "up", button, t]`, `["wheel", dx, dy, t]` (one wheel event each), `["key", key, "down" | "up", t]`, `["text", text, t]`. A slow round trip delays one step and never adds up. Bad steps reject before anything is sent.
- Playwright calls inside a part are Playwright's own: `page.mouse.move` in a move part moves the mouse once. A part that throws rejects the call.

What each channel drives:

| Channel | For |
|---|---|
| `mouse` | `Mouse.move`/`click`/`dblclick`; `click`, `dblclick`, `hover`, `check` and `uncheck` on a `Page`, `Frame` or `Locator`, and the click that focuses a field before `fill` |
| `keyboard` | `Keyboard.type`/`press`; `fill`, `type`, `press` on a `Page`, `Frame` or `Locator`, and `Locator.pressSequentially` |
| `scroll` | `Mouse.wheel`, `Locator.scrollIntoViewIfNeeded`, and bringing an element into view before a pointer action, fill or typing |

- A click that never reaches its element rejects with Playwright's `TimeoutError` at the call's timeout, naming what covers the point. `trial: true` goes to Playwright alone, and `force: true` skips the reach check.
- `ElementHandle` methods, `tap`, `dragAndDrop` and `dragTo` are Playwright's own.
- The wrappers belong to the browser `Camoufox()` launched. For a browser from `connect()`, launch it without humanize and call `attach(browser, humanize, os)` with its identity's OS. Over a network each event is a round trip, so the launcher warns. `launchServer()` refuses any engine but `raw()`.

## Launch options

`Camoufox()`, `NewBrowser()`, `launchServer()` and `launchOptions()` take one
options object. Camoufox's own options keep the Python package's snake_case
names. Any other key is passed to Playwright's `firefox.launch()` (or
`launchPersistentContext()`), in Playwright's camelCase.

| Option | Type | Default | Effect |
|---|---|---|---|
| `os` | `string \| string[]` | fpgen's real-world mix | `"windows"`, `"macos"`, `"linux"`, or a list to pick from. |
| `headless` | `boolean \| "virtual" \| "virtual-gpu"` | `false` | See [Headless modes](#headless-modes). |
| `gpu` | `string \| number` | `CAMOUFOX_GPU`, or the only GPU | The card for `headless: "virtual-gpu"`, and for `headless: true` on Linux (there, unset, also the one the host booted on). Not taken with `from_options`, nor by `launchOptions()`, which reads `CAMOUFOX_GPU`. |
| `require_gpu` | `boolean` | `true` | With `headless: "virtual-gpu"`, fail the launch when the browser does not render on the card; `false` warns. Not taken by `launchOptions()`. |
| `proxy` | `{ server, username?, password?, bypass? }` | none | Playwright proxy. A `socks5://` proxy can have a username and password too (RFC 1929), which Playwright alone refuses; the same holds for `NewContext()` and `newContext()`. |
| `geoip` | `boolean \| string` | on with a proxy, else off | `true` finds the public IP (through `proxy` if set); a string uses that IP. Sets timezone, locale, geolocation and the WebRTC IP. The locale's language is drawn from the identity's seed, as its fonts and voices are, so a pinned identity behind one country claims the same language on every launch. A country the language-tags registry has no region for (Kosovo, `XK`) claims its language alone: `locale:language` and `navigator.language`, with no region. The draw keeps only languages Firefox ships a build for, so a country none of whose languages has one raises `UnknownTerritory` (`geoip-locale-draw-keeps-the-languages-firefox-ships`): pass `locale`, leave `geoip` unset and set `geolocation:latitude` and `geolocation:longitude` in `config`, or pass `geoip: false`. A `NewContext` at such an exit takes a `locale`. Without a proxy, also decides whether IPv6 stays on. Unset, it is `true` with a proxy whose server does not contain `localhost`, unless `config` sets `geolocation:latitude` and `geolocation:longitude`. |
| `geoip_db` | `string` | the `camoufox set --geoip` choice | GeoIP database name, e.g. `"GeoIP AIO by daijro"`. |
| `locale` | `string \| string[]` | from `geoip`, else the drawn identity's | Locale(s), e.g. `"en-US"`. The first is used for `Intl`. A bare territory or language draws the rest from the identity's seed. Replaces geoip's language, region and script together. A `config` that sets any `locale:*` key, `navigator.language` or `headers.Accept-Language` gets no language, region or script from `geoip`. A caller's locale of any of those forms (or `locale` itself) skips `geoip`'s locale draw, so a `geoip` launch from a country none of whose languages Firefox ships a build for no longer fails; its timezone, geolocation and WebRTC IP still come from the exit. A bare territory of that kind given as `locale` still raises `UnknownTerritory`. |
| `humanize` | `boolean \| object` | every channel raw | Driver-side input. `true` is [`myuri()`](#human-input) on every channel; an object picks per channel (`mouse`, `keyboard`, `scroll`) `myuri()`, `myuri({ part: fn })` or `raw()`, an omitted channel being `myuri()`, plus an integer `seed` in [0, 2\*\*32) and myuri's `settings`. The browser never humanizes input; a number is refused. |
| `screen` | `Screen \| { max_width?, max_height?, min_width?, min_height? }` | the real display when headed | Bounds the generated screen, honoured on both axes (a drawn screen smaller than 1366x768 is then raised to it; a macOS one below 1280x800 takes 1280x800). When no recorded screen of the OS fits, the whole bound is dropped without a message; a headed launch then still shrinks the screen to its maxima, capping each axis, so a Mac on a 1366x768 display usually claims 1366x768 (1280x768 for a drawn screen 1280 wide), neither of which is a recorded Mac screen. Without `screen`, a portrait or square display bounds only the window: the claimed screen is neither drawn to fit it nor shrunk. On a landscape display a headed launch shrinks the claimed screen only when the result is landscape and at least 1024 wide; otherwise (a ratio of 2 on a 1920x1080 display, say) the screen keeps its size and only the window is fitted, so a page that goes fullscreen measures a display unlike the claimed one. A Linux host's display is measured at the window's scale: your `layout.css.devPixelsPerPx` pref when set, else the identity's `devicePixelRatio` as written to that pref (six significant digits: 5/3 is `1.66667`). Either is taken at the scale Gecko renders it at, 60 app units per CSS pixel divided by the pref and rounded, so `2.66667` counts as 60/22. The pref must be a finite number written as a string: `-1`, `0` and `""` are Firefox's "the system's" and are dropped, so the launch writes the ratio it claims; any other value, a number included, fails the launch. |
| `window` | `[number, number]` | generated | Fixed outer window size. |
| `fonts` | `string[]` | none | Extra font families, added after the identity's drawn list (a family it holds is not repeated). A launch that passes `fonts` claims the identity's list as well (the drawn one, or `config.fonts`); pass `custom_fonts_only` to claim only yours. |
| `custom_fonts_only` | `boolean` | `false` | Claim `fonts` alone, with no drawn list and no bundled OS fonts. Warns: the font set no longer matches the OS. |
| `addons` | `string[]` | none | Paths to extracted Firefox addons (folders with a `manifest.json`). |
| `ublock` | `boolean` | `false` | Load the uBlock Origin the browser bundles. Off by default: stock Firefox has no ad blocker, and a page can see one. With it, a launch holds every page request until uBlock Origin has its filter lists: about a second with a release's compiled lists, seconds without. |
| `exclude_addons` | `("UBO")[]` | none | Bundled addons `ublock` does not load, e.g. `["UBO"]`. No effect without `ublock`; accepted for code written when uBlock Origin was on by default. |
| `block_images` | `boolean` | `false` | Block image loading. Warns: some WAFs detect it. |
| `block_webrtc` | `boolean` | `false` | Disable WebRTC entirely. |
| `block_webgl` | `boolean` | `false` | Disable WebGL. Warns: many WAFs check for it. `"webgl.disabled": true` in `firefox_user_prefs` does the same for the launch plan (no host GPU probe, no GPU drawn), without the warning; only a real `true` counts. |
| `webgl_config` | `[vendor, renderer]` | drawn | Use one GPU fpgen has recorded for Firefox on `os`; any other pair throws. Needs `os`. |
| `cpu` | `{ arch?: "x86" \| "arm", manufacturer?: string }` | follows the GPU and cores, else x86 drawn | The CPU the identity computes as: canvas, Web Audio, Opus, relaxed-SIMD wasm and NaN signs differ between x86-64 and ARM64, and canvas and Opus between Intel and AMD. A manufacturer alone implies its arch. Per OS: macos x86 `intel`, arm `apple`; windows x86 `intel`/`amd`, arm `qualcomm`; linux x86 `intel`/`amd`, arm `apple`, `qualcomm`, `broadcom`, `nvidia`, `ampere`, `rockchip`, `mediatek`, `amlogic`, `allwinner`. A pair no machine on the OS has, or one the GPU contradicts, throws `ValueError`; without `os`, the OS is drawn among those with a recorded GPU for the CPU. By default an Apple GPU is Apple ARM, an Intel iGPU or Intel Mac Intel, a Radeon iGPU AMD, and 10, 14, 18, 22 or 28 logical cores Intel (a count never makes an ARM `cpu` x86); otherwise x86, 81% Intel. An AMD `cpu` on a host with one of those counts raises `ValueError`: `navigator.hardwareConcurrency` is the host's count unless `pin_cpu_cores` pins the browser (Linux and Windows, off by default; macOS cannot), and a count below the host's is one a page measures, so the launcher never draws it. Pass an Intel `cpu`, or enable `pin_cpu_cores`, which draws a count an AMD CPU reports and pins the browser to it. A launched Apple Silicon Mac claims a count Apple ships: one Apple does not ship becomes the next lower one (18 is 16, 22 is 20), and one below 8 becomes 8. A Mac's pinned draw lands on a count a Mac reports: a 22 drawn, or capped by the host, becomes 20. A count you set stays. A Mac on an x86 CPU, whether `os` names it or it is drawn, gets a screen and core count an Intel Mac has. No Intel Mac has 22 logical cores, so on such a host (22 or 23) an x86 `cpu` draws no Mac, and `os: "macos"` alone throws `ValueError`, unless `config` sets `navigator.hardwareConcurrency`; where the host can pin, `pin_cpu_cores` draws a count instead. ARM64 is emulated on an x86-64 host, and Intel or AMD x86-64 on an ARM64 host. An empty `cpu:arch` or `cpu:manufacturer` in `config` (or in `generateContextFingerprint`'s `config_overrides`) throws `ValueError`: no machine reports one. |
| `canvas_noise` | `boolean` | on for another OS or GPU | Random canvas and WebGL readback, as in LibreWolf. Warns. See [The canvas on another OS](#the-canvas-on-another-os). |
| `disable_coop` | `boolean` | `false` | Turn off Cross-Origin-Opener-Policy so elements in cross-origin iframes (such as the Turnstile checkbox) can be clicked. Warns. |
| `main_world_eval` | `boolean` | `false` | Allow `page.evaluate("mw:...")` and `mw:` init scripts to run in the page's own world. `page.evaluateHandle("mw:...")` returns a node of the page's document (detached or in a closed shadow root too) as a handle in the isolated world, and a primitive as a value; taking the handle runs no page code. Any other object, a symbol, and a node of another document are refused. |
| `allow_addon_new_tab` | `boolean` | `false` | Let addons open tabs. |
| `enable_cache` | `boolean` | `false` | Keep Firefox's page and request caches. Uses more memory. |
| `pin_cpu_cores` | `boolean` | `false` | Linux and Windows: pin the browser to as many cores as `navigator.hardwareConcurrency` claims. Costs CPU and serializes concurrent launches. A pin the system refuses (a restricted container) is a `LeakWarning`, and the launch goes on unpinned. |
| `fingerprint` | fpgen fingerprint object | drawn | Use this fpgen fingerprint instead of drawing one. Warns. One with no outer window size gets it from the available screen. |
| `fingerprint_preset` | `boolean \| object` | `undefined` | Opt into a recorded real-device preset instead of fpgen: `true` picks a random bundled one, an object uses that one. One with no window size gets it from the available screen. |
| `ff_version` | `number` | the browser's own | Firefox version to claim. Warns: a mismatch with the engine is detectable. |
| `config` | `object` | none | Raw Camoufox properties ([`properties.json`](https://github.com/daijro/camoufox/blob/main/browser/settings/properties.json)). Overrides the generated identity; manual identity keys warn. A `timezone` here, in a preset or in `config_overrides` that is not an IANA name, spelled exactly (`Europe/Paris`), or a GMT offset (`GMT+5:30`) throws `InvalidPropertyType`. An empty one is refused here too, but in a preset or in `config_overrides` it claims no zone and is ignored. A value you set is always used; one no real machine with the rest of the identity reports prints a `LeakWarning` naming it, which `i_know_what_im_doing` does not silence. So is a user agent you set that names another Firefox version than the browser that runs. The exception is an empty `navigator.userAgent`: here, in `generateContextFingerprint`'s `config_overrides` or as a preset's own, it throws `ValueError`, because no browser reports one. Playwright's own `userAgent: ""` to `NewContext` is not a config key and is not refused. |
| `firefox_user_prefs` | `object` | none | Extra Firefox prefs. |
| `args` | `string[]` | none | Extra browser command-line arguments. |
| `env` | `object` | a copy of `process.env` | Environment variables for the browser. |
| `executable_path` | `string` | the installed build | Use this binary. `CAMOUFOX_EXECUTABLE_PATH` sets it too. Raises with `browser`. |
| `browser` | `string` | the paired build | Launch another installed build: `"official/beta.20"`, `"beta.20"` or `"134.0.2-beta.20"`. Never downloads; warns like `camoufox set`. |
| `virtual_display` | `string` | none | Use an existing X display, e.g. `":99"`. |
| `i_know_what_im_doing` | `boolean` | `false` | Silence the leak warnings above. |
| `debug` | `boolean` | `false` | Print the config sent to the browser. |

`Camoufox()` and `NewBrowser()` also take `persistent_context`, `user_data_dir`
and `from_options` (an object from `launchOptions()` to use as is).
`launchServer()` also takes `port` and `ws_path`.

**Fonts of an identity.** An identity claims one whole font list recorded from a real machine of its OS, and a Linux
identity's voices are the ones of the Ubuntu release that list shows. An identity pinned with an
older version, which put its list together from parts, therefore gets another font list, and on
Linux other voices, than it had there
([`font-lists-are-recorded-whole`](../ci/tribal-rules.yml)).

**Saving a pinned identity.** An identity pinned with `fingerprint`, `fingerprint_preset` or a `config`
naming `navigator.userAgent` draws the same fonts, voices, GPU and media devices on every launch, because
those draws are seeded from a hash of the pinned value, and the hash includes how each number is written:
`1920.0` and `1920` are two identities, as in Python. fpgen fingerprints hold integral floats
(`audio.values.*.maxValue`, `webgl2.params.*`), so this is the common case. A bundled preset holds no integral
float, so only a preset object you saved yourself can carry one. JavaScript has one number type:
`JSON.parse` turns `1920.0` into `1920`, and `JSON.stringify` writes `1920`, so a round trip through either
changes the salt and with it every draw. Keep a saved identity as the JSON text it was saved as (from
Python's `json.dump`, or fpgen), and read it with `parsePyJson`, which keeps `1920.0` a float:

```javascript
import { readFileSync } from "node:fs";
import { Camoufox, parsePyJson } from "camoufox";

const fingerprint = parsePyJson(readFileSync("fingerprint.json", "utf8"));
const browser = await Camoufox({ fingerprint });
```

Do not write the parsed object back with `JSON.stringify`: it drops the spelling again. Save the text.

## CLI

`npx camoufox <command>`. The commands match the Python package's.

| Command | Options | What it does |
|---|---|---|
| `fetch [version]` | | Install the paired build (or, after `set`, the latest in the chosen channel), or `version` without making it active. A named or paired build is read from its own release; anything else syncs first. Exits non-zero when nothing is installed. |
| `sync` | `--spoof-os auto\|mac\|win\|lin`, `--spoof-arch auto\|x86_64\|i686\|arm64` | Refresh the list of available builds. |
| `set [specifier]` | `--geoip`, `--release` | Pin a build (`official/stable/134.0.2-beta.20`) or follow a channel (`official/stable`). No specifier opens a picker. `--geoip` picks the GeoIP database instead; `--release` goes back to the paired build. |
| `active` | | Print the active build. A build that is chosen but not downloaded is marked `(not fetched)`. |
| `list [installed\|all]` | `--path` | List installed builds, or every available one. |
| `remove [version]` | `--select`, `-y/--yes` | Remove one build, pick one interactively, or (with no argument) everything. |
| `version` | | Package versions, the active build, the GeoIP database, and storage paths and sizes. |
| `path` | | Print the data directory (`~/.cache/camoufox` on Linux). |
| `test [url]` | `--executable-path <path>` | Open a headed browser with the Playwright inspector. |
| `server` | | Start a Playwright server and print its websocket endpoint. |
| `gpu-setup [gpu]` | | Print the root script that sets this machine up for `headless: "virtual-gpu"` on the card `gpu` names (or `CAMOUFOX_GPU`). Run it with `\| sudo sh`. |
| `gpu-xorg-config [gpu]` | | Print the Xorg config `headless: "virtual-gpu"` needs for the card `gpu` names (or `CAMOUFOX_GPU`). |

Each release is paired with the one browser build it was built and tested with,
the same build as the Python release of the same version, and every launch uses
it until `camoufox set` chooses another. In this fork the default repository is
`lang315/camoufox` alone, with no upstream fallback. The
Python README explains the rules:
[Which browser build is used](https://github.com/daijro/camoufox/blob/main/python/README.md#which-browser-build-is-used).
One differs: Node has no file lock, so this package replaces `config.json` whole
but without the lock the Python package takes. When a change from here and
another one are made at the same moment, one of the two can be lost.
While the pairing decides, neither a launch nor a `fetch` changes `active_version`
in `config.json`: another `camoufox` package that shares the data directory launches
whatever that names.

## Development

The tests compare this package's output with the Python package's, so they need
a Python with `python/` installed: the repository's `.venv`, or
`CAMOUFOX_PYTHON`.

```bash
python3.14 -m venv .venv                                           # repo root
.venv/bin/pip install -r ci/requirements.txt -e python
.venv/bin/python python/scripts/pin-fpgen-model.py
cd typescript
pnpm install
pnpm build       # tsc -> dist/, then copy the Python package's data files into dist/data-files
pnpm test        # records the golden fixtures from python/, then runs vitest
pnpm check       # biome lint and format
pnpm typecheck   # tsc --noEmit
```

Every test file runs against a cache directory of its own under the OS temp
directory, on Linux, macOS and Windows alike (`tests/isolate-cache.ts`,
`tests/cache-home.ts`); the real camoufox cache is never read or written, and
a setup whose `INSTALL_DIR` falls outside that directory fails. The fpgen model
lives in that cache, so the tests that draw identities need
`CAMOUFOX_FPGEN_DATA` to point at an installed model, such as the one the pin
script put in the venv (`.venv/lib/python3.14/site-packages/fpgen/data`).

The data files (presets, fonts, voices, `territoryInfo.xml`, ...) have one copy,
in `python/src/camoufox/`. `DATA_FILES` in `src/paths.ts` lists them, and the
build copies them into the package.

**Parity.** Before the suite runs, `tests/golden-setup.ts` runs the scripts in
`ci/golden/`, which record the Python package's output over fixed inputs
into `ci/golden/launch/` and `ci/golden/identity/` (git-ignored). The TypeScript tests must reproduce it
exactly, `launch_options()` byte for byte including the `CAMOU_CONFIG` blob. A
Python change that is not mirrored here fails `pnpm test`. Use Python 3.14:
`pySum()` follows its `sum()`, and that test skips on 3.12 and 3.13.

The end-to-end suite launches a real browser through both launchers and
compares what a page sees:

```bash
CAMOUFOX_E2E=1 CAMOUFOX_EXECUTABLE=/path/to/camoufox-bin pnpm test tests/e2e.test.ts
```

**Releases.** The npm and PyPI packages are released together by
[`release.yml`](https://github.com/daijro/camoufox/blob/main/.github/workflows/release.yml), at the same version
([`ci/README.md`](https://github.com/daijro/camoufox/blob/main/ci/README.md#releases)). `scripts/check-pack.mjs` checks
that the tarball carries every data file and installs into an empty project.
npm uploads use trusted publishing; no token is stored.

## Licence

MIT ([`LICENSE`](https://github.com/daijro/camoufox/blob/main/typescript/LICENSE)).
The browser itself is MPL-2.0. The package contains a port of NumPy's pairwise
summation; its notice is in
[`THIRD_PARTY_NOTICES.md`](https://github.com/daijro/camoufox/blob/main/typescript/THIRD_PARTY_NOTICES.md).
It depends on [`fpgen-js`](https://www.npmjs.com/package/fpgen-js) (Apache-2.0) and
[`python-random`](https://www.npmjs.com/package/python-random), a bit-exact port
of CPython's `random`, so seeded draws match the Python launcher.
