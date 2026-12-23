# Tracking Observer — operator guide

A privacy-audit tool built into this camoufox fork. When armed, it shows you —
live, in a browser tab — **what a website actually reads from your machine**
(fingerprint surfaces) and **what it sends back** (network requests), correlated
per site. Built to answer "what do facebook.com / instagram.com / threads.net
actually collect about me."

It is **observe-only**: it never blocks or alters anything. Spoofing is handled
by the other patches; this feature only *reports*.

## Enabling it

The observer is **off by default** and gated by an environment variable, read
once at startup and cached (so a default profile does zero observer work).

```bash
CAMOU_OBSERVE=1 /path/to/camoufox-bin
```

With the variable unset (or `0`), nothing registers: no actor, no network
observer, and the C++ ring buffer is never touched.

## Reading the results

The records live in the parent process `Collector`. With the observer armed,
open **`about:observer`** in a tab: it lists every `(site, container)` row with
its surfaces and requests, refreshes about every second, and has a "Copy JSON"
button for the raw snapshot. The name exists only while `CAMOU_OBSERVE` is set;
a disarmed browser answers it like any unknown `about:` page.

The page is an unprivileged file served from `resource://gre/modules/`, fed by a
`JSWindowActor` pair that matches only `about:observer`. It registers no chrome
package, and web content cannot load, frame, fetch or start a worker on it
(`browser/tests/build-tester/observer/test_about_observer.py`).

The same data is readable from chrome-privileged script, for example Marionette's
`using_context("chrome")`:

```js
const { getCollector } = ChromeUtils.importESModule(
  "resource://gre/modules/TrackingObserver.sys.mjs"
);
getCollector().snapshot();
```

`browser/tests/build-tester/observer/harness.py` does this. CI runs its `test_*.py` scripts in the `observer` job (Linux) and on the Linux, macOS and Windows legs of `e2e.yml`; locally,
`python3 -m ci.run_observer --binary <camoufox-bin>` does the same, and `CFX_BIN` must name the binary when you run one script by hand. A page with its own
chrome package would be visible to every web page
(`additions-register-no-new-chrome-package` in `ci/tribal-rules.yml`), which is
why `about:observer` is not one.

`snapshot()` returns one row per `(site, userContextId)` pair, each with:

- **`surfaces`** — which fingerprint APIs the page read and how many times,
  keyed by surface id (`1` canvas, `2` webgl, `3` webrtc, `4` navigator,
  `5` screen, `6` fonts, `7` audio).
- **`requests`** — the network requests that site issued.

## Headless against headful

`browser/tests/build-tester/observer/headless_parity.py` answers one question:
does a page's code read other surfaces, or contact other hosts, headless than
headful? It loads the page twice, headful then headless, launched as the Python
launcher launches them (`Camoufox(...)`, default addons included), and reads each
side's records over Marionette, which runs beside Juggler on the same launch
(`about:observer` loads in the parent process, which Playwright cannot drive). On Linux the headful side is `headless="virtual"`.

```bash
(cd browser/tests/build-tester && pip install -r requirements.txt)
cd browser/tests/build-tester/observer
python3 headless_parity.py --binary <camoufox-bin>   # the local page; default: the launcher's own build
python3 headless_parity.py --live https://example.com/ --out ~/parity.json
```

