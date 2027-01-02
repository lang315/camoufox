# AGENTS.md

Instructions for any coding agent working in this repository or writing code
against Camoufox: Claude Code, Codex, Cursor, Copilot, Gemini or anything else.
`CLAUDE.md` and `GEMINI.md` only import this file, and `.aider.conf.yml` reads
it, so there is one set of rules. Edit them here.

---

## Before you touch anything

1. **This repository is public.** The professionalism rules below govern every
   line, commit message, PR title and comment you write.
2. **Read [`ci/tribal-rules.yml`](ci/tribal-rules.yml).** It lists the decisions
   this repo has already made, each with its evidence. Many are checked by
   `browser/tests/native/test_tribal_rules.py`. Do not reopen one without new
   evidence. When a new decision is argued and settled, add it there with its
   citation.
3. **Branch off `main`. Never commit or push to `main`.** Every change is a pull
   request tied to a GitHub issue ([`CONTRIBUTING.md`](CONTRIBUTING.md)).

## Before you write a function

Search for an existing implementation first: `python/src/camoufox/`, `ci/`,
`browser/scripts/` and `browser/additions/`. If something close
exists, extend it rather than forking it. Duplicated logic is a serious defect
here, because the copies drift and a fingerprint built from two drifting copies
is detectable.

## Professionalism

A public repository is a finished product. People judge the project by what
is in it, and they will not ask what a file was for.

- **No garbage.** No scratch files, diagnostic scripts, saved test output,
  logs, debug logging, commented-out code, dead code, placeholder text, stub
  docs, or `TODO`s left as notes to self.
- **Nothing private reaches this repo.** That includes proprietary results,
  private repo names, and per-vector stealth detail.
- Write commits and PR titles for a stranger reading them in a year.
- **Documentation is never stale.** Update the README, `docs/` and the package
  READMEs in the same pull request as the code that changed them, never
  "later". Every snippet must run as written.

## Code

- **Less code.** More code is a cost, not an achievement. Make minimal, general
  changes, and delete dead code when you find it.
- **No band-aids.** Fix the main flow. A hard-coded value or a special case at
  the call site is a bug relocated, not fixed.
- **Fallbacks are a last resort.** They turn a loud failure into a silent wrong
  answer, and in an anti-detect browser a silent wrong answer is a fingerprint.
  Fail loudly instead.
- **Check real data before inventing a value.** Every spoofed value must be
  something a real device reports. Take it from the recorded distributions
  (fpgen, `python/src/camoufox/*.json`), not from memory.
- **Read the provider's docs** before writing against a third-party API or a
  Firefox internal. Never infer an endpoint, pref or field from memory.
- **Comments say why, in a sentence or two.** Simple code needs none. A longer
  explanation is a decision: put it in `ci/tribal-rules.yml` or `docs/`.

## Tests

- **Run the failing test, not the whole suite.** CI runs the full pipeline on
  every pull request.
- **Write test output to a log file and grep the file.** Piping a run straight
  into `grep` throws away output you will need. Delete the log afterwards.
- **Every bug gets a regression test, in this order:** reproduce it with a test
  and confirm the test fails, fix the bug, confirm the test passes, then land
  both.
- **No flakes.** An intermittent failure means something is non-deterministic.
  Fix that behaviour. Never retry, loosen a threshold or skip the test to get
  green. A timing check measures what the browser did, never the driver's
  sleep: the browser sees a `wait_for_timeout(n)` as n ms plus the driver's
  and its own latency, which is unbounded on a loaded runner. Bound such a
  quantity on one side (at least what n ms allows), and check order with
  event order (nothing after the keyup), not with counts. A guard that waits
  for something to be freed or settle polls to a deadline instead of
  sleeping a fixed time. A guard that fails only on a loaded runner may be
  showing a real difference from Firefox under load (driven key repeats
  burst where Firefox skips them): compare stock Firefox under the same load
  before deciding the check is wrong. Before trusting a fix, run the guard
  many times on the CI runners, and break the code it guards to see it fail.
