@AGENTS.md

## Fork notes (lang315/camoufox)

The repository rules are in `AGENTS.md`. Everything below is specific to this fork.

### Building

The build system is designed for **Linux**, and `browser/multibuild.py` cross-compiles
Windows from it. **macOS is not cross-compiled** — `.github/workflows/build.yml`
runs the macOS legs natively on `macos-26` runners, because FF150 hard-requires
the macOS 26 SDK (`mac_sdk_min_version()` is 26.5 and `widget/cocoa/nsCocoaWindow.mm`
uses `NSGlassEffectView`; a macos-15 runner fails with `use of undeclared
identifier 'NSGlassEffectView'`). That SDK is universal, so the macOS x86_64 leg
cross-compiles on the arm64 runner. `make -C browser setup-macos-sdk` downloads the SDK only
when the host is not Darwin. (`browser/scripts/install-deps.sh` covers macOS/Linux host
dependencies for local `make -C browser dir` + bootstrap experimentation.)

**Dispatch a build rather than building locally.** `gh workflow run build.yml
--repo <fork> -f build_target=macos-arm64` (targets: `full`, `linux-x86_64`,
`linux-arm64`, `windows-x86_64`, `windows-i686`, `macos-x86_64`,
`macos-arm64`) uploads `CamoufoxBuilds-<target>-<arch>` with a 14-day retention,
fetched with `gh run download <run-id> -n <name>`. Before dispatching, check
whether an existing run already covers the commit you care about: a run whose
diff against yours touches nothing the `resolve` step of `.github/workflows/tests.yml`
matches (`browser/patches/`, `browser/additions/`, `browser/settings/`,
`browser/assets/`, `browser/scripts/`, `browser/bundle/fontconfig/`,
`browser/upstream.sh`, `browser/Makefile`, `browser/multibuild.py`) is the same browser.
A cold macOS leg is ~2h.

**The launchers install this fork's browser by default.** `python/src/camoufox/repos.yml` defaults to
`lang315/camoufox` alone. A platform with no package in any of its releases gets `MissingRelease`,
by design, because a second repo in that entry would install upstream's unpatched browser there. A
platform the newest release leaves out gets the newest release that has it.

**The fork keeps its launchers; upstream moved its own to camoucore.** Since daijro/camoufox#1149,
upstream's launcher fixes land in CamouBrowser/camoucore. An upstream sync starts with
`python3 -m ci.upstream_sync <commit>`, which rewrites upstream's new name for the browser to
the fork's (`fork-keeps-the-camoufox-name`). It leaves out the camoucore
wiring and ports camoucore's launcher fixes by hand: `fork-keeps-its-launchers` in `ci/tribal-rules.yml`
lists what stays out and checks for it.