Every output lists what the readout adds to the shipped launch: `CAMOU_OBSERVE=1`,
one identity (of the host's OS) drawn once and passed as `fingerprint=`, the
global random seeded alike before both launches, and Marionette (`--marionette`,
`MOZ_REMOTE_ALLOW_SYSTEM_ACCESS=1`, `marionette.port`, with
`remote.prefs.recommended=false`), whose session opens after the page settled.

The surfaces of an add-on's own pages (the bundled uBlock Origin) are left out:
they are not the page's code, and their origin is drawn per profile. The browser
says which hosts are add-ons (`WebExtensionPolicy`), and the output lists their
ids. Hosts an add-on contacts stay in the host list.

The two launch configs are compared key by key. The launcher's own headless
differences are the display variables (`DISPLAY`, `GDK_BACKEND`,
`WAYLAND_DISPLAY`, `MOZ_ENABLE_WAYLAND`) and, when a headful window is drawn on a
real monitor, the `window.*` geometry. Any other difference is `UNMEASURED`, the
screen included: it is part of the identity.

**A small monitor is `UNMEASURED`.** The launcher raises a drawn screen to at
least 1366x768 (1280x800 for macOS) and, headful on a real monitor (Windows,
macOS), cuts it to the monitor, so the two sides are two identities. The reason
names the monitor, the floor and what differs; use a monitor of at least the
floor. Linux's `headless="virtual"` has no monitor to fit.

| Verdict | Exit | Meaning |
|---|---|---|
| `PASS` | 0 | Both sides recorded the same `(site, surface)` pairs. A host contacted on one side only is listed, not a failure. |
| `FAIL` | 1 | A surface was seen in one mode only; the output names it. |
| `UNMEASURED` | 3 | A side did not load, recorded no surface, was still recording at the deadline, had no desktop, or the launches differ in more than the display mode. |

A `--live` URL gets one load per side and is refused when `CI` is set. Its
details (sites, surface names, hosts, config key names; no URLs, values or page
content) go to `--out`, outside the repository; standard output shows the verdict
and counts.

**Limits.** The observer sees seven surfaces, each as seen or not seen. `PASS`
means no difference at that resolution. It does not mean the page cannot tell
headless from headful, and everything under "What it CANNOT see" applies.
The hosts come from the last 500 requests the observer keeps per site.

**Settling.** Each side's observer is read 8 seconds after the load, then every
2 seconds until two readings give the same surfaces and hosts. A page still
adding to them 60 seconds later is `UNMEASURED`; one that waits longer than a
reading to read something is not seen.

**Opaque frames.** A sandboxed or `data:` frame has no site: the browser names it
by an id new on every load. They are all listed as `{opaque}`, followed by
`?<origin that created it>` when there is one (cut where the observer cuts a
record), so two such frames of one origin are one entry.

On a canvas-noise launch in particular, a page that reads the canvas only with
`toDataURL`, in one mode only, still gets `PASS`: the observer does not record
that call there (the same class of gap as #199, which covered `getImageData` and
`readPixels`).

## What it CANNOT see (read this — silence is not safety)

The list below matters. A surface being
absent from a row does **not** mean the site didn't read it. The observer is
blind to:

- **Engine-cached surfaces** — timezone, locale / `Intl`. These are resolved
  once per process into the JS engine, so page reads touch no hook. A count here
  would be fiction; they are not shown.
- **Un-spoofed surfaces** — `navigator.vendor`, `plugins` / `mimeTypes`,
  `deviceMemory`, `userAgentData` (Client Hints), `mediaDevices.enumerateDevices`,
  `getBattery`, `navigator.connection`. These return the **real** device value
  without consulting any spoof config, so there is nothing to hook. This is the
  most important blind spot: it is exactly where the real value leaks.
- **`toDataURL` under canvas noise** (`canvas_noise`, on when the identity claims
  a GPU or OS that is not the host's): the call is answered with the placeholder
  before the read is recorded. `getImageData` and `readPixels` are still recorded.
- **Worker / OffscreenCanvas** reads that happen off the main thread with no
  owning document.

Treat the rows as "spoofed-surface consultations," not "everything they read."

## Attribution granularity

Rows are keyed by **site (eTLD+1) + userContextId**, not full origin. Under
Firefox's process isolation (Fission) a content process is roughly one site, so
site-level is the honest granularity. A cross-origin widget (e.g. a Facebook
"like" button embedded on another page) is attributed to its own site, joined to
network activity on the same `(site, userContextId)` key.

## Detectability caveat

Observe-mode is an **audit tool, not a stealth mode.**

- The C++ record path is a single lock-guarded, allocation-free ring-buffer push
  (no IPC/observer/serialize on the fingerprint read), designed to stay below
  timing-measurement noise. The `timing_parity_probe.js` in `build-tester`
  checks this: armed readback latency/variance must stay within the unarmed
  build's own run-to-run band.
- Even so, if you are auditing a site whose specific goal is to detect
  instrumentation, do not assume observe-mode is invisible. Use it to *learn what
  a site collects*, then browse that site normally (observer off) when staying
  hidden matters.
- The default (unarmed) binary is unaffected: the gate is a cached boolean, so
  the fingerprint hot path is byte-identical to a build without this feature.

## Data handling

All captured data (visited sites, third-party hosts, per-surface counts) lives
in an in-memory, bounded ring buffer in the parent process and is **never
written to disk, the console, or the profile.** It is cleared on shutdown.

## How it works (brief)

```
page reads a fingerprint surface (canvas readback, ...)
  → C++ AccessObserver::Record(userContextId, site, surface, ts)   [ring buffer push]
  → TrackingObserverChild drains via ChromeUtils.camouDrainAccessRecords() on a timer
  → sendAsyncMessage → TrackingObserverParent → Collector          [parent, memory-only]
network: http-on-modify-request (read-only) → Collector.ingestNet(...)
```

The read path does only the ring-buffer push; all IPC and JSON
happen asynchronously off that path.

## Scope / status

All seven per-access surfaces are wired end-to-end: canvas and webgl
(`canvas-spoofing.patch`), audio (`audio-observer-hook.patch`), fonts
(`font-list-spoofing.patch`), navigator (`navigator-spoofing.patch`), screen
(`screen-spoofing.patch`), webrtc (`webrtc-ip-spoofing.patch`). Verified at
runtime — see `browser/tests/build-tester/observer/REPORT.md:16-29` and the re-runnable assert
in `browser/tests/build-tester/observer/test_observer_records.py:17-18`.

The engine-cached and un-spoofed surfaces remain outside the observer by
construction, not as follow-on work: they consult no spoof config, so there is
nothing to hook. They appear in the "Not observable" list above.