- **A missing prerequisite fails in CI; it never passes as a skip.** A skip
  reads as green, so a job that forgot to install something passes having
  tested nothing.
- **When local and CI disagree, name the mechanism and fix it in the repo.**
  Typical causes are git-ignored inputs, skipped prerequisites and cold-cache
  races. A fresh clone is a sanity check, not a fix.
- **Never write a test just to pass, or code just to pass a test.**

## Security

- **Never commit a credential.** That covers code, config, fixtures, logs and
  commit messages. CI secrets live in GitHub Actions secrets.
- **Least privilege** for workflows and tokens. Grant `permissions:` per job,
  and only what that job needs.
- **Adding a dependency is a decision.** Say why in the pull request, and commit
  the lockfile.

## Working with the maintainers

- Say when a direction is wrong, before starting, and give the reason.
- Review your own diff the way a strict senior reviewer would. You are biased
  toward what you just wrote.
- Explain plainly and briefly.

## Parallel work

- **Separate pull requests:** one agent per task, each in its own git worktree,
  running at the same time.
- **One pull request with independent slow parts:** use subagents in worktrees.
  Merge each part into your branch as it finishes, then delete the worktrees.
- **Shared files or an ordering requirement:** use one agent.

---

# Repository

## What this is

Camoufox is an anti-detect Firefox for web scraping and automation. This repo
is **not the Firefox source**. It is a build system that fetches upstream
Firefox, applies `browser/patches/` and copies in `browser/additions/`, and
produces the browser. Fingerprint spoofing happens in C++ and in Juggler, not in
injected JavaScript, so a page cannot see it.

`browser/upstream.sh` pins `version` and `release`. `browser/Makefile` sources
and exports it, so every script sees them. Run `make` from `browser/`. The
Firefox tree lives in `browser/camoufox-<version>-<release>/`. It is generated:
persist a change there as a patch, never as an edit to that tree.

