# Per-context fingerprint patches

`CAMOU_CONFIG` sets one identity for the whole browser. The per-context patches
let each Playwright context carry its own, so one Camoufox process can run many
sessions that do not correlate. The launchers use them through `NewContext()`
([Python](../python/README.md#one-browser-many-identities),
[TypeScript](../typescript/README.md#one-browser-many-identities),
[goapi](../goapi/README.md#one-browser-many-identities)); this page is
for people working on the patches or driving the browser without a launcher.

A context's OS is its own only where the canvas allows it. On a launch that
leaves the canvas uncovered, with `canvas_noise` left at its default,
`new_context(os=<non-host>)` raises, because the canvas renders as the host
([`cross-os-canvas-is-the-rfp-placeholder`](../ci/tribal-rules.yml)). That is a
launch on the host's OS that names no GPU, or the host's own, and renders on a
GPU fpgen has recorded there, or in software. Launch with `canvas_noise=True` to give a
context another OS. An explicit `canvas_noise=False` lifts the check too: the
context then claims another OS while its pixels are the host's, with this
fork's seeded canvas noise on them.

## The setters

Each per-context patch adds a function to `window`. A setter stores its value
for the calling window's context, and is gone before any page script runs
(`window-setter-seal.patch`).

| Function | Patch | What a page sees |
|---|---|---|
| `setCanvasSeed(seed)` | `canvas-spoofing.patch` (this fork) | 2D canvas `toDataURL()`, `toBlob()`, `getImageData()` and WebGL `readPixels()` |
| `setTimezone(tz)` | `timezone-spoofing.patch` | `Date`, `Intl.DateTimeFormat` and every other time API |
| `setScreenDimensions(w, h)` | `screen-spoofing.patch` | `screen.width`, `screen.height`, matching CSS media features |
| `setScreenColorDepth(depth)` | `screen-spoofing.patch` | `screen.colorDepth` |
| `setNavigatorPlatform(platform)` | `navigator-spoofing.patch` | `navigator.platform` |
| `setNavigatorOscpu(oscpu)` | `navigator-spoofing.patch` | `navigator.oscpu` |
| `setNavigatorHardwareConcurrency(cores)` | `navigator-spoofing.patch` | `navigator.hardwareConcurrency` |
| `setNavigatorAppVersion(appVersion)` | `navigator-spoofing.patch` | `navigator.appVersion`, in workers too |
| `setNavigatorUserAgent(ua)` | `navigator-spoofing.patch` | `navigator.userAgent`, in workers too |
| `setWebRTCIPv4(ip)` | `webrtc-ip-spoofing.patch` | ICE candidates, SDP, `getStats()` |
| `setWebRTCIPv6(ip)` | `webrtc-ip-spoofing.patch` | The same, for IPv6 |
| `setWebGLVendor(vendor)` | `webgl-spoofing.patch` | `UNMASKED_VENDOR_WEBGL` |
| `setWebGLRenderer(renderer)` | `webgl-spoofing.patch` | `UNMASKED_RENDERER_WEBGL` |
| `setFontList(fonts)` | `font-list-spoofing.patch` | Which fonts exist (comma-separated, case-insensitive) |
| `setSpeechVoices(voices)` | `speech-voices-spoofing.patch` | `speechSynthesis.getVoices()` (comma-separated names, or a JSON `{"speechd": grid}` for a Linux identity) |
| `setHevcSupport(state)` | `media-codec-spoofing.patch` | `canPlayType()`, `isTypeSupported()` and `decodingInfo()` for HEVC (`"yes"`, `"no"`, or `"real"` for the host's decoder) |

Supporting patches, with no setter of their own:

| Patch | Provides |
|---|---|
| `anti-font-fingerprinting.patch` | The context id on each font group |
| `cross-process-storage.patch` | `RoverfoxStorageManager`, the per-context store, with the IPC that makes a value set in one process readable in every other, and the guard and removal every setter uses |

There is no audio noise and no glyph-spacing noise: each produces output no real
machine does
([`ci/tribal-rules.yml`](../ci/tribal-rules.yml)). Canvas noise depends on the
launch. Where the canvas is covered (another OS or GPU, or
`canvas_noise=True`), readback is random for every context, as
`privacy.resistFingerprinting` gives, and the launchers send no canvas seed.
On a launch that claims the host's GPU, this fork adds seeded noise per
context through `setCanvasSeed`, against linking contexts on one host by
canvas. Stock Firefox adds no such noise.

## Using the setters

Call them from `addInitScript`, which runs before page scripts on every new
page, frame and navigation. The `typeof` guards keep the script harmless on a
build without the patches.

```javascript
import { firefox } from "playwright-core";

const browser = await firefox.launch({ executablePath: "/path/to/camoufox-bin" });
const context = await browser.newContext();
await context.addInitScript((v) => {
  const w = window;
  if (typeof w.setTimezone === "function") w.setTimezone(v.timezone);
  if (typeof w.setScreenDimensions === "function") w.setScreenDimensions(v.width, v.height);
  if (typeof w.setNavigatorPlatform === "function") w.setNavigatorPlatform(v.platform);
  if (typeof w.setWebRTCIPv4 === "function") w.setWebRTCIPv4(v.webrtcIp);
}, {
  timezone: "America/New_York",
  width: 1920,
  height: 1080,
  platform: "Win32",
  webrtcIp: "203.0.113.1",
});
const page = await context.newPage();
await page.goto("https://example.com");
await browser.close();
```

Values set this way must still describe one plausible machine. The launchers'
`generate_context_fingerprint()` (`fingerprints.py`) draws them together and
builds this script; prefer it to hand-picked values.

## Architecture

### Storage

All setters share `RoverfoxStorageManager`, a mutex-protected key-value store
keyed by `userContextId` (each Playwright context is a Firefox container with
its own id).

| Step | Write path |
|---|---|
| 1 | The setter resolves `userContextId` from its window's document principal (`RoverfoxStorageManager::UserContextId`). |
| 2 | The value goes into the in-process cache. |
| 3 | It is also written as a pref with the `roverfox.s.` prefix (every type serialized as a string), in chunks when it is over 3 KiB (below). |
| 4 | In a content process, it is sent to the parent with sync IPC (`SendRoverfoxStoragePut`). |
| 5 | Navigator, screen, timezone and WebGL also store it under id 0, for workers that cannot resolve their context. Canvas, fonts, voices and WebRTC do not. |

| Tier | Read path |
|---|---|
| 1 | The in-process cache |
| 2 | Firefox prefs, which Firefox syncs to every content process (main thread only) |

Off the main thread (workers, HarfBuzz, the compositor) only tier 1 is read;
the main thread keeps it a mirror of every `roverfox.s.` pref. There is no
read from the parent: a put reaches the parent synchronously, and the pref
update it sends each content process is queued ahead of any later document
load there, so a document never needs it. Asking the parent cost the first
read of each unset key 16-54 ms, which a page can time.

Getters a page can call in a loop (navigator, screen, timezone, WebGL vendor
and renderer) read through `GetUint`, `GetBool` and `GetString`
taking a prefix literal and the id (`"nav_hwc_", id`). Each thread memoizes
those answers, keyed by prefix and id, until any write in the process bumps a
generation counter, so a repeat read builds no key and takes no lock and costs
what the stock getter does.

### Cross-process storage

`cross-process-storage.patch` adds a sync message to `PContent.ipdl`,
`RoverfoxStoragePut`. The parent accepts only pref names starting with
`roverfox.s.`. Put is synchronous so the value is in the parent before any
worker process starts. The patch also adds `roverfox.s.` and `roverfox.c.` to
`sDynamicPrefOverrideList` in `Preferences.cpp`, because Firefox strips
dynamically created string prefs without a default value from content
processes. The values live on the default branch, so today that list is not what
lets them through.

Firefox sends no string pref longer than 4 KiB to another process
(`MAX_ADVISABLE_PREF_LENGTH`, checked by `Pref::HasAdvisablySizedValues()` in
both the snapshot a new process starts with and every later update). A value
over 3 KiB, such as a font list of a few hundred names, is therefore written as
chunk prefs `roverfox.c.<key>.<i>`, cut on UTF-8 code point boundaries, and then
`roverfox.s.<key>` is written as a header: byte `0x01`, the chunk count, `:`,
and a generation that makes every header differ from the last. Only the header
matches the `roverfox.s.` callback, and pref updates reach a process in the
order the parent made them, so the callback runs once, after every chunk has
arrived. `StorePref` and `LoadPref` are the one writer and reader (#231).

Files: `dom/base/RoverfoxStorageManager.cpp/h`, `ContentParent.cpp/h`,
`PContent.ipdl`, `ipc/ipdl/sync-messages.ini`, `modules/libpref/Preferences.cpp`.

### Setter guard and removal

Every setter uses the same three `RoverfoxStorageManager` helpers:

| Helper | Used by | Does |
|---|---|---|
| `IsSetterOffered` | The setter's WebIDL `Func=` guard | False once the window is sealed or the context has used the setter |
| `MarkSetterUsed` | The setter, or its manager's `Set*` | Records the use in the shared store, so later documents of the context, in any process, are never offered it |
| `RemoveSetter` | The setter, after it runs | Deletes the name from the calling global |

### Context resolution and lookup order

Every lookup site resolves the id through `RoverfoxStorageManager::UserContextId`,
from a principal, a node's principal, or a window's current document:

```cpp
uint32_t RoverfoxStorageManager::UserContextId(nsIPrincipal* aPrincipal) {
  return aPrincipal ? aPrincipal->OriginAttributesRef().mUserContextId : 0;
}
```

Workers use `WorkerPrivate::GetOriginAttributes()`. A font group resolves its
id once, in its constructor, through `FontListManager::ContextIdFor`: its
provider's document, or else the current worker's origin attributes, or else 0.
A spoofed getter checks the per-context value first, then `CAMOU_CONFIG` through
`MaskConfig`, then the real value.

### Prefs that make it work

[`browser/settings/camoufox.cfg`](../browser/settings/camoufox.cfg):

| Pref | Why |
|---|---|
| `fission.autostart = true` | Disabled Fission is detectable; cross-process storage makes per-context values work with it |

`fission.webContentIsolationStrategy` keeps Firefox's value: a cross-site iframe has a process of its own ([frames-and-processes.md](frames-and-processes.md)), and init scripts set its context's values there. `dom.ipc.processCount` is not overridden. `dom.ipc.processPrelaunch.enabled` is off to save memory: a prelaunched process takes its context's values like any other (measured 2026-10-26, 3 contexts x 3 rounds).

## Patch details

| Patch | Hooks | Notes |
|---|---|---|
| `timezone-spoofing.patch` | SpiderMonkey `DateTimeInfo` per realm (`JS::SetRealmTimeZoneOverride`), `nsGlobalWindowOuter::SetNewDocument`, `WorkerPrivate::GetOrCreateGlobalScope` | The only patch inside SpiderMonkey. Re-applied on navigation and in dedicated, shared and service workers; also sets a process-wide override. Invalid IDs throw `TypeError`. `document.lastModified` and XSLT `date:date-time()` format local time in C++, so in a claimed zone (`setTimezone`'s, else the context's `timezone_id`, which `nsDocShell::OverrideTimezone` stores for it, else the launch's) they take its offset for that instant from ICU (`TimezoneManager::ExplodeLocalTime`) instead of the host C runtime, and one ICU cannot load crashes the process with `timezone_invalid` (the whole browser when the launch config names it). With no zone claimed, or under `JSDateTimeUTC`, they answer as stock. |
| `screen-spoofing.patch` | `nsScreen::GetRect`, `nsDeviceContext`, `nsMediaFeatures.cpp` | CSS `device-width` and `color` agree with `screen.*`. |
| `navigator-spoofing.patch` | `Navigator::GetPlatform`, `GetOscpu`, `HardwareConcurrency`, `GetUserAgent`, `GetAppVersion`; the `WorkerNavigator` versions of platform, cores, UA and appVersion | Falls back to `navigator.*` in `CAMOU_CONFIG`. |
| `webrtc-ip-spoofing.patch` | `SanitizeSDPForIPLeak`, `CandidateReady`, candidate `.address`/`.relatedAddress`, `getStats()`, `UpdateDefaultCandidate`, `NrSocketBase::CreateSocket` | Forces `default_address_only` while spoofing. Unspecified, loopback and IPv4 link-local addresses are left alone. With `webrtc-ip-spoofing2.patch` (this fork), a private address takes `webrtc:localipv4`/`webrtc:localipv6` when set, else the public one, and an IPv6 link-local address, derived from the MAC, is replaced by one fabricated per context. UDP candidate ports come from the ephemeral range of the identity's OS (`MaskConfig::SpoofedEphemeralPorts()`), so a Windows identity on Linux never shows a Linux port. |
| `webgl-spoofing.patch` | `ClientWebGLContext::GetParameter` | Per context: vendor and renderer. Global only (`CAMOU_CONFIG`): parameters, extensions, shader precision. Works from `OffscreenCanvas` in workers. |
| `font-list-spoofing.patch` | `gfxPlatformFontList::FindAndAddFamiliesLocked`, `gfxUserFontSet::DoLoadNextSrc` | A thread-local context id, set by an RAII guard (`AutoFontListContext`) in `FontFaceSet::Check/Load` and in `gfxFontGroup`'s lookups, avoids changing ~50 signatures. A font group takes its context id once, in its constructor, from `FontListManager::ContextIdFor`: the document's principal, or, with no document (an `OffscreenCanvas` in a worker), the worker's origin attributes. The list is in the shared store, so it holds in every content process, and each process flushes its font caches when the list arrives (`FontListManager::OnFontListStored`). A `local()` source is also checked against the list of the font set's principal, which documents and workers both have, because a source tried after a failed `url()` resumes with no context id on the thread (daijro/camoufox#759); chrome is exempt. |
| `canvas-spoofing.patch` (this fork) | `CanvasRenderingContext2D::GetImageBuffer` and `GetImageDataArray`, `ClientWebGLContext::ReadPixels` | Shifts a few colour channels by a deterministic amount from the context's seed; alpha is untouched. Falls back to `canvas:seed` in `CAMOU_CONFIG`; with no seed it does nothing. An `OffscreenCanvas` in a worker has no document and is not perturbed. |
| `speech-voices-spoofing.patch` | `SpeechSynthesis::GetVoices` | Filters the real list by name; a listed voice that is not installed is left out. |

Global-only patches (no setter) read `CAMOU_CONFIG` at startup:

| Patch | Config keys | Effect |
|---|---|---|
| `geolocation-spoofing.patch` | `geolocation:latitude`, `geolocation:longitude`, `geolocation:accuracy` | Returns these coordinates without a prompt, unless geolocation is denied: `permissions.default.geo=2`, a stored deny, or a context grant that omits `geolocation`, so a context granted only `["notifications"]` gets no position. With a latitude and a longitude set, the OS location permission does not apply, so a host that denies location answers like one that allows it. Per context, use Playwright's `geolocation` option. Its position wins over these keys, and the OS location permission does not apply to that position either. |
| `locale-spoofing.patch` | `locale:*`, `navigator.language` | `navigator.language`, `Accept-Language`, `Intl`, the OS locale. |
| `force-default-pointer.patch` | `navigator.maxTouchPoints` | CSS `pointer` reports a fine pointer on desktop. |

Every patch that reads `CAMOU_CONFIG` is listed in
[`browser/patches/patch-dependencies.md`](../browser/patches/patch-dependencies.md).

## Build notes

| Topic | Rule |
|---|---|
| `SOURCES` vs `UNIFIED_SOURCES` | Manager `.cpp` files go in `SOURCES`, because unified builds that include `RoverfoxStorageManager.h` hit `mozilla::dom::mozilla::dom::`. `RoverfoxStorageManager.cpp` and `TimezoneManager.cpp` compile unified. |
| `EXPORTS` | Each patch adds its own `EXPORTS.mozilla.dom += [...]` next to its `SOURCES`, to avoid conflicts in the sorted list. |
| WebIDL | Each setter has its own `partial interface Window` block. |

## Where the launcher's values come from

`NewBrowser` puts one identity in `CAMOU_CONFIG`; `NewContext` builds a
per-context init script. fpgen draws both by default.
`fingerprint_preset=True` (or `preset=` for `NewContext`) opts into recorded
real-device presets instead:

| Bundle | Firefox | Presets (macOS / Windows / Linux) |
|---|---|---|
| `fingerprint-presets-v150.json` | 149 and newer (`PRESETS_V150_MIN_FF`) | 285 (58 / 168 / 59) |
| `fingerprint-presets.json` | older | 113 (25 / 71 / 17) |

The User-Agent's version is rewritten to the running browser's.

| Value | Source |
|---|---|
| UA, platform, cores, oscpu | fpgen or the preset; UA version set to the browser's |
| Screen, color depth | fpgen or the preset. Viewport: the launch window's inner size when the launch set one; otherwise screen height -28px for browser chrome, clamped inside the launch outer window (#164) |
| WebGL | One GPU fpgen recorded for Firefox on that OS, weighted by its share and checked against the machine (`coherence.gpu_fits_machine()`); `webgl_for_gpu()` adds its parameters, extensions and shader precisions |
| Fonts | `_generate_random_font_subset()`: one whole recorded list ([FONTS.md](FONTS.md)), never a preset's own unless the draw fails. A context of the launch's own OS takes the launch's list instead, because the browser loads no other family (#790) |
| Voices | `draw_voice_config()`, from `voice-manifests.json`, seeded by the identity; never from presets. A Linux identity's voices come from the Ubuntu release its font list shows, the launch's list too, sent as a `voices:speechd` grid (languages x variants) that `MaskConfig::ExpandSpeechdGrid` expands: ~14000 voice objects do not fit in the environment. macOS uses the list measured on macOS 27 with its system voice default; Windows its OneCore packs |
| Canvas seed | Random per launch and per context, only where the launch leaves the canvas uncovered (`plan_rendering`); none on a covered launch. A browser `NewBrowser` did not launch is seeded |
| Timezone | The preset, or `timezone` in `CAMOU_CONFIG` (from geoip); with a proxy, `NewContext` looks it up from the exit IP |
| WebRTC IP | `NewContext`'s `webrtc_ip` or the proxy's exit IP, to the IPv4 or IPv6 setter; an invalid address raises `InvalidIP`. Without one, the init script calls no WebRTC setter, so the launch-level `webrtc:ipv4` (set by `geoip=`) stands: `webrtc-launch-ip-fallback.patch` reads it for a context that set no address (#163) |
| Geolocation | The `geolocation` argument, via Playwright |

## Known limitations

These patches control what APIs report. They cannot change how the host OS
renders, so some signals still show the real OS:

| Signal | Why |
|---|---|
| Text rendering | Core Text, DirectWrite and FreeType rasterize the same font differently, which shows in canvas hashes |
| GPU rasterization | Canvas and WebGL output carry the host GPU driver's rasterization |
| System colors | `AccentColor` and system colors differ by OS and desktop |
| Shader precision behaviour | Actual precision follows the real driver even when the reported formats are spoofed |

Run each identity on the OS it claims. The per-context patches make each
context a different person on the same OS, not a different OS. Where that is
not possible, launch with `canvas_noise=True`: canvas and WebGL readback then
return random data, which covers the two rasterization rows above. A browser
whose launch leaves the canvas uncovered, with `canvas_noise` left at its
default, gives its contexts the host's OS and GPU, and `NewContext` raises for
another OS or GPU.

The settings that make a Windows identity on another host behave as Windows
([HOST-PARITY.md](HOST-PARITY.md): CRT math, keyboard, behaviour prefs,
scrollbars) are prefs and launch config, not per-context setters. They follow
the OS the browser was launched with: every context on a browser launched as
Windows gets them, and no context on a browser launched as another OS does.
`NewContext` does not refuse the mix, since a launch without `os` draws its OS
and the refusal would depend on the draw.