**Releasing a fork build is manual.** `release.yml` runs only on `daijro/camoufox`.
Dispatch `build.yml` from `main` for each target the release carries (`windows-x86_64` and
`linux-x86_64`; macOS is on hold, #822), download the artifacts, then
`gh release create v<version>-<release>-fork.<n> --target <main sha>` with the
packages attached. `build.yml` runs only when dispatched, so creating that tag
starts no build (#203). Before creating it, run the patch guards on each build
(`gh workflow run e2e.yml --repo <fork> -f run_id=<build> -f probe=patch_guard.py`,
#416): `tests.yml` runs them on Linux only. On a hosted macOS runner
`stock-gpu-parity` stays red by design, because the runner's GPU reads `Apple Inc.`
where fpgen recorded `Apple`, and `gfx-probes-packaged` stays red as SETUP-INVALID when the
runner's native GL is refused to stock Firefox's bare launch too (`FEATURE_FAILURE_CGL_FBO`).
Last, add uBlock Origin's selfie to each package, so that a launch with `ublock=True` does not compile
its filter lists (`ubo-lists-pinned-to-bundled`): only a Linux build can generate it,
so take `bin/addons/UBO/camoufox-seed/` from the `camoufox-dist` artifact of the Tests run on
the same commit, and run `python3 browser/scripts/fetch-ubo.py inject <package.zip> <camoufox-seed>`
on each package. A package without it works, and compiles its lists on every such launch. A macOS job that gets no `macos-26` runner is
cancelled after 15 minutes with no step run; dispatch it again, it is not a code
failure.

### Record every bug fix in `docs/bug-fixes.md`

A PR that fixes a bug adds an entry to [`docs/bug-fixes.md`](docs/bug-fixes.md) in
the same PR, newest first. The entry gives:

- the symptom as first seen;
- the root cause, with the code that causes it;
- the fix, and any alternative that was tried and failed;
- the red-to-green evidence;
- what misled the investigation.

Read the file before investigating a bug: a symptom seen before has its cause
and its traps written down there. A settled decision still goes in
`ci/tribal-rules.yml`, and the entry links to it.

### Patches: hand-written hunks

Edit the tree and regenerate the patch, as `AGENTS.md` says. The one exception is a
merge conflict inside a `.patch` file, as in an upstream sync, where you write the
hunk by hand: balance its context lines and dry-run it as described here
(`fork-hand-writes-hunks-only-for-conflicts` in `ci/tribal-rules.yml`).

**Balance the context lines in every hunk you hand-write.** GNU `patch` (what
`browser/scripts/patch.py` shells out to) charges the *difference* between leading and trailing
context against a max-2 fuzz budget, so a hunk with 7 leading and 1 trailing context line
is REJECTED even at the exactly correct line of a pristine file. Verified with a minimal
repro: same file, same position, 7/1 fails with `Hunk #1 FAILED`, 7/7 applies cleanly.
This cost one ~1h20m build (run 33245117873, `.rej` on `gfxPlatformFontList.cpp`).

`git apply --check` is **not** a valid pre-flight here — it accepts hunks GNU patch
rejects (also verified). Dry-run with the invocation the build actually uses, from
the Firefox tree (`browser/camoufox-<version>-<release>/`):

```bash
patch -p1 --forward -l --binary --dry-run < ../patches/your.patch
```

`make -C browser workspace ./patches/x.patch` is unsafe when a LATER patch also edits that patch's files (e.g. `font-list-spoofing.patch`): it wrongly reports the patch as "not applied", moves the `first-checkpoint` tag onto the full stack, and re-applies with fuzz, duplicating hunks. Rebuild the tree at the patch's own position instead — reset to `unpatched`, apply patches 1..N in `browser/scripts/patch.py`'s order, checkpoint, then edit — and prove the baseline by regenerating the unedited patch byte-for-byte before editing (#131).

### Testing additions

- **`browser/tests/build-tester/`** — the raw binary directly, bypassing the Python package:
  eight fingerprint profiles, injected via `generate_context_fingerprint` +
  `addInitScript` and `CAMOU_CONFIG`. **This is the anti-detect suite** — run it
  when changing patches, C++, or the JS browser layer.
  ```bash
  cd browser/tests/build-tester && ./run_tests.sh /path/to/camoufox-binary
  # or, what CI runs:
  python3 -m ci.run_build_tester --binary /path/to/camoufox-bin
  ```
  build-tester runs **headful** (#195): `scripts/runner.py` refuses to start on
  Linux without a `DISPLAY`, `run_tests.sh` borrows one from `xvfb` and exits
  with an error when `xvfb-run` is missing, and CI runs it under `xvfb-run`.
  A WebGL check that finds no WebGL fails; it used to pass on "WebGL not
  available", which scored a run without a GL context as green (issue #75).
- **`browser/tests/playwright/patches/`** — one standalone guard per shipped spoofing behaviour
  (isolated evaluate, trusted events, fonts, input dispatch, touchscreen).
  The most direct evidence a Firefox bump did not neuter a patch that still
  *applies* cleanly.
  ```bash
  python3 -m ci.run_patch_guards --binary /path/to/camoufox-bin
  ```
  The runner works on Linux, macOS and Windows. Fifteen guards are Linux-only by
  subject (`ipv4-only-network`, `webgl-live-state`, `webgl-renderer-pair`,
  `occluded-window-active`, `pointer-lock-offscreen`,
  `virtual-display-window-visible`, `driven-drag-gtk`, `headless-software-webgl`, `css-device-size-fractional`,
  `startup-size-frame-extents`, `emoji-fallback-font-faces`, `headless-claimed-screen`,
  `home-directory-hidden`, `gnome-window-frame-headless`, `font-alias-allowlist`); `windows-bundled-font-table` runs on Windows only; `system-font-alias-stall` does not run on macOS, `windows-keyboard`,
  `timezone-local-time` and `download-options-legacy-interceptor` not on Windows, and `ubo-seeded-start`
  and `extension-startup-gc` on neither. On those platforms
  they are reported as "not applicable" with the reason, never as passes. No hosted
  Windows or macOS display fits a macOS identity, so there `driven-wheel-notches-macos`
  is not applicable and the five guards in `DRAWS_MACOS` run without their macOS
  identity (`CAMOUFOX_GUARD_SKIP_OS`, logged with the reason). On Linux a
  missing prerequisite fails. `stock-gpu-parity` fails on a host whose hardware GPU
  fpgen did not record, with that reason (the launcher's `plan_rendering` rule).
- **Playwright** — upstream playwright-python, fetched fresh at the tag
  `ci/versions.py` resolves for the browser, with `ci/skiplist.yml` applied and
  `browser/tests/playwright/camoufox/` overlaid. This is the automation-contract check, not the
  stealth check. It runs **isolated-world first** (what users ship) and re-runs
  only the failures with isolation off; those are counted and named as
  main-world fallbacks rather than hidden, so the size of the isolated-world
  gap is visible per run.
  ```bash
  make -C browser tests     # or: python3 -m ci.run_playwright --binary ...
  ```
- **`smoke.yml`** — dispatch-only, never on a PR; runs against an existing build:
  `gh workflow run smoke.yml --repo <fork> -f run_id=<build run id>` (the run must
  hold `CamoufoxBuilds-linux-x86_64`). The font arms and the Playwright 1.55 video
  guard live here.
- **`browser/tests/native/`** — leaks, context lifetime, and the repo's own conventions.
- **`e2e/`** — user journeys through the package, bare Playwright and goapi,
  against local pages (`live` marker: real sites, dispatch only). Expectations
  come from quoted docs, Playwright's own Firefox, or coherence rules with a
  negative control; filed findings are in `e2e/known.py`, scoped per host.
  ```bash
  python3 -m ci.run_e2e --binary /path/to/camoufox-bin      # what CI runs
  gh workflow run e2e.yml --repo <fork> -f release=<tag>    # Linux/macOS/Windows
  gh workflow run e2e.yml --repo <fork> -f run_id=<build> -f k=fifty_contexts -f mozlog=true
  ```
  `mozlog=true` uploads a `MOZ_LOG` capture (`mozlog-<target>`) of the
  fingerprint and fifty-contexts journeys (#171). `e2e/probes/` holds one-off
  measurements, not collected by pytest: `emoji_timing.py` is #165's and
  `other_names_stall.py` is #253's,
  `headless_context_outer_width.py` is #788's; `patch_guard.py` runs the three patch-guard
  groups on the build (#416). Run one by hand against a binary, or on all
  three OSes with `gh workflow run e2e.yml --repo <fork> -f run_id=<build> -f probe=other_names_stall.py`
  (a probe that takes `--zip`).
  `e2e.yml` runs only the legs the build or release holds, and fails when it holds none.
  Every leg also runs the observer and goapi gates (`ci.run_observer`, `ci.run_goapi`) before the journeys, so
  macOS and Windows get the coverage `tests.yml` gives Linux (#310; the Windows goapi gate pins a Windows identity with
  `CAMOUFOX_TEST_OS`: without it 2 of 12 gates had a page that did not load in time, cause not known, #345); a dispatch with `probe` or `k` leaves them out.
- **The suites isolate the launcher cache** (TypeScript #269, Python #280, native #489) and
  fail before any test if a cache path escapes the temp root. On macOS a launched
  browser still creates an empty `~/Library/Caches/camoufox` by itself, so check
  the file count, not whether the directory exists.

## Agent skills

### Issue tracker

GitHub Issues on `lang315/camoufox`, with `--repo lang315/camoufox` on every `gh` call. See `docs/agents/issue-tracker.md`.

### Triage labels

The five default labels, `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human` and `wontfix`, each named after its role. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: a root `GLOSSARY.md`, with `ci/tribal-rules.yml` as the decision record. See `docs/agents/domain.md`.

## Verifying spoofing claims

Read these before asserting that a spoof is safe, complete or unreachable. Code
and workflow comments cite them by number. The measurements and incidents behind
each one are in [`docs/spoof-verification.md`](docs/spoof-verification.md); read
the matching section when you apply a lesson.

**1. Never assert a safety bound you have not read the code for.** The font allow
list matches family names, not where a font came from, so a list holding all three
OSes' names keeps the host's real fonts alive on native Windows and macOS. What a
package bundles differs per target: read its `--fonts` line in `browser/Makefile`.

**2. "Unreachable" is a claim about all paths.** Enumerate the callers before
declaring a path dead: checking `FontFace::Load()` alone once missed the CSS
`@font-face` path, which enters through `FontFaceSet::InsertRuleFontFace`.

**3. A guard only answers the question it was asked.** A Linux-only measurement is
not evidence about Windows or macOS when a spoof is host- or platform-sensitive,
and a probe by family name never exercises codepoint fallback. State what a guard
cannot see next to what it proves.

**4. A reference is only a control if it is guaranteed to differ.** One that can equal
the value under test proves nothing. A cross-thread,
cross-process, cross-world or cross-context reference is not a control unless
something establishes that the two sides are comparable; the client library's
version is part of that. Before trusting a red or a green, state what would
produce it wrongly and show that did not happen.

**5. The per-context font gate fails open.** `CamouIsFontAllowed` allows every
family when the context id is 0, and each hop that resolves the id fails silently
to 0. A misresolved context loses only its own per-context list, because the live
lookup sites ask `MaskedFontListBlocks` first (measured on codepoint fallback, read
elsewhere); the four that do not are chrome-only, or dormant while
`gfx.e10s.font-list.shared` is true. Before calling a fail-open gate a
leak, enumerate the gates above it and which one asks first. Read a refusal from
the browser's fallback and gate lines, never from pixels: a missing glyph is a
hexbox. Full text: [`docs/fonts-gating.md`](docs/fonts-gating.md).

**6. Read the state back before you name it.** Check everything you put in a commit
message, an issue or a PR body (a sha, an output tail, a run list) against the actual
state, not your memory of it: that takes seconds, and this repo's feedback loops take
40-95 minutes.

**7. A platform subclass can answer above the base-class gate.** When a gate lives
in a base class, grep every platform subclass (`gfxFcPlatformFontList`,
`gfxDWriteFontList`, `gfxMacPlatformFontList`) for an early return or a
process-global cache on the same lookup before calling the gate complete.

**8. Measure the font universe that ships, not the one the runner has.** Set
`FONTCONFIG_FILE` the way `python/src/camoufox/utils.py:_generate_fontconfig` does,
say which font universe a font measurement was taken in, and check that it is the one
the product ships. The smoke guard pins
the Linux conf, while a shipped session picks the conf by the spoofed OS: say so with
any result taken from it.

**9. A log is not a measurement until you know which binary produced it.** Resolve
every run id to its build and that build's branch before quoting it. Say whether a
control makes the probe or the binaries comparable. Grep the arms you did not
change. Name the launcher too, because its prefs change the font universe.

*Corollary, about guards.* In a long single-step guard, register a failing check
(`tripwires.append`, triaged at the end of the step) and never assert in place: an
inline assert ends the step and erases the readings of every arm below it. Look for
this whenever you add a check.

**Font read paths: what is gated, measured, or still open.** The ledger — what
PR #84, PR #93, round 3 and #131 closed, whether by measurement or by reading,
and what is still ungated — is [`docs/fonts-gating.md`](docs/fonts-gating.md).
Read it before assuming a font change is complete. One rule from it applies to
every log: `CAMOU-FL default-unfiltered` fires only on fail-open, so **zero is
the healthy count** and a non-zero one is a finding.

## Constraints when editing this repo

- The `browser/camoufox-*/` source directory is regenerated — persist changes as patches, never as edits committed to that tree.
- Keep the `browser/Makefile` diff clean against `main` unless a change genuinely belongs there — dependency setup lives in `browser/scripts/install-deps.sh`, not the Makefile.
- In this fork, report dead code you find and leave it in place, although `AGENTS.md` says to
  delete it: each deletion in shared code is one more conflict in the next upstream sync.
  Remove only what your own change orphaned (`fork-reports-dead-code` in
  `ci/tribal-rules.yml`).
- Every PR must be tied to a GitHub issue and pass the full pipeline (see `CONTRIBUTING.md` and `ci/README.md`).
- `gh` here resolves to upstream `daijro/camoufox` and 403s on writes: pass
  `--repo lang315/camoufox` on every call.
- This fork has no branch protection and no auto-merge, whatever the repo's docs
  say about a required check: `gh pr merge --auto` merges at once. Wait for `All tests passed` on the
  PR head, then merge without `--auto`.
- `gh run view --log` truncates long (smoke) logs with no marker; read a job with
  `gh api --allow-escape-sequences repos/<fork>/actions/jobs/<job-id>/logs`.
- On any repo but `daijro/camoufox`, `tests.yml` always builds, never fetches.
  The browser cache is keyed on compiled inputs only (`ci/browser_inputs.py`), so a
  change that misses them, Juggler JS included, restores main's browser in ~1 min.
- NEVER poll a backgrounded job (`sleep`/`ps`/`pgrep`/`top`) — do other work or end your reply and you will be woken with its output.
- Clean up after every PR, feature or CI run you finish: delete what you created and
  no longer use — build outputs and browser profiles in your scratchpad, git worktrees
  and `.ci-work` copies, downloaded or built zips and binaries — and stop the test
  browsers you started. Keep only what a live process, an open PR or another
  session's run still needs, never delete another session's files, and say in the
  PR body or report what you removed. This covers the local machine; files on a
  shared remote build host need its owner's approval. Stale build outputs once left
  the development machine with 12G of disk free.