| Path | What it is |
|---|---|
| `browser/` | The browser build: `Makefile`, `upstream.sh`, `multibuild.py`, `Dockerfile`, and the directories below. |
| `browser/patches/` | Diffs applied to Firefox: one per behaviour at the top level, plus `playwright/`, `librewolf/` and `ghostery/`. Browser behaviour changes here. |
| `browser/additions/camoucfg/` | The C++ config layer. `MaskConfig.hpp` reads `CAMOU_CONFIG`, which the patches consult. |
| `browser/additions/juggler/` | Camoufox's Juggler, Playwright's Firefox protocol. The page agent runs in an isolated world. `input/` holds `MouseDispatch.js` (every synthesized mouse event) and `HumanDelay.js`; the browser adds no humanization of its own ([`docs/humanize.md`](docs/humanize.md)). |
| `browser/settings/` | `camoufox.cfg` (prefs), `properties.json` (every config key and its type; a key the browser stops reading is marked `removed`, never deleted). |
| `browser/scripts/` | `patch.py` applies patches and writes the mozconfig; `copy-additions.sh`, `package.py`, `install-deps.sh`, font tooling. |
| `browser/assets/` | Mozconfigs, README images. |
| `browser/bundle/` | The per-OS `fontconfig/` files and `FONTS-README.txt`. The fonts are a release asset (`make fonts-extract`), pinned by `browser/scripts/data/font-bundle.json`. |
| `browser/tests/` | Browser test suites (below): `build-tester/`, `native/`, `service/`, `playwright/`. |
| `python/` | The `camoufox` PyPI package (`pythonlib`), the reference launcher. It draws identities with [fpgen](https://github.com/scrapfly/fingerprint-generator), checks them with `coherence.py`, and launches the binary. Source in `src/camoufox/`, tests in `tests/`. |
| `typescript/` | The `camoufox` npm package, a port of the Python launcher. |
| `ci/` | The test pipeline (below). `ci/tribal-rules.yml` holds the settled decisions. |
| `docs/` | Design notes and maintenance guides. |

## Building

The build runs on **Linux**. Windows and macOS binaries are cross-compiled from
it. `mach` needs Python 3.11 or newer.

```bash
cd browser
make dir                       # fetch Firefox, copy additions, apply every patch
make bootstrap                 # one time: scripts/install-deps.sh + mach bootstrap
make build                     # ./mach build
make run                       # run the build (wipes ~/.camoufox)
make package-linux arch=x86_64 # or package-macos / package-windows
python3 multibuild.py --target linux windows macos --arch x86_64 arm64
python3 multibuild.py --target windows macos --arch x86_64 --preflight  # compile what the patches touch, in minutes
```

Install `ccache`. A cold build takes about 40 minutes, and an incremental one
about 5. `--preflight` configures a target, runs the export tiers and compiles
every source a patch or an addition touches, without linking: a check for a
patch with code for another OS or CPU, in minutes.

## Changing a patch

Never hand-edit a `.patch` file. Edit the tree, then write the diff, from
`browser/`:

```bash
make dir && make first-checkpoint          # a new patch: checkpoint, edit, then
make diff > patches/my-change.patch        # (git add -N new files first)

make dir && make workspace ./patches/x.patch   # an existing patch: edit, then
make diff > patches/x.patch
```

`make patch` and `make unpatch` apply or reverse one patch. `make revert` resets
the tree to unpatched Firefox. Every make target is described in
[`docs/patch-upgrading-guide.md`](docs/patch-upgrading-guide.md#the-source-tree-and-its-make-targets),
which also covers porting patches to a new Firefox and porting Playwright. Keep
the `Makefile` diff minimal: host dependencies belong in
`browser/scripts/install-deps.sh`.

## Testing

`ci/` is the whole pipeline. It runs the same way locally and on a pull request
([`ci/README.md`](ci/README.md), which lists every runner). Branch protection
requires one check, **`All tests passed`**. Run the suite that covers your
change while you work:

| You changed | Run |
|---|---|
| Patches, C++, Juggler | `python3 -m ci.run_build_tester --binary <camoufox-bin>` (the anti-detect suite) and `python3 -m ci.run_patch_guards --binary <camoufox-bin>` (one guard per shipped behaviour, in three groups: `--group spoofing|automation|parity`) |
| Automation behaviour | `make -C browser tests`, the upstream Playwright suite with `ci/skiplist.yml` applied |
| `python/` | `python3 -m ci.run_pythonlib` |
| `typescript/` | `python3 -m ci.run_typescript` (add `--browser <camoufox-bin>` for the end-to-end half) |
| `ci/` itself | `python3 -m pytest ci/tests -q` |

- **`browser/tests/playwright/` is not a fork of Playwright's tests.** It holds
  only `patches/` and `camoufox/`. A deliberate difference from upstream goes
  in `ci/skiplist.yml`, with its reason.
- **Tests against an unpackaged build** need `make -C browser stage-fonts` first.
  Without it the launcher has no bundle to name. A raw launch of the Linux binary,
  with no `FONTCONFIG_FILE` from `utils._generate_fontconfig`, draws the host's fonts.

---

# Using Camoufox

The package READMEs are the full reference: every launch option, the CLI, and
examples ([Python](python/README.md), [TypeScript](typescript/README.md)). Every
config key and its type is in
[`browser/settings/properties.json`](browser/settings/properties.json). Keep
this section in step with the launcher options.

## Public API

| Python | TypeScript | Returns |
|---|---|---|
| `camoufox.sync_api.Camoufox(**opts)` (context manager) | `Camoufox(opts)` | `Browser`, or `BrowserContext` with `persistent_context` |
| `camoufox.async_api.AsyncCamoufox(**opts)` (async context manager) | `AsyncCamoufox(opts)` (alias of `Camoufox`) | same |
| `camoufox.sync_api.NewBrowser(playwright, **opts)` | `NewBrowser(firefox, opts)` | same, on your own Playwright instance |
| `camoufox.async_api.AsyncNewBrowser(playwright, **opts)` | `AsyncNewBrowser` (alias) | same |
| `camoufox.sync_api.NewContext(browser, **kw)` | `NewContext(browser, opts)` | `BrowserContext` with its own identity |
| `camoufox.async_api.AsyncNewContext(browser, **kw)` | `AsyncNewContext` (alias) | same |
| `camoufox.launch_options(**opts)` | `launchOptions(opts)` | kwargs for `firefox.launch()` (TS: camelCase keys) |
| `camoufox.server.launch_server(**opts)` | `launchServer(opts)` | Python blocks and prints the ws endpoint; TS returns a `BrowserServer` |
| `camoufox.DefaultAddons.UBO` | `"UBO"` | bundled addon id for `exclude_addons` |
| `camoufox.fingerprints.Screen(max_width=, max_height=, min_width=, min_height=)` | `Screen({ maxWidth, ... })` or a plain object | bound for `screen` |

## Pitfalls

- **Do not set identity values by hand.** Do not pass Playwright's `user_agent`, or `navigator.*`, `headers.User-Agent`, `screen.*`, `window.*`, `timezone` or `geolocation:*` in `config`. The identity is drawn as a whole; overriding one value leaves the rest describing a different machine. Use `os`, `screen`, `window`, `locale` and `geoip` instead. Manual config keys print a `LeakWarning`. A `timezone` the browser does not know raises `InvalidPropertyType`. The coherence checks never replace a key the caller set: one that contradicts the rest of the identity (a Mac at colorDepth 24, a macOS devicePixelRatio of 1.5, a user agent of another OS than `navigator.platform`'s) is kept, with a second `LeakWarning` that `i_know_what_im_doing` does not silence. Drawn values are repaired; every macOS identity reports colorDepth 30. The same warning names a `navigator.userAgent` or `headers.User-Agent` in `config` whose Firefox version is not the running browser's; `generate_context_fingerprint`'s `config_overrides` are not checked.
- **A drawn Linux identity is Ubuntu's Firefox** (`X11; Ubuntu; Linux x86_64`), matching its fonts and voices. A user agent from `config` (`config_overrides` in `generate_context_fingerprint`), a preset or a saved fingerprint is kept ([`drawn-linux-identity-is-ubuntus-firefox`](ci/tribal-rules.yml)).
- **A proxy turns `geoip` on.** A launch with a proxy looks up its exit IP and takes the timezone, locale, geolocation and WebRTC IP from it; a failed lookup fails the launch. `geoip=False` keeps the identity's values, with a `LeakWarning`. A server containing `localhost`, or `geolocation:latitude` and `geolocation:longitude` in `config`, skips the lookup. Where the lookup runs, both coordinates replace the looked-up position, and one of the two alone raises `InvalidPropertyType` before it (#793).
- **An exit IP in a country none of whose languages Firefox ships a build for fails the launch** with `UnknownTerritory`, because the geoip locale draw keeps only languages Firefox ships (`geoip-locale-draw-keeps-the-languages-firefox-ships`, #783). Pass a `locale` (or set any `locale:*` key, `navigator.language` or `headers.Accept-Language` in `config`): a caller's locale skips the draw, and the timezone, geolocation and WebRTC IP still come from the exit (`geoip-caller-locale-skips-the-territory-draw`, #784). A bare territory with no shipped language given as `locale` still raises. Or leave `geoip` unset and set `geolocation:latitude` and `geolocation:longitude` in `config` (a proxied launch then skips the lookup), or pass `geoip=False` (a `LeakWarning`). An explicit `geoip=True` or IP looks the exit up whatever `config` holds. `NewContext` at such an exit takes a `locale`.
- **`page.evaluate` is isolated.** It cannot read globals the page defined. Use `main_world_eval=True` and prefix the script with `mw:`. Without the option, a `mw:` evaluate fails with "Main world evaluation is disabled". `evaluate_handle("mw:...")` returns a node of the page's document (detached or in a closed shadow root too) as an isolated-world handle and a primitive as a value; it refuses any other object, a symbol, and a node of another document (an iframe's).
- **Leave the viewport alone.** When the window size is spoofed, new pages default to `no_viewport=True`; forcing a `viewport` asks the window to resize to something the identity does not claim. The viewport `NewContext` passes leaves room for the window's frame inside `screen.availWidth`/`availHeight`; one you pass yourself is not checked ([`context-window-fits-available-screen`](ci/tribal-rules.yml)).
- **The OS counts clicks and repeats keys.** A press's `detail` follows the identity's OS, not `click_count`: presses count up only when quick and in place (`dblclick` is). A key held with `keyboard.down` repeats until `keyboard.up`, with that OS's delay and interval ([docs/input-dispatch.md](docs/input-dispatch.md#click-count)).
- **A headful window must fit the monitor, and on macOS the visible frame.** A portrait or square monitor shrinks no screen; a landscape one shrinks the claimed screen only when the result is landscape and at least 1024 wide. Otherwise the screen keeps its size and only the window is fitted (`claimed-screen-keeps-a-desktop-size`). A caller's `screen` bound shrinks it to any shape. A drawn window is shrunk to fit, and one a preset or `fingerprint=` leaves unset is filled to fit (left unset on an axis that cannot hold a pinned `window.inner*`); a pinned `window.outerHeight` taller than the space between the menu bar and the Dock raises `ValueError`, because macOS would shrink the window and move it to the top of that space (#514). Run headless, or pass a smaller `screen` and window. With a `screen.*` or `window.*` key in `config`, the drawn window and available screen are fitted to the claimed screen and no value you set changes; the monitor shrinks neither your screen nor a drawn window, so one it cannot hold still raises `ValueError`.
- **A launch claims a standard monitor, and the host's colour scheme.** `cssMedia:colorGamut` is `srgb` and `cssMedia:dynamicRange` `standard` for every identity, `screen:orientation` follows the screen's shape, and `prefers-color-scheme` is the host's. An identity of another OS than the host's also claims that OS's HEVC (`mediaCapabilities:*`); one of the host's own keeps the real decoder. Each `NewContext` context answers HEVC by its own OS in the same way (`window.setHevcSupport`); a browser reached with `connect` sends nothing, so its contexts answer as the launch does. A key the caller sets is kept ([`launchers-claim-a-standard-monitor`, `colour-scheme-follows-the-host`, `hevc-is-claimed-only-for-another-os`](ci/tribal-rules.yml)).
- **`is_mobile` is ignored** (with a warning). Camoufox has desktop identities only.
- **Persistent contexts** need `persistent_context=True` and `user_data_dir`, and cannot be served by `launch_server`.
- **`headless="virtual"`** needs Linux, `Xvfb` and `setpriv` from util-linux (`CannotFindXvfb`, `VirtualDisplayNotSupported` otherwise). Xvfb has no GPU, so canvas and WebGL render in software and the identity reports `llvmpipe`.
- **WSLg mounts `/tmp/.X11-unix` read-only.** `headless="virtual"` works there: Xvfb listens on its abstract socket only, on a free number from :99 to :199, so WSLg's `:0` stays reachable. A client that starts in another network namespace cannot reach that display. `headless="virtual-gpu"` raises `CannotExecuteXorg` there, once it has selected a GPU (`NoGpuFound` comes first) ([`displayfd-not-lockfile-scan`](ci/tribal-rules.yml)).
- **`headless="virtual-gpu"`** renders on one GPU, named by `gpu=` or `CAMOUFOX_GPU` (a PCI address is the stable choice); several GPUs and no selector raise `AmbiguousGpuSelection`. Without root it needs Xorg.wrap allowed to start Xorg as root for any user, and the card's config in `/etc/X11`; `python -m camoufox gpu-setup <gpu> | sudo sh` does both, and every failure that setup would fix ends with that command. A browser that does not render on the card raises `GpuSoftwareFallback` (`require_gpu=False` warns). Every error is a `VirtualDisplayError`. `gpu` and `require_gpu` are not `launch_options()` arguments.
- **`headless=True` on Linux draws on the host's GPU**, which an identity on the host's OS claims. A card named by `gpu=` or `CAMOUFOX_GPU` is honoured and fails the launch when it is not there or this user cannot open it; `CAMOUFOX_GPU` does so with `os="windows"` and where there is no `/dev/dri` too. With none named it is the only GPU, else the boot card, and only where that makes the claims no worse: a card this user cannot open, whose GPU probe fails, or whose GPU the identity cannot claim, is not named, and WebGL is the display's, or `llvmpipe` without one. An identity of another OS gets the card unprobed; where its driver does not work headless, an empty `CAMOU_HEADLESS_RENDER_NODE` restores software. A named card that draws in software is a `LeakWarning` where the launch probes. Several GPUs and no boot card name none, with a warning; a GPU that is not on PCI (Raspberry Pi) counts as none. The name goes in `CAMOU_HEADLESS_RENDER_NODE`; a value the caller set there wins over `CAMOUFOX_GPU`, an empty one is software, and beside a `gpu=` that is another card it raises `ValueError` ([`headless-linux-draws-on-the-boot-card`](ci/tribal-rules.yml)).
- **`os` values are lowercase** `windows`, `macos`, `linux`; anything else raises `InvalidOS`.
- **`InvalidIP`** is raised when the public-IP or proxy exit-IP lookup fails, or when `webrtc_ip` is not a valid IPv4/IPv6 address. Pass `webrtc_ip`, `timezone_id`, `locale` and `geolocation` to `NewContext` to skip the lookup.
- **`InvalidProxy`** means the proxy `server` string could not be parsed.
- **`UnknownIPLocation`**: the IP is not in the GeoIP database; pass `locale` and set coordinates another way.
- **Version ceilings:** Python below 3.15; Playwright below 1.63; Node.js 22.15 or newer.
- **Each package release is paired with one browser build.** `camoufox set` overrides it (with a warning at launch), the `browser` option overrides it for one launch, and `camoufox set --release` restores it.
- **`browser` and `executable_path` are exclusive**: passing `browser` with `executable_path`, or while `CAMOUFOX_EXECUTABLE_PATH` is set, raises `ValueError`.
- **Canvas is not noised on the host's OS**: the identity claims the host's GPU or software renderer (`llvmpipe` on Linux), and the canvas hash is stable per machine. An identity on another OS, or claiming a GPU that is not the host's (`webgl_config`, a preset's GPU, or a host GPU fpgen never recorded; naming the host's own GPU is not covered while `canvas_noise` is unset), gets `privacy.resistFingerprinting`'s random canvas readback (as in LibreWolf), with a `LeakWarning`; `canvas_noise=True`/`False` forces it. It is per browser: contexts of a browser without it claim the host's OS and GPU, and `NewContext` raises for another OS or GPU.
- **With no real desktop, a Linux identity looks like Ubuntu GNOME, and a Windows one on a Linux host like Windows.** `headless=True`, `"virtual"` and `"virtual-gpu"` set `ui.*` prefs (system colours, drag threshold, scrollbar-track click); a Windows identity gets Windows 11's or Windows 10's by its fonts, and a Windows host answers its own, headless too. A macOS identity gets none. A pref you set wins, and a headful launch keeps the host's theme. The look belongs to the launch, so a context of another OS on it reads the same colours. `font: caption` and `system-ui` are not the launch's look but follow each context's font list: `Ubuntu Sans` where it names it, else `Ubuntu` (#896) ([`gnome-look-only-without-a-desktop`](ci/tribal-rules.yml)).
- **A Windows launch on another host is Windows for every context.** The Windows CRT math, the Windows keyboard (GTK only: on a macOS host just the editor caret style), the behaviour prefs and the scrollbars (docs/HOST-PARITY.md) are prefs and launch config, so they belong to the browser, not the context. A `macos` or `linux` context on that browser has them too; a Windows context on a browser launched as macOS or Linux has the host's. `NewContext` does not refuse either, because a launch without `os` draws its OS, and the refusal would depend on that draw. To mix OSes, pass `os` at launch for the one whose behaviour matters, or use one browser per OS. `-moz-osx-font-smoothing` and its `-webkit-font-smoothing` alias are a launch pref too, on any host: present in every context of a `macos` launch and absent from every context of another (#884). The default monospace size and the Thai minimum size are launch prefs in the same way: 13px and 10px for a `windows` or `macos` launch, 12px and 13px for a `linux` one, in every context (#899).
- **A context claims its browser's CPU architecture.** `general.cpu_identity` is a launch pref, so every context computes canvas, audio, Opus, wasm and NaNs as the launch's CPU. `NewContext` draws a GPU that fits that architecture (`sample_webgl_for_screen(cpu=)`), and, with no `os`, an OS that CPU runs (`webgl.draw_os_for_cpu`). It raises `ValueError` when no recorded GPU fits, or when a `preset` or `webgl_config` claims the other architecture, whatever `canvas_noise` is. An x86 browser gives a macOS context an Intel Mac (#463). fpgen records no ARM GPU for Windows (0 of 11) or Linux (0 of 15), so a browser launched as an Apple Silicon Mac refuses Windows and Linux contexts. A `canvas_noise=True` launch without `os` can draw an ARM Mac (10 of 60 on an arm64 Mac host) and then refuses them too; to mix OSes, pass `os` at launch.
- **A context claims its browser's core count.** On a browser from `Camoufox`/`NewBrowser` (goapi `Launch`), `NewContext` gives every context the launch's `navigator.hardwareConcurrency`, or the next lower count its machine has (a preset's count is replaced, a count in `generate_context_fingerprint`'s `config_overrides` wins). A browser reached with `connect` keeps each context's draw. An Apple Silicon Mac claims at least 8, and a launch of one on a smaller host prints a `LeakWarning`.
- **A context of its browser's OS claims its browser's fonts.** On a browser from `Camoufox`/`NewBrowser` (goapi `Launch`), `NewContext` gives an identity of the launch's OS, a preset's too, the launch's font list, and on Linux its voices, because the browser loads no other family. A context of another OS draws its own list, and part of it may not render. A browser reached with `connect` keeps each context's draw ([`font-lists-are-recorded-whole`](ci/tribal-rules.yml)).
- **A Windows identity on an arm64 host: the NaN sign is narrowed, not closed**; see docs/HOST-PARITY.md.
- **uBlock Origin is off by default.** Stock Firefox has no ad blocker, and a page can see one (an ad network's script is blocked, or replaced by uBlock Origin's stand-in). `ublock=True` (TypeScript: `ublock: true`, goapi: `WithUBlock()`) loads the copy the browser bundles; without it ads and trackers load. `exclude_addons` has no effect without `ublock`. The decision is `ublock-is-opt-in` in `ci/tribal-rules.yml`.
- **A launch with `ublock=True` holds page requests until uBlock Origin has its filter lists.** A launch has a fresh profile, so this happens on every such launch. A release bundles uBO's compiled lists (its selfie, `addons/UBO/camoufox-seed/`), which load within a second or so. A build without them compiles the lists: seconds, and longer on a small machine (measured on a hosted two-vCPU Linux runner: a median 6.8 s). The decision is `ubo-lists-pinned-to-bundled` in `ci/tribal-rules.yml`.
- **A launch with `ublock=True` can drop a page's CSP violation reports.** uBlock Origin sets `no-csp-reports` for every host on Firefox, so a `report-uri` request reaches the server only when it goes out before uBO knows the tab; the page's `securitypolicyviolation` event still fires. A launch without `ublock` delivers them. The decision is `ubo-drops-page-csp-reports` in `ci/tribal-rules.yml`.
- **A launch on the host's own OS has only the host's fonts, in every context.** The bundled fonts of other OSes are inactive in a launch whose OS is the host's (`font-hijacker.patch` on Windows, `camouNativeIdentity` on macOS), so a context of another OS in such a launch draws only the host's families that its list admits, and its generics resolve within that list. A list with one installed family measures every name and generic as that family (`docs/fonts-gating.md`, "A context of another OS in a host-OS launch"). Such a context exists only in a `canvas_noise=True` launch, because `NewContext` raises `ValueError` for another OS otherwise.
