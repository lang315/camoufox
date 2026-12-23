# The test pipeline

Everything that runs a suite against Camoufox. The same definition runs on a
pull request, on a push to `main`, before every release (through
`release.yml`), and for any caller of the `workflow_call` trigger that wants a
specific browser version, so there is one meaning of "the tests pass". Every job can be run locally
([Running a piece by hand](#running-a-piece-by-hand)).

```
resolve ── static ─────────────── lint, tribal rules, skiplist, self-tests  (seconds)
             ├─ typescript ────── type check, lint, vitest, golden parity
             ├─ conformance ───── goapi's launch plans against the same goldens
             └─ pythonlib ─────── the package's own tests                   (a minute)
                  └─ build or fetch ─┬─ patch guards × 3 + skiplist audit
                                     ├─ build-tester ─────── 8 fingerprint profiles
                                     ├─ e2e ──────────────── user journeys, 3 entry points (e2e/)
                                     ├─ typescript-browser ─ the npm launcher end to end
                                     ├─ goapi ────────────── the Go launcher end to end
                                     ├─ install ──────────── packed packages: fetch, launch, click, type
                                     └─ once guards and build-tester pass:
                                          ├─ playwright × 6 shards   (upstream suite + our own)
                                          ├─ native ───────── leaks, contexts, crash recovery
                                          ├─ sundial ──────── stealth grade
                                          └─ growth × 2 shards  memory growth
                                  │
                               summary ──► one comment on the PR ──► gate: "All tests passed"
```

A push to `main` whose tree a passing pull request run already tested (nothing
else merged in between) runs none of that again. `resolve` finds the run
(`ci.carry`), `carry-browser` takes over the browser it tested, `sundial` runs
against it, since a pull request from a fork has no credential for it, and
`summary` reports the carried results with this run's grade, the newest of each
from every attempt of the run (`ci.carry --results`). Each pull request
run records the tree it tested as a `tested-tree-<tree>` artifact. A push that
lands any other tree, or whose run's browser has expired (three days), is tested
in full.

## Jobs

| Job | Runner | What it proves |
|---|---|---|
| `static` | `ci.run_native --subset rules`, `pytest ci/tests`, `browser/scripts/check-input-dispatch.py` | Settled decisions still hold, the skiplist is valid, input goes through one chokepoint, the pipeline reports honestly |
| `pythonlib` | `ci.run_pythonlib` | `python/`'s own tests |
| `typescript` | `ci.run_typescript` | Type check, lint, vitest, byte-for-byte parity with `python/` |
| `conformance` | `ci.run_conformance` | goapi's launch plan for every scenario of the launch goldens (`ci/golden/launch_golden.py`), against Python's, key by key: config, prefs, environment, arguments, the warning count and whether it fails. Every difference must be listed in `ci/conformance-diffs.yml` with the issue that closes it, or the tribal rule that makes it deliberate; an unlisted difference fails, and so does an entry that no longer differs. Linux only, as the goldens are |
| `install` | `ci.run_install` | The packed packages install into clean environments, fetch a real browser, and launch it and the browser under test through the installed package: the User-Agent claims the launched Firefox, the page and the request agree on it, the bundled fonts render, and a click and typed text reach the page as trusted events |
| `build` / `fetch-browser` | `ci.run_prepare`, `ci.run_build` | The browser under test: built and packaged from this branch by the command a release's build runs, or the published release built from the same sources. The artifact carries its own SHA-256, which every job that downloads it checks before unpacking (`ci/dist_digest.py`); a short download fails there and is not downloaded again |
| `preflight` | `ci.run_prepare`, `ci.run_build --preflight` | Each target only a release builds (linux arm64, windows x86_64 and i686, macos x86_64 and arm64) configures, passes the export tiers, and compiles every source file a patch or an addition touches ([below](#what-a-release-builds)) |
| `patch-guards` | `ci.run_patch_guards --group spoofing\|automation\|parity`, `ci.run_skiplist_audit` | One guard per shipped behaviour ([`browser/tests/playwright/`](../browser/tests/playwright/README.md)); every skiplist entry still fails |
| `build-tester` | `ci.run_build_tester` | The raw binary against the anti-detect checks ([README](../browser/tests/build-tester/README.md)) |
| `typescript-browser` | `ci.run_typescript --browser` | The npm launcher against a real browser |
| `goapi` | `ci.run_goapi` | The Go launcher against a real browser. `goapi.yml` runs the package without one, where those tests skip; here `CAMOUFOX_BIN` is set and a test that finds no browser fails. `e2e.yml` runs it on every leg too (#310), prints how long each Launch, NewContext and NewPage took, and uploads every launched browser's output as `goapi-logs-<target>` when the gate fails (#454) |
| `observer` | `ci.run_observer` | The tracking observer's scripts (`browser/tests/build-tester/observer/test_*.py`), one process each; a missing browser or `marionette_driver` fails the gate. A part a script prints as `NOT APPLICABLE:` is recorded as that. `e2e.yml` runs it on every leg too (#310) |
| `playwright` | `ci.run_playwright --shard i/6` | Upstream playwright-python's suite, plus [`browser/tests/playwright/camoufox/`](../browser/tests/playwright/camoufox/README.md) |
| `native` | `ci.run_native --subset browser` | Leaks, context isolation, crash recovery ([below](#camoufoxs-own-suite)) |
| `growth` | `ci.run_native --subset growth --shard i/2` | Memory growth, in two shards |
| `carry-browser` | | A carried push to `main`: the pull request run's browser, cached for `main` when it was built, its recorded digest checked and relayed |
| `sundial` | `ci.run_sundial` | The stealth grade ([below](#stealth-grade)) |
| `summary` | `ci.summarize` | Folds every result into one table and a pull request comment. Each result artifact's name ends with the attempt (`results-<job>-attempt<N>`), because the download keeps one artifact per name, so a re-run job's result reaches the summary and replaces the first attempt's |
| `gate` | | The required check, **`All tests passed`** |

## Which browser, which suite

`ci/versions.py` answers both, and every entry point uses it:

| Question | Answer |
|---|---|
| Browser | `browser/upstream.sh`, or the version a caller passes |
| Suite | The newest released playwright-python tag whose pinned Firefox is not ahead of that browser, and which is below the Playwright ceiling in `python/pyproject.toml` |

Playwright trails Firefox and skips versions, so the suite's Firefox is often a
release or two behind the browser. That is the normal case; the summary says
which rule picked the tag. The ceiling exists because `camoufox.server` imports
a private Playwright API and every Playwright minor may change Juggler. A tag
without a `browsers.json` is skipped; any other failed request uses the built-in
table of pins and logs the error. No suite below the ceiling fails the resolve.

```bash
python3 -m ci.versions --json
python3 -m ci.versions --browser-version 153.0.4 --json
```

Only suite selection follows `--browser-version`; the build always reads
`upstream.sh`. `--check-upstream`, which the workflow passes, refuses a version
the branch does not pin, so an old browser is never judged against a new suite.
An upgrade to a new Firefox is therefore a branch that edits `upstream.sh`.

## The Playwright suite

Upstream playwright-python at the resolved tag, fetched fresh every run and run
unmodified. `ci/pw_camoufox_plugin.py` adapts the environment around it, and
`ci/suite.py` overlays [`browser/tests/playwright/camoufox/`](../browser/tests/playwright/camoufox/README.md).
Why there is no vendored copy: [`browser/tests/playwright/README.md`](../browser/tests/playwright/README.md#why-there-is-no-vendored-suite).

`ci/run_playwright.py` names its targets explicitly, so nothing is left out
silently:

| Targets | How they run |
|---|---|
| `tests/async/`, `tests/sync/` | One pytest process |
| `tests/common/`, `tests/test_reference_count_async.py` | Their own process: they start their own event loop |
| `tests/test_installation.py` | Excluded, with a reason |

`unclaimed()` fails the run if upstream adds a test path that is neither in
`TARGETS` nor in `EXCLUDED`.

### Isolated world first

Camoufox ships with Playwright's code in an isolated world, but upstream's tests
assume the main world (they read globals their own page scripts defined). Each
group therefore runs in up to three passes:

| Pass | `CI_WORLD` | What it establishes |
|---|---|---|
| 1 | `isolated` | The browser as users run it |
| 2 | `main` | The pass-1 failures again, isolation off |
| 3 | `main` | What failed in both, once more; normally empty |

A test that passes only in pass 2 is a **main-world fallback**: it counts as a
pass, and the summary reports `main_world_fallback_count`. That number is the
isolated-world conformance gap; a jump means the isolation boundary moved. Both
rerun passes run only when the failure set is non-empty, because pytest's
`--last-failed` with nothing to filter reruns the whole group.

Pass 1 is cost-bounded: a 90 s per-test timeout, and upstream's own reruns off
(`CI=""`, because upstream's conftest overrides `--reruns`).

Some modules **hang** rather than fail under isolation. A Playwright feature
that works by replacing a page global, such as `route_web_socket` (which
replaces `window.WebSocket`) or a binding the page calls, lands in the isolated
world, so anything the page itself does never reaches it. In the sync API no
timeout can stop such a hang cleanly. Those modules are listed in
`ISOLATION_HANGS` in `ci/run_playwright.py` and run directly in the main world,
counted as fallbacks. The `route_web_socket` gap is real for users too:
[#775](https://github.com/daijro/camoufox/issues/775).

### The skiplist

[`ci/skiplist.yml`](skiplist.yml) deselects the upstream tests Camoufox fails on
purpose, each with a reason (`ci/summarize.py` rejects an entry without one).
A reason is not evidence, so `ci/run_skiplist_audit.py` runs every entry in the
main world with the skiplist off and **fails the build if a skipped test
passes**. An entry whose test passes or fails with machine speed names, in
`checked_by`, the patch guard that checks its reason instead.
`ISOLATION_HANGS` is a different list: those tests pass in the main
world, so they would fail the audit, and `test_isolation_hangs_are_not_in_the_skiplist`
keeps the two apart.

The entries cover keyboard input Camoufox presses as a real keyboard would,
client certificates the browser must present during the TLS handshake,
HTTPS-First through upstream's GET-only test proxy, the popup blocker Camoufox
keeps on, and scrollbars Camoufox does not hide in headless mode. CI is the
authority on what fails; a local run is a hypothesis.

## Camoufox's own suite

`browser/tests/native/` covers what the Playwright suite cannot ask about:

| Area | What it checks |
|---|---|
| Leaks | Launching and killing browsers leaves no file descriptors, sockets, child processes or X11 lock files, and the cost does not grow with launch count |
| Contexts versus browsers | Two contexts in one browser get different fingerprints; two pages in one context get the same one |
| Crashes | Killing the browser, the X server, a content process or the driver mid-run leaves nothing behind, and the next launch works (`test_crash_recovery.py`) |
| Memory growth | One mechanism (iframes, canvas readback, WebGL contexts, workers, script compilation, font measurement) driven N and 4N times, under each identity OS, retains a bounded amount once collected (`test_memory_growth.py`, the `growth` job) |
| Settled decisions | Every mechanically checkable rule in [`ci/tribal-rules.yml`](tribal-rules.yml) (`test_tribal_rules.py`) |
| Cache isolation | The suite runs with its launcher cache in a temp root, and a cache path outside it aborts the run before any test (`test_cache_isolation.py`, #489) |
| GPU display | `headless="virtual-gpu"` renders on the card `CAMOUFOX_GPU` names, the identity claims that card, and the Xorg server exits with the browser (`test_gpu_display.py`). No runner has a GPU, so the `gpu` subset is run by hand and is not part of `all` |

## Stealth grade

`ci/run_sundial.py` reports **a letter grade and a count**, nothing else: no
vector name, value or source, and no per-category breakdown. Everything that
leaves `redact()` is checked against a whitelist (`_PUBLISHABLE`), so adding a
field fails the run. The request asks for the score only (`?auto=1&score=1`),
and a full report arriving anyway fails the run.

```json
{ "grade": "A", "checks_total": 412, "checks_passed": 403, "pass_rate": 0.978,
  "out_of_scope_failed": 6, "cross_os_total": 24, "cross_os_passed": 5,
  "os": "linux", "sundial_version": "0.3.1", "schema_version": 1 }
```

| Setting | Where |
|---|---|
| On/off switch, gated categories, `min_pass_rate` | [`ci/sundial.yml`](sundial.yml) |
| Credential | `SUNDIAL_AUTOMATION_KEY` secret; `SUNDIAL_USERNAME` is optional |
| Keep an encrypted full report for yourself | `SUNDIAL_REPORT_AGE_RECIPIENT` (an `age` public key) |

Cross-OS checks read the host rather than the disguise, so they are counted
separately and never scored. Without a credential (a fork pull request) the job
is skipped and the summary says so.

To see which category fails, run locally; `--explain` is refused under GitHub
Actions:

```bash
python3 -m ci.run_sundial --explain --binary /path/to/camoufox-bin
```

## Blocking a merge

Branch protection on `main` requires one check, **`All tests passed`** (the
`gate` job), so the list does not change when a suite is added or resharded.
Anything that is not `success` fails it, including `skipped`, except:

| May be skipped | When |
|---|---|
| `build`, `preflight` | The browser was fetched, not compiled |
| `preflight` | The repository is not `daijro/camoufox` (below) |
| `fetch-browser` | The browser was compiled, not fetched |
| `sundial` | Disabled in `ci/sundial.yml`, or no credential |
| `carry-browser` | The push to `main` was not carried |
| every suite but `sundial` | The push to `main` was carried; `summary` requires their results from the pull request run |

`sundial` may also record a `skip` result when the sundial service is
unreachable. A rejected credential, a full report, or a score under the floor
still fails.

The settings are in [`ci/branch-protection.json`](branch-protection.json). To
apply them (needs admin):

```bash
gh api -X PUT repos/<owner>/<repo>/branches/main/protection --input ci/branch-protection.json
```

| Setting | Why |
|---|---|
| `enforce_admins: false` | A maintainer can still merge when CI itself is broken |
| `strict: false` | A pull request need not be rebased onto `main` before merging; otherwise every push to `main` would force a rebuild of every open pull request |
| No required reviews | A solo maintainer cannot approve their own pull request |

## Cost control

Each tier gates the next, so a lint failure never reaches the build:

| Tier | Jobs | Time |
|---|---|---|
| 0 static | lint, self-tests, settled decisions | seconds |
| 1 unit | pythonlib, typescript | about a minute |
| 2 browser | build (browser sources changed) or fetch (they did not); on daijro/camoufox also five preflights | minutes to hours |
| 3a smoke | patch guards, skiplist audit, build-tester, typescript-browser, goapi, observer, install | about 15 min |
| 3b full | Playwright × 6, native, growth × 2, stealth | about 40 min |
| 4 gate | the required check | seconds |

| Mechanism | Effect |
|---|---|
| **Fetch instead of build** | A pull request that does not touch browser sources tests the published release built from exactly this tree's sources (`ci.release paired`). With no such release, it builds. |
| **Compiled-input cache** | The build cache is keyed on a hash of the compiled inputs only (`ci/browser_inputs.py`). On a hit the browser is restored and this branch's Juggler JavaScript and other resources, the files Juggler's `moz.build` lists in `FINAL_TARGET_FILES`, are laid over it. Everything else, including any new file type, counts as native and forces a build. |
| **No partial restore** | That cache has no `restore-keys`: a partial match would hand the tests a browser built from different sources. A self-test checks the key covers every browser-affecting path. |
| **Warm ccache** | Pushes to `main` that build, and a twice-weekly schedule, keep the ccache from being evicted; pull requests restore it. A carried push builds nothing, so it caches the pull request's browser under the compiled-input key instead. |
| **Carried pushes** | A push to `main` that lands the tree its pull request run tested reuses that run's results ([above](#the-test-pipeline)). |
| **Closed-PR and deleted-branch cache cleanup** | `cleanup-pr-caches.yml` deletes the caches a pull request saved under `refs/pull/N/merge` when it closes, and those a branch saved under `refs/heads/<branch>` when it is deleted, so merged work stops holding space `main`'s build ccache needs. `build.yml` saves its ccache and mozbuild state under a key ending in the run id, so every build saves a fresh one and restores the newest. A build dispatched from a branch saves into that branch's cache scope, which other branches cannot restore: only builds dispatched from `main` share their ccache, so dispatch builds from `main` where possible. |
| **fpgen model cache** | Every job in `tests.yml`, `e2e.yml` and `smoke.yml` that installs camoufox installs the sha256-pinned fpgen model through `.github/actions/fpgen-model`, which restores the model archive from `actions/cache` (key `fpgen-archive-<hash of python/src/camoufox/fpgen-model.json>`, path `.ci-work/fpgen-model.zip`) and runs `python/scripts/pin-fpgen-model.py --archive` on it, so a model is downloaded once per pin rather than once per job, and the archive is checked against the pin whether it was cached or downloaded. `ci/tests` fails a workflow job that installs the package without it (`release.yml`'s `build-browser` is the one exception: it imports only the font helpers). The TypeScript launcher's copy is a separate cache of `.ci-work/fpgen`, set by `CAMOUFOX_FPGEN_DATA` (key `fpgen-model-<hash>`). |
| **Network retries only** | `ci.run_prepare` (`setup-minimal`, `dir`, `mozbootstrap`) retries only failures that read as transient network errors. A failed hunk or compile error fails at once. |

Pushing to a branch cancels its running build (`cancel-in-progress`).

## What a release builds

A release builds six targets and a pull request builds one. Every step of a
release's build therefore also runs on a pull request
([`one-build-entry-point`](tribal-rules.yml)):

| | Pull request | Release |
|---|---|---|
| Runner setup | [`build-host`](../.github/actions/build-host/action.yml) | the same action |
| Source tree | `ci.run_prepare` | the same |
| linux x86_64 | `ci.run_build`: `multibuild.py` retargets, builds and packages | the same command |
| The other five targets | `ci.run_build --preflight`: `multibuild.py` retargets, then [`preflight.py`](../browser/scripts/preflight.py) configures, runs the `pre-export`, `export` and `pre-compile` tiers and compiles the objects of every patched or added source file | `ci.run_build`: the full build |

A preflight does not link or package, so a link error on a cross-compiled
target is still found by a release. Its compiles are cached per target, and a
target that passed is not preflighted again until the browser's compiled
inputs, `build-host` or the runner scripts change; the twice-weekly scheduled
run preflights every target regardless.

On this fork `release.yml` does not run: a fork release is built by
`build.yml`, which runs `multibuild.py` itself, macOS natively on `macos-26` and
Windows from Linux with the system LLVM 18 that `build-host` does not install.
The preflights cross-compile on `build-host` instead, a path the fork does not
ship, so `tests.yml` runs them only on `daijro/camoufox`.

## Releases

One workflow, [`release.yml`](../.github/workflows/release.yml), makes every
release, on a **train**: on the 1st and 15th of each month the newest
**prerelease** is promoted to **stable**, and a new prerelease is cut from
`main`. Merges are tested by `tests.yml` but not released, so users see two
releases a month rather than one per merge. Each library release is paired with
exactly one browser build.

```
1st and 15th ─► plan ──────────────► hand-off ─────────────────────► cut
 (schedule)    (newest library      (tags vX.Y.Z at the              │
                prerelease, no open  prerelease's commit and         │
                regression)          dispatches on the tag)          │
     ┌───────────────────────────────────────────────────────────────┘
     ▼
dispatch on main ─► ubo ─► tests ─► plan ─┬─► build-browser ─► publish-browser ─┐
                  (AMO's  (tests.yml,     │   (only if its      v156.0.1-beta.N  │
                   newest) unless main's  │    sources changed)                  ├─► publish-pypi ─► publish-npm ─► tag-library
                           run passed it) │                                      │
                                          └─► build-library ─────────────────────┘   0.5.9bN          0.5.9-beta.N    v0.5.9bN
                                              (only if what it ships changed)        (pip: --pre)     @next

tag v0.5.8 (pushed, or dispatched on by the train; runs that commit's own workflow and ci/)
               ─► plan ─► build-library ─► promote-browser ─► publish-pypi ─► publish-npm
                  (checks)                 paired → stable       0.5.8           0.5.8 @latest
```

| Rule | Detail |
|---|---|
| The train | The scheduled run finds the newest library prerelease tag (`v0.5.8bN`), creates its stable tag (`v0.5.8`) at the commit it was cut from, and dispatches `release.yml` on that tag; then its `cut` job dispatches `release.yml` on `main`. The promotion runs in the tag's run, so it uses the workflow and `ci/` of the commit it releases, never main's, which may have changed since. With no prerelease since the last promotion it promotes nothing; a cut with nothing changed publishes nothing. |
| A regression holds the train | While an issue labelled `regression` is open, the promotion fails and says which issues hold it; the cut still runs. The label must exist, so an empty answer means "none open", not "nobody could mark one". |
| Out of cycle | Run the Release workflow by hand on `main` (`gh workflow run release.yml --ref main`) to cut a prerelease now. To promote one now, push its stable tag (`vX.Y.Z`, the prerelease's version without `bN`) at the commit its `vX.Y.ZbN` tag points to. |
| Only a tested commit is released | A cut calls `tests.yml` on its commit and continues only if it passes. A promotion requires `All tests passed` on its commit. |
| The browser is built only when its sources changed | `ci.browser_inputs.source_digest()` hashes the browser's sources. Each browser release carries a `manifest.json` with that digest, its commit, and the browser interface it speaks (`CONSTRAINTS.INTERFACE` in `python/src/camoufox/__version__.py`). A matching release is reused; otherwise `plan` takes the next unused `beta.N`. Nothing is committed: `ci.release set-build` writes the number into the build's tree. |
| uBlock Origin | Every browser package bundles the uBO release pinned in [`browser/scripts/data/ubo.json`](../browser/scripts/data/ubo.json) under `addons/UBO/` ([`browser/scripts/fetch-ubo.py`](../browser/scripts/fetch-ubo.py)), and both launchers load it from there. A cut reads the pin once, in the `ubo` job before `tests`, and hands it to the tests and every build, so the browser ships the uBO it was tested with. Tests runs outside a release use the same pin, so a uBO release on AMO changes nothing until a reviewed PR bumps it (#425). `fetch-ubo.py newest` prints the candidate's `version`, `url` and `sha256`; the bump fails loudly in `freeze_lists` if uBO moved a default it edits, and it is a compiled input (`ci/browser_inputs.py`), so it costs a cold build. Its `manifest.json` (`ubo`) and release notes name it. A reused browser keeps the uBO it was built with. |
| Builds are attested | `gh attestation verify <file> --repo daijro/camoufox` |
| Packages are built once | `publish-pypi` and `publish-npm` upload the files `build-library` made: `0.5.8b2` on PyPI, `0.5.8-beta.2` on npm. `pip install camoufox` skips prereleases without `--pre`; npm installs `latest`, not `next`. |
| The pairing | `ci.release stamp` writes the paired browser release into `python/src/camoufox/browser-pin.json`, which both launchers read, and the same bytes into `goapi/pkg/browser/data/browser-pin.json` (a drift test keeps the copies equal). On `main` the file is `{}`, so a development checkout follows its channel, which in this fork is `lang315/camoufox` alone (`repos.yml`; Windows and macOS packages only). |
| Promotion | Refused unless the commit is on `main`, `All tests passed` succeeded on it, X.Y.Z is newer than every release, and a browser release was built from its sources. The paired browser becomes the stable release without a rebuild. |
| Failed publish | Re-run the failed jobs; every version and tag comes from `plan`. |
| Credentials | None stored. PyPI and npm use trusted publishing (OIDC) from `release.yml`. |

Releases cut before manifests existed (up to `v156.0.1-beta.32`) pair by the tag
`upstream.sh` names.

## Running a piece by hand

| Command | Needs a browser | What it runs |
|---|---|---|
| `python3 -m ci.run_prepare` | | `make setup-minimal`, `dir`, `mozbootstrap` |
| `python3 -m ci.run_build` | | The browser build and package for linux x86_64; `--target`, `--arch` for another |
| `python3 -m ci.run_build --target windows --arch x86_64 --preflight` | | Preflight one target |
| `python3 -m ci.upstream_sync <commit>` | | Merges an upstream commit into a clean branch with upstream's name for the browser rewritten to the fork's; it leaves the merge uncommitted |
| `python3 -m ci.run_pythonlib` | | `python/`'s tests |
| `python3 -m ci.run_typescript` | | `typescript/`'s tests |
| `python -m ci.run_conformance` | | goapi against the launch goldens (Linux; the interpreter that has pythonlib installed) |
| `python3 -m ci.run_typescript --browser <bin>` | yes | The npm launcher end to end |
| `python3 -m ci.run_goapi --binary <bin>` | yes | `goapi/`'s tests, browser-driven ones included |
| `python3 -m ci.run_observer --binary <bin>` | yes | The observer's `test_*.py`; needs `pip install -r browser/tests/build-tester/requirements.txt` |
| `python3 -m ci.run_install --tmpdir /mnt/tmpfs --browser <bin>` | yes | Packed packages, a real fetch, and a launch, click and typing through each installed package; the tmpdir must be its own filesystem |
| `python3 -m ci.run_patch_guards --binary <bin>` | yes | Patch guards; `--group spoofing\|automation\|parity`, `--only <name>`. Runs on Linux, macOS and Windows. Thirteen guards are Linux-only by subject (`LINUX_ONLY`) and five do not apply on one platform or both (`NOT_ON`: `system-font-alias-stall` on macOS, `windows-keyboard` and `timezone-local-time` on Windows, `ubo-seeded-start` and `driven-wheel-notches-macos`, which needs a macOS identity, on either): the runner counts them as not applicable, apart from the passes, and prints the reason. On Windows and macOS the five guards in `DRAWS_MACOS` run without their macOS identity: the runner sets `CAMOUFOX_GUARD_SKIP_OS=macos` and prints why |
| `python3 -m ci.run_patch_guards --binary <bin> --only stock-gpu-parity` | yes | WebGL and WebGPU against stock Firefox of the same version, downloaded into `.ci-work` ([upgrade step](../docs/patch-upgrading-guide.md#browser-owned-gpu-values)). A hardware host GPU must be one fpgen recorded, the launcher's own test (`utils.plan_rendering`); a software renderer is not gated. Fails with "host GPU ... was never recorded by fpgen" (the hosted macOS runner: stock says `Apple Inc.`, fpgen has `Apple`) |
| `python3 -m ci.run_build_tester --binary <bin>` | yes | build-tester |
| `python3 -m ci.run_skiplist_audit --binary <bin>` | yes | Every skiplist entry still fails |
| `python3 -m ci.run_playwright --binary <bin>` | yes | The Playwright suite; `--shard 3/6` for one shard |
| `python3 -m ci.run_native --subset rules` | | Settled decisions |
| `python3 -m ci.run_native --subset browser --binary <bin>` | yes | Leaks, contexts, crashes |
| `python3 -m ci.run_native --subset growth --binary <bin>` | yes | Memory growth; `--shard 1/2` for half |
| `CAMOUFOX_GPU=<pci> python3 -m ci.run_native --subset gpu --binary <bin>` | yes | `headless="virtual-gpu"` on a real GPU |
| `python3 -m ci.run_sundial --binary <bin>` | yes | The stealth grade (needs the credential) |
| `python3 -m ci.summarize --results-dir .ci-work/results` | | The summary table |
| `GITHUB_EVENT_NAME=schedule python3 -m ci.release target` | | What the train would promote |
| `python3 -m ci.release browser-plan` | | Whether a browser would be built or reused |
| `python3 -m ci.release paired` | | The release built from this tree |
| `python3 -m ci.release lib-plan --channel prerelease` | | The next library version |
| `python3 browser/scripts/fetch-ubo.py resolve` | | The uBlock Origin release a cut would bundle |
| `make -C browser stage-ubo` | | Bundle it into your build tree's `dist/bin`, as packaging does |
| `python3 -m pytest ci/tests -q` | | The pipeline's own tests |

`<bin>` is a `camoufox-bin`; `make -C browser path` prints the one in your
build tree. Each runner writes one result file to `.ci-work/results/`
(`run_prepare` writes none). A required suite with no result file is a
**failure**, never a skip.

## Self-tests

`ci/tests/` asserts the pipeline reports honestly: redaction leaks nothing,
skips carry reasons, shards partition exactly once, and version resolution never
picks a suite newer than the browser. They run in the `static` job.
