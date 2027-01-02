# Bug fixes: what broke, why, and how the fix was proven

One entry per fixed bug, newest first. An entry records what a reader cannot get
from the diff:

- the symptom as first seen;
- the root cause, with the code that causes it;
- the fix, and any alternatives that were tried and failed;
- the red-to-green evidence;
- what misled the investigation.

The issue and the PR hold the full record. This file is the short version a
later change should read first.

## #887: a launch with no display claimed screens that exist only at another devicePixelRatio

- **Symptom**: a headless Mac claimed a MacBook's 1440x900 or 1512x982 at a `devicePixelRatio` of 1. Those panels run at 2. Found by reading, in the audit of #791.
- **Cause**: fpgen records a screen in CSS pixels beside the ratio of its machine. The launchers leave the ratio out of the config, and a browser with no real display renders at 1. Of the identities drawn, 65% on macOS, 34% on Windows and 13% on Linux claimed a size never recorded at 1. The issue named macOS only.
- **Fix**: with no real display, and no other ratio from the caller, all three launchers draw with the condition `window.devicePixelRatio = 1`. The browser records it, so its contexts draw the same way ([`no-display-draws-a-machine-recorded-at-ratio-1`](../ci/tribal-rules.yml)).
- **Evidence**: the new tests fail before the change in Python, TypeScript and goapi, for launches and for contexts. 32 new vectors hold goapi's draw to Python's, and no earlier vector moved.
- **What misled**: three tests named a seed that draws a Mac. With the condition the seed draws another OS, and the two that assert "no Mac" stayed green for nothing. They now ask for a ratio of 2, which draws as before, and check that the seed gives a Mac first.
- **Not covered**: a headful launch on a real monitor still draws at any ratio. A preset recorded at another ratio is swapped to a screen at 1 only with `headless=True`, not on a virtual display.

## #905: a macOS identity on Windows claimed two fonts it could not draw

- **Symptom**: on a Windows host a macOS identity claimed `PingFang MO` and `Osaka-Mono`, and a page that asked for either got the fallback. A Linux host draws both. Found while working on #903.
- **Cause**: no font file holds either name. Two rules of `browser/bundle/fontconfig/macos/fonts.conf` make them, and Windows reads no such file.
- **Fix**: in `font-hijacker.patch`, `gfxDWriteFontList::ReadFaceNamesForFamily` adds the two names to the other family names of `PingFang HK` and `Osaka Mono`, so they resolve as a legacy name from a font file does, after the same checks of the claimed list.
- **Not used**: the issue proposed a generated table like `FontAliasesLinux.hpp`. Only these two of the conf's names missed, so a generator and a third table would cost more than they save. Adding them to `windows-font-names.tsv` would make `windows-font-table check` differ from DirectWrite's own answer.
- **What misled**: `Osaka-Mono` looked like one face of the family `Osaka`, as on macOS and Linux, which no family alias can name. DirectWrite makes `v2__OsakaMono.ttf` a family of its own, `Osaka Mono`.
- **Evidence**: `claimed-names-draw` now demands both names. On fork.14 it fails on Windows for these two alone and passes on Linux (run 53141443808).

## #897: a Windows identity on Linux missed 20 font names Windows answers

- **Symptom**: on a Linux host a Windows identity drew nothing for `MS Shell Dlg`, `Helv`, `Arial CE` and 17 more names. Stock Firefox on Windows draws all of them, so a page could tell the host is not Windows.
- **Cause**: they are not fonts. Windows substitutes them through its `FontSubstitutes` registry key, and `gfxDWriteFontList` follows that key for a page. No recorded font list holds them, because a list names installed families. The Linux font list let one such name through, `MS Shell Dlg 2` (#790), because form controls use it.
- **Fix**: `kCamouWindowsSubstitutes` in `font-substitutes-gate.patch` maps the 21 names of the key that no list holds to their substitutes, for a claim of Windows only, before the list is asked. The list is then asked about the substitute. It replaces the exemption for `MS Shell Dlg 2`. Aliases in the Windows `fonts.conf` were not used: each name would also need an exemption in the browser, so it would be written down twice.
- **Evidence**: stock Firefox 159 draws each of the 21 as its substitute on Windows Server 2022, Server 2025 and Windows 11, whose keys hold the same rows, and loads none through `local()` (run 53121652812). In the same run `font-alias-allowlist` fails on the fork.14 Linux build: one of the 21 draws. Fork.14 on Windows follows the host's key and needs no fix (run 53121054260).
- **Not covered**: a macOS host. Quoted `"monospace"` and `"cursive"` in a Linux context of a Windows launch still draw nothing ([fonts-gating.md](fonts-gating.md)): that context has only the fonts both launches share, so those two names are not what gives it away.

## #894: a page whose tab opened late was never freed

- **Symptom**: `closed-page-released` failed once in 34 CI runs (job 161307571646): a closed page was still alive after 10 s of forced collection, with no request of its left.
- **Cause**: `_newPageInternal()` waits with `Promise.race([created, browserContext.destroyed])` when it looks for a page's target before the tab has opened. `created` resolved with the target, so the race did too. `destroyed` stays pending for as long as the context lives, and a pending promise keeps every race made on it, with its result. A context that lives long kept one page, and up to 100 MB of its responses, each time. The race came from upstream #1176.
- **Fix**: `created` resolves with nothing. The loop looks the target up again anyway.
- **Evidence**: on the fork.14 Linux build, 40 pages were held in 11334 launches, each through `destroyed` (run 53088302409), and none in 4634 launches with the fix (run 53091241674). `closed-page-released` now makes `_newPageInternal()` miss the target once: on Linux and on Windows that case failed in 2 of 2 runs without the fix and passed in 3 of 3 with it (runs 53092819479 and 53093103308).
- **Not changed**: the race on the timezone override also stays on `destroyed`, but its result is a boolean, so it keeps no page.
- **What misled**: the guard's case is about open connections, and its docstring names a past cause in the requests, but no request was left. A shortest path in a heap snapshot (`ChromeUtils.saveHeapSnapshot`, `computeShortestPaths`) named the holder at the first hit.

## #892: Python tests left the global random seeded

- **Symptom**: a test that looked unseeded drew the same identity in every CI run, so one that fails for about one draw in ten was green for weeks (#891).
- **Cause**: fpgen draws from Python's global `random`. `test_claimed_screen.py`, `test_amd_igpu_cores.py` and `test_generate_os_list.py` seeded it, `test_geoip_locale_seed.py` seeded numpy's, and none put it back. `ci/tests/test_goapi_cpu_vectors.py` did the same in the pipeline's own suite.
- **Fix**: an autouse fixture in `python/tests/conftest.py` seeds both generators afresh after each test. Restoring the saved state was tried first and dropped: every test of a run would start at the same draw. The `ci/` test restores the state itself, as its siblings do.
- **Evidence**: `test_random_state.py` fails without the fixture and passes with it. With free draws nothing failed on ubuntu-24.04 or windows-2025: 30 runs of the whole suite on each (run 53064580645), then on each 400 runs of the 485 to 495 quick tests that draw and 40 of the 51 to 61 slow ones (run 53068545233).
- **TypeScript**: not affected. Vitest gives each test file its own modules, the golden tests seed before each draw, and the files that mock `Math.random` restore it.

## #914: a macOS identity lost four font names after a Linux identity had run

- **Symptom**: on a Linux host, `Noto Sans MeeteiMayek`, `Noto Sans NewTaiLue`, `Noto Sans PauCinHau` and `Noto Sans WarangCiti` were claimed and did not draw. `claimed-names-draw.py` was red on the fork.14 build (run 52964123396) and green in Tests on the same code.
- **Cause**: the three confs name one cache directory. fontconfig keys a cache by font directory and stores in it what the conf's `scan` rules made of the faces. Only the macOS conf adds these names, and `fonts/LM` is read by Linux too: when a Linux identity scans it first, the names are not in the cache, and the macOS identity reads that cache.
- **Fix**: all three launchers write `fontconfig/<os>` as the cache directory into the runtime conf. No browser change, so installed browsers get it too. The first launch of each OS scans its fonts once more. The old cache files in `~/.cache/fontconfig` are left there and no longer read.
- **Evidence**: run 52971513639 (fork.14) and 52971525047 (fork.13), each arm twice: the four names miss after a Linux identity, and on that cache again; none misses on an empty cache, after a Windows identity, or with a cache directory of its own. The launcher tests fail before the change in all three.
- **What misled**: Tests gives the stock-parity guards a runner of their own, so the cache was empty and the guard asked macOS before Linux. The guard now asks Linux first.

## #912: font-alias-allowlist failed on two equal text widths

- **Symptom**: `Windows: the button's text is Tahoma's width` failed now and then on Linux, 729.8666381835938 against 729.86669921875.
- **Cause**: the guard compared the text of an inline button with that of a block. They start at different left edges, and `getBoundingClientRect().width` is the difference of two float edges, so it varies in the last digit with the position. At a devicePixelRatio of 1.75, which some Windows identities draw, the two positions round apart every time; at 1, 1.25, 1.5 and 2 they did not.
- **Fix**: both elements are placed at the same left edge, and the comparison stays exact. A tolerance was not needed.
- **Evidence**: with the ratio pinned, unequal in 3 of 3 launches at 1.75 and equal in 5 of 5 at the other ratios; at one position equal in 60 of 60 positions at every ratio (e2e run 52934735805).
- **What misled**: it looked random, because the ratio is drawn. Twelve launches with the window size varying all drew a ratio of 1 and passed (run 52934283772).

## #899: the default monospace size followed the host's build, not the claimed OS

- **Symptom**: on a Linux host a Windows or macOS identity drew a `textarea`, `pre`, `code` and `font-family: monospace` at 12px where Windows and macOS have 13px, and stopped small Thai text at 13px instead of 10px. On a Windows host a Linux identity read 13px where Ubuntu has 12px.
- **Cause**: `modules/libpref/init/all.js` sets `font.size.monospace.<lang>` (`x-western`, `x-cyrillic`, `x-unicode`, `el`, `ar`, `he`) and `font.minimum-size.th` by build platform, and no launcher set them for the claim.
- **Fix**: all three launchers set the seven prefs from `fontSizes` in `launcher-constants.json` by claimed OS, on every launch, and keep a caller's value. No browser change. They are the browser's, so a `NewContext` of another OS keeps the launch's sizes. `font.default.x-devanagari` also differs by build (`sans-serif` on Windows); it chooses a family, not a size, and is left alone.
- **Evidence**: fork.13 against stock Firefox 159 on Linux and Windows hosts (e2e run 52896173224). The launcher tests fail before the change in all three.
- **What misled**: the computed `font-size` of 8px Thai text stays 8px under every minimum, so only the drawn box shows it.
- **Not measured**: a macOS host and a Mac's own readings; macOS's sizes are from the source.

## #898: a Windows identity on a Linux host showed the stand-in look, not Windows'

- **Symptom**: headless on a Linux host, a Windows identity read `Highlight` 51,153,255 where Windows 11 has 0,120,212, a grey `-moz-dialog`, and a blue menu hover. A virtual display read GTK's theme. A drag started after 5 px headless and 9 px on a virtual display (Windows: 4), and headless a click on the scrollbar track did nothing.
- **Cause**: as #883: headless Firefox answers from its stand-in tables and a virtual display from GTK, and no launcher set a look for a Windows claim.
- **Fix**: all three launchers set `windowsLook` from `launcher-constants.json` for a Windows claim on a Linux host that is headless or on a virtual display, with Windows 10's values where the identity's fonts present Windows 10. No browser change. Dark `HighlightText` is `currentcolor` on Windows; a pref says it as `rgba(2, 0, 0, 0)`, which is `NS_SAME_AS_FOREGROUND_COLOR`.
- **Evidence**: the launcher tests fail before the change in all three. Stock Firefox 159 on windows-11-arm and windows-2025 answers every colour alike (e2e run 52863496314); fork.13 on both hosts before the change (run 52858801447). The `headless-gnome-look` guard: green on ubuntu-24.04 and windows-2025 with fork.13, red without the prefs and red with one name misspelled (run 52867607391).
- **What misled**: the issue said a headless Windows claim reads the stand-ins on any host. A Windows build's headless mode uses the native look, so a Windows host was already right. The probe's synthetic mouse input never reached stock Firefox on a hosted runner, so drag and track have no stock reading.
- **Not covered**: a macOS claim (needs readings from a Mac); Windows 10 is not measured (menu hover from the source, `Highlight` from fpgen's records); a headful launch keeps the host's theme.

## #886: a library under its pin chose the browser for upstream's package

- **Symptom**: found by reading (#791). A `camoufox` with a browser pin wrote its paired build into `config.json` as `active_version`. Upstream's package shares the cache folder, and one without a pin launches that.
- **Cause**: all three launchers recorded the paired build on a launch (`_choose_active`, `chooseActive`) and every install (`install_versioned`; goapi's `setActive`, `alreadyInstalled`). The tree's own `browser-pin.json` is `{}`, so only a released package did it.
- **Fix**: while the pin decides, neither writes it, and a launch takes no lock. The installed list marks the paired build as active instead of the one `active_version` names, so `list`, `active`, `version` and `fetch`'s up-to-date check keep naming the build a launch runs. `camoufox set` and `remove` are unchanged ([`pinned-library-records-no-active-version`](../ci/tribal-rules.yml)).
- **Not fixed**: a value an earlier release already wrote stays until `camoufox set` or `remove` changes it.
- **Evidence**: the launch, install and listing tests fail before the change in Python, TypeScript and goapi; the `set` tests hold what must not change.

## #885: a caller's user agent of another Firefox version launched in silence

- **Symptom**: a `navigator.userAgent` in `config` naming, say, Firefox 150 on a 159 browser was used as passed with no word about the version.
- **Cause**: no launcher compared a caller's user agent with the build's version.
- **Fix**: after the coherence checks, all three launchers compare the Firefox major of a `navigator.userAgent` or `headers.User-Agent` the caller set with the running build's, keep the value and print the `caller_value_incoherent` warning. Not a coherence rule, and no repair: `ff_version` rewrites the drawn user agent on purpose ([`caller-user-agent-version-is-warned-not-repaired`](../ci/tribal-rules.yml)). A build whose version cannot be read (launchable only with `ff_version`) is not compared.
- **Evidence**: the launch-entry tests fail before the change in Python, TypeScript and goapi.
- **Not covered**: `generate_context_fingerprint`'s `config_overrides`, where no caller-value check runs.

## #884: `-moz-osx-font-smoothing` followed the host, not the claimed OS

- **Symptom**: a macOS identity on a Linux or Windows host had no `-moz-osx-font-smoothing` (393 computed properties where a Mac has 394), and any other identity on a Mac host had it. A page sees it from a style declaration, without drawing text.
- **Cause**: `layout.css.osx-font-smoothing.enabled` is true on macOS builds only, and no launcher set it.
- **Fix**: all three launchers set the pref from the claimed OS on every launch, both ways, and keep a caller's value. It gates the `-webkit-font-smoothing` alias too. It is the browser's, so a `NewContext` of another OS keeps the launch's answer. The idea is camoucore's (`87541cb`).
- **Evidence**: a probe on the fork.13 release, Linux and Windows hosts (run 52644644901). With the pref unset or false every claimed OS, and stock Firefox 159 on the same runner, answers no to `CSS.supports` for both names and to `"MozOsxFontSmoothing" in style`, and lists 393 computed properties; with it true all answer yes and list 394. The launcher tests fail before the change in all three.
- **Not measured**: a Mac host (macOS is on hold), where the fix also turns the property off for other identities.

## #903: a Windows host did not draw some of the font names an identity claimed

- **Symptom**: on a Windows host, fork.13 claimed names a page could not draw: localized names (`微軟正黑體`, the Arabic and `ヒラギノ` names of macOS), for a Windows identity too, and one-word legacy names such as `Phosphate` or `NanumGothic` when a page asked for them first. Stock Firefox 159 on the same runner draws `微軟正黑體` and `細明體-ExtB` asked first (run 52472734631).
- **Cause, three of them**: `MaskConfig::GetStringListLower` lowercased the claimed list with `std::tolower` byte by byte, which in code page 1252 rewrites bytes inside UTF-8 characters, so the entry no longer equalled the name Firefox looks up. And `font-other-names-sync.patch` forced the read of the other family names only for an ASCII name whose part before the last space is a family. Third, DirectWrite's list holds a family under every localized name, and `38__AppleSDGothicNeo.ttc` gives `Apple SD 산돌고딕 Neo` to two families, `Apple SD Gothic Neo` and `.Apple SD Gothic NeoI`. The list kept one entry, the "." family's, and `gfxDWriteFontList::CreateFontEntry` compared only the English name with it, searched by the Korean one instead, found the other family and none of the expected faces.
- **Fix**: lowercase ASCII only, as Gecko does; a forced read follows any ASCII name the primary names miss. The gates above the lookup refuse every unclaimed name, so it costs no read. In `font-hijacker.patch`, `CreateFontEntry` accepts any localized name of the family at the entry's index, and a bundled "." family adds no localized names.
- **Not fixed**: `PingFang MO` and `Osaka-Mono` still miss for a macOS identity on Windows. Both exist only as fontconfig rules in the macOS conf, which Windows does not read (#905). The guard expects exactly these two to miss there.
- **What misled**: a server runner lacks most desktop fonts, so most of a Windows identity's misses there are not bugs. Stock Firefox misses a legacy name such as `Segoe UI Light` in the first script too, so only the settled reading is judged for a host-OS launch. The two Apple SD families both write an alias for the Korean name, which looks like the cause and is not: the list finds the localized family entry first and never asks the aliases. The faces the parent gave that entry (`.AppleSDGothicNeoI-*`) told which family it was (run 52525522413).
- **Guard**: `claimed-names-draw.py`. Red on fork.13 Windows (run 52472738765); red on the Windows build with the first two fixes for the Korean name alone (run 52517203018). Green on the build with all three: Windows 38/38 spoofing, 32/32 automation and 48/48 parity guards (run 52542072450, build 52531301366), and that name's family loads the `AppleSDGothicNeo-*` faces (run 52542090538).

## #901: a goapi test demanded that two drawn identities differ

- **Symptom**: `TestIdentityAndCookiesFollowTheProfile/without_one` failed once on Linux with `the same identity twice` (run 52244297045), on a commit that had passed before.
- **Cause**: the test launched twice without a profile and demanded two identities, on the premise that two Linux draws never share their fonts. Since #790 a drawn identity takes one whole recorded font list, so two draws of one OS can agree on the fonts, the screen, the GPU and all else the probe reads. The launcher is right.
- **Fix**: the test checks what each launch has of its own, the canvas seed. It pins the host's OS, so that the canvas is seeded, and demands two canvases; a covered canvas is random on every launch and is not compared.
- **Evidence**: run 52253080127, Linux: `without_one` passes with the launcher as it is, and fails with `one canvas seed twice` when `seedUncoveredCanvas` is changed to send one constant seed.

## #896: an Ubuntu 24.04 identity named `Ubuntu` as its system font

- **Symptom**: `font: caption`, the form controls and `system-ui` were `Ubuntu` for every Linux identity, also one whose font list holds `Ubuntu Sans`. Stock Firefox 159 in an Ubuntu 24.04 GNOME session answers `Ubuntu Sans` for all of them (run 52208239487). Found while working on #790.
- **Cause**: two constants, `GetSpoofedSystemFontForRFP` (`font-system-fonts-css2.patch`) and `GetSystemUIFontFamilies` (`system-ui-font-spoofing.patch`).
- **Fix**: both ask `gfxPlatformFontList::CamouLinuxUIFamily`, which answers `Ubuntu Sans` where the list that governs the context names it and lets it load, else `Ubuntu`. `system-ui`'s cache has a second Linux cell, because one process can hold both kinds of context.
- **Not used**: the list's `release` label. The second commonest list (43.9%) is labelled `ubuntu2404` and has no `Ubuntu Sans`; `ubuntu_release` gives that label to any list without the families the next release added.
- **Evidence**: the two Linux arms added to `context-os-system-font.py` and `system-ui-font-spoofing.py`, on the browser of fork.12, fail for the list with `Ubuntu Sans` only: keywords, form controls, canvas, frame, and `system-ui` in the page, in a worker and in both creation orders, on a Linux host (run 52214419081) and a Windows host (run 52214423383). Both lists' families measure apart on both hosts. On the fixed build the keywords, form controls and frame name `Ubuntu Sans` (run 52212344477, Linux). The Windows compile passed (run 52212473311); the fixed guards have not run on a Windows host, which the patch guards on the release build do.
- **Decision**: [`linux-interface-font-follows-the-list`](../ci/tribal-rules.yml).

## #883: headless Linux showed Firefox's stand-in look, not Ubuntu GNOME's

- **Symptom**: a headless Linux identity read `AccentColor` 0,96,223 where GNOME draws Yaru orange, started a drag after 4 px instead of 8, and a click on the scrollbar track did nothing. A virtual display read GTK's Adwaita.
- **Cause**: headless Firefox answers colours and integers from `HeadlessLookAndFeel`'s table, a virtual display has no desktop theme, and no launcher set any look pref.
- **Fix**: all three launchers set `gnomeLook` from `launcher-constants.json` for a Linux claim that is headless or on a virtual display. No browser change. `ui.scrollToClick` alone did not bring the track click back: headless fades the overlay scrollbar after 0 ms, so the three scrollbar-fade prefs are needed too. The `ui.scrollButton*MouseButtonAction` prefs changed nothing on the track and are left out.
- **Evidence**: the launcher tests fail before the change in all three. Stock Firefox 159 in a GNOME session: e2e run 52208239487 (colours) and 52210470864 (drag and track, xdotool). This build: runs 52208193500 and 52212168055. The `headless-gnome-look` guard, green with the prefs and red without them or with one name misspelled: run 52216034415.
- **What misled**: several pref names are spelled with an underscore (`ui.-moz_menuhover`), and a wrong one is ignored in silence. `ui.font.*` changes nothing a page reads here, because `font-system-fonts-css2.patch` answers content (#896).
- **Not covered**: right-clicking the track does not page on a Windows host; a headful Linux claim on a Windows host keeps Windows' theme; macOS hosts are not measured.

## #882: a context's window was larger than the screen it claimed

- **Symptom**: on fork.12, `window.outerHeight` of a `NewContext` page was up to 141 px more than `screen.availHeight`, and `outerWidth` up to 52 more than `availWidth`, in all three claimed OSes. A browser with no launch record did it on every context.
- **Cause**: `NewContext` left 28 px of the claimed screen for the window (`fingerprints.py`, `fingerprints.ts`, goapi `context_identity.go`), took no account of the taskbar, and gave a launch inner size or outer window as the viewport unchanged. The browser adds the window's frame around the viewport (`TargetRegistry.updateViewportSize`), which is 81 to 137 px.
- **Fix**: the viewport is capped at the available screen less the frame, in each launcher. The frame is `windowFrame` in `launcher-constants.json`, picked when the launch window is recorded: it follows the launch's claimed OS and head mode, and the host for a headful window (`context-window-fits-available-screen`). A caller's viewport is not touched. Clamping in Juggler was not tried: it would also move a viewport the caller passed.
- **Evidence**: the new tests fail before the change in all three launchers and pass after it. e2e run 52163810080 measured the frames.
- **What misled**: the frame looked like a property of the context's OS. It is the launch window's: the widget is process-wide.

## #891: a test expected a 400 px window, and drew one 200 px high

- **Symptom**: `test_drawn_window_fits_the_visible_frame` failed in CI (runs 52151413914 and 52153677627), on Windows only: `window.outerHeight` 200, expected 400.
- **Cause**: the test asserted one height for a draw it did not control. `window.outerHeight` is in CSS pixels and the visible frame in monitor pixels, so ratio 2 rightly gives 200, and 1.5 gives 266. The "unseeded" draw was not random in the suite: fpgen draws from the global `random`, and `test_claimed_screen.py`, `test_amd_igpu_cores.py` and `test_generate_os_list.py` call `random.seed()` without restoring the state. Every run of a commit drew the same identity, and new tests that take more draws moved it to ratio 2 with a 512x384 screen.
- **Fix**: the test sets the drawn ratio (1, 1.5, 2) and checks that the window is the tallest one the frame holds at the claimed ratio. The launcher is not changed. The leaked `random` state is a separate issue.
- **Evidence** (run 52155583059, windows-2025): the whole suite was red in both runs at 2d10c813 and green in both at 41dbf81b, and the saved Windows state gives the same 200 on a Mac. Alone in 50 fresh processes the old test failed 4 and 7 times, so it was flaky by itself too. The new one passes; with the frame fit left out all three ratios fail, and with the ratio ignored 1.5 and 2 fail.
- **What misled**: a rate measured with the test alone (0 of 300 Linux draws at 200) did not describe CI, where the draw was fixed by earlier tests. That it failed only on Windows did not come from the host.

## #881: a caller's screen left a window larger than the screen

- **Symptom**: `config={"screen.width": 1920, "screen.height": 1080}` launched with a Windows identity gave `screen.availHeight` 1080 and a `window.outer` of 2576x1416, in all three launchers. A caller's window left a drawn `screenY` of -1088.
- **Cause**: any `screen.*` or `window.*` key in `config` skipped every fit (`utils.py`, `utils.ts`, goapi `Generate`), although only the named values were the caller's. The rest were drawn for another screen.
- **Fix**: the launchers run the same fits and then put back every value the caller set, `window=` included. The screen is still not floored, resampled or shrunk to the monitor beside such a key, and the monitor still refuses, rather than shrinks, a window the identity carries (`filled-window-never-refuses`). The available screen is now clamped to at least 1 px, because a caller's screen shorter than the taskbar would otherwise give a negative one and fail the launch.
- **Evidence**: the new tests failed 27 of 27 in Python and TypeScript, and in goapi, before the change and pass after it. A launch with no such key draws the same config as before: 1200 seeded identities in Python and 2400 in goapi compared equal. TypeScript was not compared seed by seed; its path for such a launch computes the same bounds as before.
- **What misled**: two goapi tests failed with the first version, which also shrank the drawn window to the monitor. That would have turned a refused launch into a resized window, against a settled rule.

## #790: a drawn font list matched no real machine, and an unlisted alias rendered

- **Symptom**: 0 of 500 drawn identities per OS had a font list that BrowserForge records for a real machine. On a Linux host a page also saw fonts the identity did not claim: `Century` with only C059 listed.
- **Cause**: the launchers put a list together from an OS base, independent additions and marker fonts, so the combination was new every time. The browser asked the font list about the family fontconfig substitutes for a name, never about the name (`gfxFcPlatformFontList::FindAndAddFamiliesLocked`).
- **Fix**: an identity draws one whole recorded list (`font-lists.json`), by its weight. `font-substitutes-gate.patch` asks the list about the name first, for the launch's list and the context's, and `zzz-linux-font-aliases.patch` does so for a Linux claim on Windows and macOS.
- **`MS Shell Dlg 2`**: no recorded list has the font of buttons and fields, so the new check alone would have changed every Windows identity's form controls on a Linux host. It is let through for a context that claims Windows. Adding it to the lists was rejected, because a list is reported whole.
- **Quoted generics**: the check first refused `font-family: "monospace"` for a Linux identity, which stock Firefox on Ubuntu draws. Review found it by reading, and a stock run gave the seven names now let through ([fonts-gating.md](fonts-gating.md#the-name-a-page-asks-for-is-gated-before-fontconfigs-substitute-790)).
- **Names nobody recorded**: the check also refused `ITC Bookman` and 27 more aliases, which stock Firefox on Ubuntu 22.04 and 24.04 draws. They are in no list of any OS, so a list cannot say a machine lacks them. The table the browser compiles in now marks them, by a rule in `gen-font-aliases.py`.
- **A tell older than this change**: a Windows or macOS claim on a Linux host drew `font-family: "sans"`, `"mono"` and `"sans serif"`, which only Linux has. Firefox drops quotes a name does not need, and its Linux font list turns the bare names into generics before the check. For such a claim they are family names now.
- **System font**: `font: caption` computes to `Ubuntu` for every Linux identity, and 21.7% of the draws had no `Ubuntu`. Only Linux lists with it are kept.
- **Contexts**: a `NewContext` context drew a list of its own, although the launch's list decides which families load, so part of it could not render. A context of the launch's own OS, a preset's too, now takes the launch's list, and on Linux the voices of the release that list shows, in all three launchers. `test_context_launch_fonts.py` and its twins fail without it, and so does `font-alias-allowlist.py`, which measures every font such a context claims (run 52135904133).
- **Full-width names**: Gecko lowercases only ASCII in a font key and Python lowercases `ＭＳ` too, so `gen-font-aliases.py` wrote keys the browser could never match. It now lowercases ASCII only.
- **Evidence**: 500 seeded draws per OS, compared with BrowserForge's lists: 0 equal a recorded one before, all 500 after, on Windows, macOS and Linux. `test_font_distribution.py` and its siblings keep it so, and shared vectors hold Python and goapi to the same list for a seed. The guard for the browser half is `font-alias-allowlist.py`: on main's browser 47 of its 47 aliases render for a context that lists none of them (run 52107190559).
- **Decision**: [`font-lists-are-recorded-whole`](../ci/tribal-rules.yml).
- **What misled**: BrowserForge's overall weights hid that the bundle could not render the commonest Ubuntu list. It is 7% of Linux with its relatives, and a third of Ubuntu's user agents. The missing names were Ubuntu's own fontconfig aliases, not fonts. Later a guard compared a 16px line with a bare `monospace`, which Firefox sets at 13px, and seemed to show about 11 names per macOS list that draw nothing. Measured with characters each family has, every claimed name draws on main's browser except the 11 aliases this change adds (run 52114592665), and those draw too on the browser of this branch (run 52133057286).

## #880: a persistent context lost its SOCKS5 proxy's credentials

- **Symptom**: with `persistent_context=True` and a `socks5://` proxy that needs a username and password, no page loaded. A plain launch with the same proxy worked. Found by reading the code.
- **Cause**: for a persistent context Playwright sends the proxy twice, `Browser.setBrowserProxy` and `Browser.setContextProxy` on Juggler's default context. The launch's credentials (`CAMOU_PROXY_AUTH`) were added to the first only, and `getProxyInfo` prefers the context's proxy (`TargetRegistry.js`).
- **Fix**: the default context starts with the launch's credentials. `withProxyAuth` still adds them only to a SOCKS5 proxy at their host and port that has none. It covers every caller, also `launch_persistent_context(**launch_options(...))`. A `newContext` proxy is not sent them. goapi never had the fault: it sends only `Browser.setBrowserProxy`, with the credentials in it.
- **Release**: this is a browser change, so it takes a browser release after `v159.0-beta.35-fork.12`; a new launcher alone does not fix it.
- **Alternative not taken**: the launchers could send the credentials init script after `launch_persistent_context()`. That leaves a bare Playwright caller broken and gives the credentials a second path.
- **Evidence**: the new arms of `patches/socks5-proxy-auth.py` and two tests in `typescript/tests/e2e.test.ts`, run before the fix. The persistent context loaded nothing (`NS_ERROR_CONNECTION_REFUSED`, async, sync and bare Playwright) on Linux (run 52132756202) and on `v159.0-beta.35-fork.12`'s Windows build (run 52132785675); both TypeScript tests failed on Linux. With the fix, the guard passes and both tests pass on Linux (run 52132848067). Not run: the fixed guard on Windows, which the patch guards on the release build do.

## #795: a humanized click on an element in a frame pressed beside it, pressed on the page behind the frame, or timed out

- **Symptom**: with `humanize` on, a click on an element in an ordinary frame of the page's origin landed off by the frame's position in the page, and raised nothing. A click on an element in a frame less than 46 px high raised `TimeoutError` ("element is outside of the viewport or covered"). A click on an element in a frame that a scrolling box or another frame cuts off returned without an error, and the page behind got the click.
- **Cause of the press beside the element**: `SCROLL_PLAN_JS` and `HIT_TEST_JS` of myuri 5.1.0 walk up the frames until `win === window`. They run in the isolated world, where `window` is no element's `defaultView`, so the walk goes on to the page and adds the frame's position, which the launcher's host (`offset`) adds again. The hit test takes it off twice, so it agrees with the wrong point. A frame of another origin gives the walk no `frameElement`, so it was not affected.
- **Cause of the other two**: myuri 5.1.0 plans a scroll in the element's own window. Its scroll plan (`SCROLL_PLAN_JS`) kept 20 px free at the top and bottom of that window, and needs 6 px between them to press in. In a frame that is cut off, the element was in view in its own window, and the hit test (`HIT_TEST_JS`) asks only that window too, so nothing knew that a box around the frame hid the point.
- **Fix**: myuri 5.1.6 in Python, TypeScript and goapi's port. 5.1.1 walks to `document.defaultView`, and keeps margins only from the page's edges. 5.1.5 asks the host for the frame elements around the element (`frames()`, now in both launchers' hosts), scrolls the window that shows it, and hit-tests the point on each frame element too. An element that no wheel can bring into view, or a frame covered at the point (a sticky header), is now a `TimeoutError` that says so.
- **goapi**: `goapi/pkg/myuri` has the same logic, pinned by `testdata/frames.json`. goapi has no handle on an element in a frame, so its launcher never had these faults: it refuses a node of another document, and its elements' offset is always 0.
- **Evidence**: `e2e/journeys/test_11_click_in_frames.py` clicks in five frames, one of them cross-origin, through the package and through bare Playwright. With the browser of fork.12 and myuri 5.1.0 all five fail on Linux and Windows, and the same clicks without `humanize` pass (run 52122136114 for the ordinary frame, 52089916928 for the other four). With 5.1.6 all of them pass on both (run 52122140122). A frame 8 px from the page's corner lost the click before a `fill` in 192 of 784 fills with 5.1.0 and in 0 of 784 with 5.1.6 (run 52117726819).
- **Found in review**: a click that also asks the frames made `fill` on a field in a covered frame time out, because the check before its focus click asked the field's window alone. That check now asks the frames too, and the field is filled without the click, as in the page.
- **Found in review, second**: with `frames()`, clicks that 5.1.0 made timed out in frames that show whole. `HIT_TEST_JS` cannot enter a closed shadow root, where challenge widgets put their frame, so it takes the shadow host as a cover. `FRAME_VIEW_JS` mixes a frame's size on the page with its layout size (wrong under a scale or `zoom`), and counts an `overflow` that does not clip: on an inline box, `display: contents`, an SVG `foreignObject`, or with a clip margin. The host now names no frames when it finds one of these around the target (`_FRAME_JUDGED`), so the click goes by the element's own window, as before. myuri's functions stay as they are (`humanize-smart-actions-are-myuris`). `test_a_frame_that_shows_whole_is_clicked_and_filled` holds 15 such places, for a frame of the page's origin and of another. Over these, above and below the fold, no click or fill that worked with myuri 5.1.0 fails (runs 52106262359 for main's launcher, 52106266652 before this fix, 52106270172 after). Two limits stay as they were with 5.1.0: such a frame below the fold is not scrolled to, and a click in a zoomed frame of another origin misses.
- **What misled**: a click that missed raised nothing, because each check passed in the frame's own window. The press beside the element showed only when a new TypeScript test failed once on main. Its frame lay 8 px from the corner, so a press missed a field 22 px high about one time in four, and never one of 30 px, as in the Python test of the same places. A first simulation of myuri cleared its aim, wrongly: it left the frame's position out, and passed the person's settings in the wrong argument. The traces of real presses showed the 8 px.
- **Not fixed**: #629. myuri 5.1.6 still takes a scroll as landed after two equal readings 50 ms apart.

## #855: a GPU display test left the fake X socket behind once

- **Symptom**: `TestStartGPUDisplayFailures/switches_the_VT` failed once in CI with `.X11-unix/X99 is left behind`.
- **Cause**: the test's fake Xorg, not the launcher. It switched the VT and then wrote its display number. `startX` checks the VT every 100 ms while it waits for that number, so a tick between the two killed the server before the number was known. `virtualDisplay.kill` cannot name the server's files then: it sends `SIGTERM` and the server removes them itself. The fake did not.
- **Why a user cannot hit it**: a real Xorg takes the VT before it reports its display, so the launcher does kill it in that state, but it removes its own socket. In xserver 21.1.13 `CreateWellKnownSockets` installs `SIGTERM` to `GiveUp`, before `InitOutput` takes the VT, and the number is written last (`NotifyParentProcess`). The Python and TypeScript launchers kill the same way.
- **Fix**: the fake removes its socket on `SIGTERM`. A second case switches the VT and never reports a display, so this path runs every time.
- **Evidence**: with the old fake, the test failed 1 of 300 runs under load on a Mac, 10 of 10 with a 0.3 s pause before the number, and the new case failed 3 of 3. With the new fake it passed 1000 of 1000 under the same load. On a 4-core Linux runner (48 in parallel, 32 busy loops) the old test failed 66 of 6000 and the fixed one 0 of 6000 (run 52090418193).

## #877: a CI check could not open the X server it had just used

- **Symptom**: `typescript (browser)` failed once (run 52094291774) in `tests/readonly-x11.test.ts`, after the browser had drawn: `xwininfo: error: unable to open display ":0"`.
- **Cause**: `ci/readonly_x11.sh` started its own `Xvfb :0` without `-noreset`, so the server reset each time its last client left. `check` runs `xwininfo` right after `xdpyinfo`, and a client that connects during the reset is refused.
- **Fix**: that Xvfb runs with `-noreset`. The launchers' own displays are not changed.
- **Evidence**: `xdpyinfo` then `xwininfo` in a loop under the script, in `ubuntu:24.04` (Xvfb 21.1.12, arm64) on two CPUs with six busy loops, 60 s per arm. `xwininfo` was refused 154 times of 942 with the old script, 0 of 14773 with the new one, and 249 of 1044 with the old one again.
- **What misled**: without the busy loops nothing was refused, in about 1000 loops, so an idle machine shows no fault. The only sign there is the speed: with resets the loop runs about 25 times slower.

## #873: a closed pull request's caches were no longer deleted

- **Symptom**: each closed pull request left its caches behind. #872 left 1.9 GB, which took the repository to 10.3 GB of its 10 GB, where GitHub may evict `main`'s build caches first (#500).
- **Cause**: `cleanup-pr-caches.yml` ran on `pull_request_target`, which GitHub [blocks by default in public repositories since 2026-12-02](https://blog.github.com/changelog/2026-12-02-github-actions-will-block-pull-request-target-by-default-in-affected-public-repo/). All 155 runs after that ended in `startup_failure` with no job.
- **Fix**: it runs on `pull_request`, where a branch of this repository gets the `actions: write` the job asks for.
- **Not covered**: a pull request from a fork or Dependabot (read-only token), and one closed with a merge conflict (GitHub starts no run). An Actions event policy that allows `pull_request_target` would cover forks, but it loosens a security default, and none of the 444 pull requests so far came from one.
- **Evidence**: closing #874 started both versions at once. The one on `pull_request` deleted its 2 caches (run 52090631242), and the one on `main` ended in `startup_failure` (run 52090631437).
- **What misled**: nothing turned red. The failed run belongs to a pull request that is already closed, the file had not changed since November, and the same workflow's runs for a deleted branch still succeeded.

## #869: a navigation ended before the driver knew the page's cross-site frames

- **Symptom**: right after `page.goto()`, `page.frame(name=...)` was `None` for an iframe of another site, once in 100 runs on a loaded machine. After `page.go_back()` to a page from the bfcache it was `None` every time.
- **Cause**: each new document of an iframe with its own process opens its Juggler channel again, which takes a round trip to the browser side. The process holds the frame's commit until then, which gives the driver its URL and name. Firefox tells the page that the frame has loaded without that channel, so the page's `load` could reach the driver first. On a return from the bfcache every process reports for itself, in no order.
- **Fix**: `PageHandler` holds a document's `load` until every frame inside has answered once on its channel (`FrameHost.caughtUp`), or the document goes. For a page from the bfcache the browser side binds the frames' processes as soon as the page names them (`findFrameHost`), because a busy process says late that it is back.
- **Tried and failed**: the first version paused the process's whole channel at `load`. A frame's `load` then waited for an answer in its own paused channel, and a page left during the wait hung, because the commit that ends the wait was in the paused channel too. Without `findFrameHost`, a return while the frame's process was busy still missed the frame 8 times of 8.
- **Evidence**: `driven-cross-site-frames.py` delays what the browser side sends to iframes by 300 ms. It fails 12 of 12 with the browser of fork.11 and passes 12 of 12 with the same browser and this Juggler (run 52052344789). In run 52052341491, with no delay, fork.11 missed the frame 8 of 8 times after `go_back()` and 1 of 8 after `reload()`; with one, 8 of 8 at every step. The fix missed none, and took about as long when nothing was delayed (`go_back()` 19 ms against 16). A return while the frame's process was busy took 102 ms against 17, because it now waits.
- **Playwright's own Firefox**: 0 of 8 at each step without a delay. It keeps the sites of a page in one process and has no bfcache, so there is one channel and one order.
- **What misled**: the issue blamed two unordered processes. A page cannot bring the fault about by keeping its iframe's process busy around its load (0 of 8), because by then the channel is open.

## #867: the bfcache guard failed once, and stock Firefox does the same

- **Symptom**: `driven-bfcache.py` failed in one of 91 CI jobs. The first page it went back to was loaded again, instead of coming from the back/forward cache.
- **Cause**: Firefox, not the fork. The guard left the page by `page.goto()`, and the parent process starts such a load before the page's process knows of it (`AttemptSpeculativeLoadInParent`). The page's process then sends two messages: the page has request X open (`SetSingleChannelId`), and X is that load (`DocumentChannelParent::Init`). When the server answers between the two, `AllowedInBFCache` takes X for another request of the page and refuses the cache. The guard's server is on the same machine and answers within milliseconds, so it sometimes hit the gap.
- **Fix**: the guard leaves its pages as a link does. The parent starts that load on the second message, so there is no gap. The browser is not changed: Firefox takes this path for every http(s) load the parent starts, and Camoufox behaves as it does.
- **Evidence**: an observer of `document-on-opening-request` held the page's process between the two messages for 80 ms, with an answer after 40 ms. Stock Firefox 159 and Camoufox both reloaded the page 40 times of 40. Without the hold, or with the answer after it, neither did (0 of 40 each). With the hold the old guard failed 10 of 10 and the new one passed 10 of 10; with the cache turned off the new one fails.
- **What misled**: the first failure was on the first page of a new browser, but later pages fail as often. A run of stock Firefox under Marionette also lost pages that left by themselves (19 of 1202). In a logged repeat each such loss was blocked by an `unload` listener, which Marionette's `ExecuteScript` adds to the page while a script runs.
- **Not covered**: the guard no longer checks that a page left by `goto()` is cached, because Firefox does not promise it.
- **Found on the way**: `page.goto()` could return before a cross-site iframe had its name (#869). The guard waits for the frame.

## #862: a failed install deleted the browser another program had just installed

- **Symptom**: two programs installed the same build at once, one failed, and the finished install of the other was gone. A `--replace` whose download failed left no browser at all. Found by reading the code, then reproduced.
- **Cause**: Python and TypeScript unpacked into the target folder itself, and on an error removed that folder whoever had filled it (`install_versioned` in `multiversion.py`, `installVersioned` in `multiversion.ts`). `--replace` removed the old install before the download.
- **Fix**: both unpack in `browsers/.fetch-<random>/tree`, as goapi did, and rename the whole tree into place. An install another process finished stays. With `--replace` the old one is moved aside only when the new one is unpacked, and moved back if the new one cannot move in. A folder without `version.json` is moved aside. Work folders older than a day, which killed installs leave, are removed by the next install.
- **goapi**: it already unpacked beside the target, but a target without `version.json`, left by an older launcher that was cut off, made every install fail with `file exists`. It now moves that folder aside too.
- **Not `tempfile.mkdtemp`**: since Python 3.13 its folder is private on Windows, and files moved out of it keep that ACL (see `write_atomic`).
- **Known limit**: an older launcher beside a new one still unpacks into the target, and can still delete it.
- **Evidence**: `test_install_beside.py`, `install-beside.test.ts` and `TestEnsureReplacesAFolderWithoutVersionJSON` run installs in real processes on one cache. On main the finished install is empty after the other one fails.
- **On Windows**: while a browser runs from the old folder, `--replace` cannot move it, fails with that folder's name and leaves it untouched. Measured on `windows-2025` with the fork.11 browser: winerror 32, with its working directory inside the folder or outside.
- **What misled**: a running executable alone does not stand in for the browser. A copy of `PING.EXE` running from the folder let Windows rename it.

## #864: the launcher read its own files with the locale's encoding

- **Symptom**: `ci.run_pythonlib` and `ci.run_typescript`, run on `windows-2025` for the first time, failed 24 and 20 tests. One was TypeScript disagreeing with Python about a preset.
- **Cause**: `load_presets` and `_generate_fontconfig` opened UTF-8 files without an encoding, so Windows' code page or a Latin-1 locale read `Amélie` as `AmÃ©lie`. TypeScript was the one that was right. The host GPU probe also decoded its child's output with the locale's encoding, so bytes it could not decode replaced the probe's error.
- **No page saw it**: with a Latin-1 locale over all 398 presets, 58 return a misread `preset['speechVoices']` from `generate_context_fingerprint`, and none has it in the init script or in the config. `_generate_fontconfig` runs on a Linux host only, so Windows users do not reach it.
- **Fix**: those reads and writes name UTF-8.
- **Also in the run**: the other failures were a `check-pack.mjs` that could not start `npm.cmd`, and tests that assumed Unix. Three TypeScript tests ran past 30 s because every WebGL draw read every value of two fpgen nodes from disk again (8 MB for `webgl`); the ids are now kept, and a draw takes 1.0 ms where it took 8.7 ms on a Mac, with the same result.
- **Evidence**: `test_text_encoding.py` replaces the default encoding with Latin-1 and fails on main on every host.
- **What misled**: the suites run on Linux only, where the default encoding is UTF-8, so nothing showed it.

## #860: a second first launch deleted the browser the first was still downloading

- **Symptom**: two programs made their first launch at about the same time, and the second deleted the download of the first. Found by reading the code, then reproduced.
- **Cause**: a launch deletes a cache folder that holds anything but no `.0.5_FLAG`, because such a folder is from before the versioned layout (`remove_incompatible_data` in `multiversion.py`, `resolveInstalledPath` in `pkgman.ts`). An install wrote the flag at its end, so the folder looked old for the whole first download.
- **Fix**: an install writes the flag before it puts anything else in the folder, in all three launchers. A folder without the flag is still deleted. An install that was cut off has no `version.json`, which is written last, so it does not count as installed and the next launch installs again.
- **Evidence**: `test_first_install_race.py` and `download-stream.test.ts` launch during an install: the folder is gone on main and stays with the fix. In run 51883032856 on `ubuntu-24.04` a Python launch beside main's goapi removed 4 of 5 entries, and goapi ended with `open .../download.zip: no such file or directory`; with the fix nothing is removed and the install ends well.
- **Not measured**: the goapi and Python pair on Windows. The two used different cache folders in that check.
- **What misled**: "cleaning old data" is right for a cache from before 0.5, so the message does not look like a fault.

## #858: Python and TypeScript launches at once lost the user's pinned build

- **Symptom**: after `camoufox set`, `config.json` could lose `pinned` and `channel`, and the next launch ran another build without an error.
- **Cause**: both launchers wrote `config.json` in place and took a file that does not parse for an empty config. A launch that read half a file then saved it with only its own `active_version`. Python also did not catch the `PermissionError` of a read during another launch's rename on Windows. And every change was a load, an edit and a save without a lock.
- **A second way to lose it, with one process**: `sync` and `set` wrote their files without `.0.5_FLAG`, so on a machine without an install the next launch deleted the cache and the choice in it.
- **Fix, Python**: every change goes through `update_config`, which loads, edits and saves under goapi's lock on `.config.lock` (`flock`, or `msvcrt.locking` of byte 0 on Windows). `get_active_path` decides again under the lock. The rules and bounds are those of #840.
- **Fix, TypeScript**: `updateConfig` has the same shape and replaces the file whole, but takes no lock, because Node's standard library has none.
- **Known limit**: of two changes made at once, one of them by TypeScript, one can still be lost. In tight loops TypeScript beside itself loses 4 to 7% of the edits on Windows and 24 to 47% on Ubuntu. The file stays whole and keeps the pin.
- **A missing file**: TypeScript's rename shows no file for a moment on Windows, and it holds no lock, so the second look under the lock found none either. Python and goapi therefore look again for up to 250 ms, as TypeScript does: on Windows only, for `config.json` only, and only where the flag exists. A first launch in an empty cache waits for nothing. `repo_cache.json` is left out, because every launch reads it and most caches have none; it is never locked for a read, and a launch goes on without one it cannot read.
- **What changes for a user**: a `config.json` that is there and cannot be read fails the launch. A `config.json` that is a symbolic link is replaced by a plain file, as goapi does. `camoufox set` or `sync` on a cache from before 0.5 now writes the flag, so the old files stay on the disk. `camoufox remove` on Windows tries again for 2 s while a file is in use, then names the file and exits 1. `remove` of the active build now updates `active_version` on Windows, where it compared a path with backslashes.
- **Evidence**: main against the fix in one job each, tight loops of two processes of 2 s, not real rates. Run 51882203721, 4 repeats on `windows-2025` and 3 on `ubuntu-24.04`. Lost pins with a Python writer beside a Python launch: 1478 of 18805 writes to 0 on Windows, 16082 of 100409 to 0 on Ubuntu. TypeScript beside TypeScript: 966 of 19559 to 0, and 27493 of 90021 to 0. Lost edits of two Python editors: 14835 of 29643 to 0, and 122688 of 192522 to 0; of a Python and a goapi editor, 4057 of 27746 to 0, and 38705 of 149700 to 0. Refused reads that Python raised beside a goapi writer on Windows: 1206 of 157294 to 0. Each of Python and goapi is refused the lock while the other holds it, on both systems.
- **Evidence for the missing file**: run 51882203721, before the second look, lost a pin in 2 of the 24 repeats of a TypeScript writer beside Python or goapi on Windows. The final run 51883339252 has 0 of 396 repeats beside Python and 0 of 396 beside goapi, which excludes a rate above about 0.4% of repeats at 95% (0.8% for each alone). Without the second look 3 of 184 repeats lost it (runs 51882203721 and 51883032856).
- **What misled**: a clean pair of 2 s proves little here. The missing file cost nothing in 159 of 160 repeats without the second look.

## #859: the TypeScript package could not be built on Windows

- **Symptom**: `pnpm install` in `typescript/` failed on Windows with `ERR_UNSUPPORTED_ESM_URL_SCHEME ... Received protocol 'd:'`.
- **Cause**: `scripts/copy-files.mjs` called `import()` with an absolute path, and Node reads the drive letter as a URL scheme.
- **Fix**: it passes a `file:` URL.
- **Evidence**: `windows-2025`, run 51879465283: main fails with this error; with the fix `pnpm install --frozen-lockfile` and `pnpm build` exit 0 and `dist/data-files` holds 17 of 17 files.
- **What misled**: nothing.

## #840: two goapi launches at once failed on config.json, or lost the user's choice

- **Symptom**: on Windows, one of two launches that fetched the browser together failed with `browser: write config.json: rename ... Access is denied`, although the browser was installed. Seen once in 24 goapi gates (run 51497655736).
- **Cause**: `saveJSONObject` (`goapi/pkg/browser/config.go`) renames a temporary file over `config.json`, and Windows refuses that while any process has the target open, a reader included. Two faults sat behind it. A goapi read during the rename fails with a sharing violation, and `loadConfig` took every read error for an empty config, so `activePath` saved a config without the user's pin. And every change was a load, an edit and a save with no lock, so two processes lost each other's change on every OS.
- **Fix**: every change goes through `updateConfig`, which reads, edits and saves under an exclusive OS lock on `.config.lock` (`goapi/internal/filelock`, moved from `mcpbrowser`). `activePath` decides again under the lock. A read error other than "not found" is returned, and a file that does not parse is read again for up to 250 ms. Windows also shows no file at all for a moment during the rename (62 ms at most in the runs), so a reader that finds none checks again under the lock when `.config.lock` exists. `repo_cache.json` is written and read the same way.
- **Why the rename and the read are also retried**: for access denied and sharing violation, on Windows, for up to 2 s. The lock cannot keep readers out, because no launcher's readers hold it. goapi readers take no lock either, except to check a missing file: a shared lock with a time limit has to poll, and overlapping readers could keep a writer out until the limit.
- **What changes for a user**: a `config.json` that is there and cannot be read now fails the launch, where goapi ran another build before. On a filesystem without file locks a change prints a warning and goes on without the lock.
- **Known limit**: TypeScript takes no lock, because Node has none. Since #858 Python takes the same lock, and both replace the file whole, but of two changes made at once, one of them by TypeScript, one can still be lost. Its rename also shows no file for a moment on Windows, under the lock too: goapi lost the pin once in 4997 writes beside a TypeScript writer (run 51882203721). In a cache with the compatibility flag, a missing `config.json` is therefore looked for again for up to 250 ms on Windows.
- **Known limit, in all three launchers**: an install ends by making its build the active one, whatever the user chose while it downloaded. A build pinned during a download is replaced in `active_version` when the download ends.
- **Evidence**: run 51876661895, main against the fix in one job each. 500 rounds of concurrent `Ensure` calls on `windows-2025`: 64 to 0 red rounds with 2 calls, 359 to 0 with 8; on `ubuntu-24.04` 0 before and after. The regression test for the lost choice fails 20 of 20 times on main and passes 20 of 20 with the fix, on both. The other numbers are tight loops of two processes, not real rates. On Windows, one goapi writer beside one goapi launch had 441 refused renames and 217 lost pins in 1598 writes, and two goapi editors lost 429 of 1170 edits; with the fix, no pair with goapi has a refused rename, a refused goapi read or a lost pin. The missing file cost 6 of 192 runs of a writer and a reader their pin without the second look, and 0 of 192 with it, although the file was missing in 2 of those (0 of 192 excludes a rate above about 1.6%). On Ubuntu goapi alone loses nothing. Beside a Python or Node writer, both of which wrote in place before #858, 7 goapi reads still found half a file after 250 ms, against 70464 on main.
- **Longest waits seen**: 1164 ms for the lock (bound 10 s), with two editors in a loop on Ubuntu. 350 ms for a whole change by one goapi writer beside a goapi reader on Windows (bound of a refused rename 2 s).
- **What misled**: the error names the write, so it reads as two writers. A single writer and a single reader are enough. The missing file showed in 1 of 10 repeats of a pair that had been clean, so a clean pair of 2 s proves little.

## #832: `viewport-no-rdm` read a 16 px scrollbar at a ratio of 1.25

- **Symptom**: `viewport-no-rdm.py` failed at random for its Windows identity: `launch page scrollbar 16/17 px, stock windows classic is 17` (run 51460746018). About 0.3% of drawn Windows identities hit it.
- **Cause**: the check, not the browser. It read the page's scrollbar as `innerWidth - documentElement.clientWidth`, two numbers that round apart. At a ratio of 1.25 a 17 px scrollbar is 21 device px, or 16.8 CSS px. With a content width of 1683 device px (1346.4 CSS px), `innerWidth` reads 1346 and `clientWidth` rounds 1329.6 to 1330.
- **Stock**: Firefox 159.0 on `windows-2025` reads 16 there too (runs 51869957861 and 51871220872). Across the widths sampled the old quantity reads 17 at a ratio of 1, 16 or 17 at 1.25, and 17 or 18 at 1.5.
- **Fix**: the guard and goapi's `TestWindowsScrollbarsFollowTheFontDraw` round once: `Math.round(width(100vw) - width(position:fixed; left:0; right:0))`. Both widths are unrounded layout widths, and their difference is within 0.5 px of 17 at every ratio of 1 and above. `100vw` counts the scrollbar only while the root's `overflow` stays `auto`. The box check (`offsetWidth - clientWidth`) stays: its width is the integer 200, so it cannot round away.
- **Tried first**: the difference in device px, against `Math.round(17 * devicePixelRatio)`. A context with a viewport reports a `devicePixelRatio` of 1 where the launch page reports the identity's, so the guard failed there (run 51871708546).
- **Evidence**: run 51872372678, on Windows build 51778759758 and on the Linux build of Tests run 51867038212. On Windows with the issue's identity (ratio 1.25, `innerWidth` 1346) the old guard fails with 16/17 px and the new one passes; the new one also passes at a ratio of 1 and on drawn identities, and the goapi test passes. It fails on a build whose Juggler puts a viewport context into Responsive Design Mode (0 px against 17 on both hosts, and 0 against 12 for the Linux identity on Linux), and on a Linux host whose Windows identity is left the host's scrollbar (`widget.non-native-theme.scrollbar.style` 0: 12/12 px).
- **What misled**: nothing in the browser. The box's scrollbar read 17 in the same launch that read 16 for the page, which pointed at the arithmetic.

## #831: the first legacy font name blocked a page for over 4 s on a Windows host

- **Symptom**: with `os="linux"` or `os="macos"` on Windows, the first font name on a page that is not a primary family name (`DejaVu Sans Condensed`) blocked the page for over 4 s. Every later name took 1 to 33 ms.
- **Cause**: for such an identity `font-other-names-sync.patch` reads every family's other names at the first miss, and the page waits for the parent. `gfxDWriteFontList::ReadFaceNamesForFamily` does two slow things there. It makes the family's face list, with one `IDWriteFontFamily::GetFont` for each of the bundle's 7615 fonts (3.2 to 3.4 s), then opens each of the 3850 real faces with `CreateFontFace` for its `name` table (2.2 s; run 51750464208). The names file has 3848 of them, because two pairs of Inconsolata instances share a file, an index and axis values. #345's table made the collection fast and holds neither.
- **Fix**: `browser/scripts/data/windows-font-names.tsv` holds each face's weight, stretch, style, PostScript name and the `name` records Firefox reads. The parent finds a font's row through `IDWriteFontList1::GetFontFaceReference`, which costs 11 to 13 ms for all 7615 fonts, and Firefox's own code decodes the records. If the file is not for the table's font bundle, both reads go to the font files as before, and the log says why. A single face without a usable row is logged too, and `windows-bundled-font-table.py` fails on one. [FONTS.md](FONTS.md#the-windows-font-table) describes the file.
- **Tried first**: a file with the `name` records only. The first name fell from about 5.5 to 3.3 s, because the face list still called `GetFont` (run 51748214425).
- **Known limit**: the host's own fonts whose family is not in the bundle are still opened one by one. On the runner that is 8 faces: 0.5 ms, or 134 ms from a cold disk (run 51716192982). A PC with many installed fonts pays for each of them.
- **Evidence**: old build 51429824231 against build 51758714145 in one job each (run 51766091250, `windows-2025`, without uBlock Origin). `other_names_stall.py`, 5 launches: the first legacy name went from a median of 7170 to 101 ms (Linux) and from 7143 to 101 ms (macOS), a Windows identity stays at 0 ms. 12 interleaved launches: 7124 to 66 ms and 7250 to 76 ms, with later names at 2 to 3 ms. The rest is mostly the decoding of all the records, once per browser (about 45 ms). With the host's file cache emptied first, 4 launches each: median 207 ms (163 to 1981) and 350 ms (153 to 603). That runner was slower than the one of the first measurement (4103 and 4161 ms, run 51718259146).
- **Same faces**: 945 aliases and 6447 `local()` names give the same faces and the same drawing on both builds, for a Linux and a macOS identity (same run). A changed record and a changed weight are both seen, and another bundle's file takes the slow path. `windows-font-table check` compares all 7615 fonts and the names of 3848 faces with the font files: 0 differences (run 51754697290). Ten deliberate breaks of the file each fail it (run 51758673829).
- **What misled**: the first native timing called `GetFont` before it started its clock, so it showed only the `CreateFontFace` half. Time each call alone in a new process. DirectWrite's PostScript name also differs from the file's record 6 for 369 faces (instances of variable fonts), so the file stores DirectWrite's.

## #847: ten patch guards failed on a Linux package

- **Symptom**: `e2e.yml` with `probe=patch_guard.py` on Linux build 51715746813 passed 125 of 135 guards (run 51728003372), while Tests on the same commit was green.
- **Cause**: the runner, not the browser. The probe had run on Windows and macOS packages only. Its Linux leg had no display, Mesa EGL, `xdotool` or unprivileged user namespaces, all of which the guard job of `tests.yml` sets up, and a `build.yml` package has no uBlock Origin selfie.
- **Fix**: the Linux leg installs the same packages and allows the namespaces. The probe runs each group under Xvfb and generates the selfie first when the package has none.
- **Evidence**: the same package then passes 135 of 135 (run 51734496627).
- **What misled**: `offscreen-webgl2-follows-canvas` and `webgl-spoofed-limit-cost` report a missing WebGL context, which reads like a broken spoof.

## #846: the `local()` guard kept a localized font name as its control on macOS

- **Symptom**: on a hosted macOS runner, `context-font-local-routes.py` failed with `黑體-繁: kept by the context list, but hidden from local, local after url, worker local, worker local after url` (e2e run 51626743626).
- **Cause**: the control was the last loadable candidate, which on macOS is a localized name of `Heiti TC`. `measureText` finds a family by any of its names; the `local()` gate asks for the matched face's family name, which the guard's list did not hold.
- **Fix**: the control is an ASCII name, so a family's own. The browser is unchanged: no drawn list has a localized name without its family. Only the `sonoma` base in `font-bases.json` has localized names, and each comes with its family.
- **Evidence**: red in the run above. With the fix, 3 of 3 runs pass on Windows, where the control is `Wingdings` (run 51711573795, build 51429824231), and it passes on macOS x86_64 (run 51711650244). A repeat there hung with no output and is not explained (#822).
- **What misled**: the message reads like a `local()` route that ignores the context's list. The guard already left out the other name that is not its face's family, a weight's (#787), and passes on Linux and Windows.

## #853: the media devices guard failed when example.com did not answer

- **Symptom**: `Patch guards: spoofing` failed on Tests run 51729017095: `media-devices-coherence.py` stopped at `Page.goto: NS_ERROR_CONNECTION_REFUSED`.
- **Cause**: the guard opened `https://example.com/` in each launch, only to have the secure context `navigator.mediaDevices` needs.
- **Fix**: the guard serves an empty page on `http://127.0.0.1`, which is a secure context as well. Its checks are unchanged.
- **Evidence**: with `example.com` pointed at a closed port on the runner, the old guard fails with this error and the new one passes 5 of 5 times (run 51735283637). With the site reachable both pass (run 51734962565).
- **What misled**: nothing. The memory growth shards wait for the guards, so they did not run either.

## #851: the memory growth test measured an idle process

- **Symptom**: `Memory growth 2/2` failed on Tests run 51716088936, on a change to documents and one hand-run script: `the content process died churning worker at n=150`.
- **Cause**: `_churn` took the first process named `Web Content` while the page was on `about:blank`. The churn page is on `http://127.0.0.1`, which Firefox runs in the site's own process (`Isolated Web Co`), so the test measured a process with no work. Firefox ends such a process once it holds no page, and the test called that a death. Nor could the test see a leak: every mechanism read as noise.
- **Fix**: the test asks the browser for the process of the churn page, takes the baseline there on the same page with no iterations, and checks after the churn that the page is still in it. A control page that keeps 38 MB must be seen. No threshold changed.
- **Evidence**: the churn ran in another process than the measured one in 16 of 16 launches (diagnostic run 51726245565). In 417 launches the `about:blank` process was gone 9 times by the end of the churn, the page's process never. The control reads -1.4 MB with the old test and 38.8 to 39.0 MB with the new one (run 51727176191). With the back-forward cache off the `about:blank` process always exits: there the old test failed with this message in 2 of 2 runs, and the new one measured 8.1 and 11.2 MB (run 51728672088). What makes Firefox drop the old page with the cache on was not established.
- **What misled**: the message names daijro/camoufox#762, a runaway page, and the growth readings near 0 MB were skipped with a reason that reads like good news.

## #844: the Windows font probe measured codepoint fallback before the charmaps were loaded

- **Symptom**: with a host font that qualifies, `probe_windows_fonts.py` still ended `unscored`: `the codepoint measured its own tofu floor in the BARE launch`. The control U+FC08, which the host's Courier New covers, was blank too.
- **Cause**: in a content process `gfxPlatformFontList::GlobalFontFallback` skips a family whose charmap is not loaded and starts loading it in the background (`gfx.font_rendering.fallback.async`, on by default). The probe measures once, at page load.
- **Fix**: the probe turns that pref off in its three launches, as the launchers do for a Linux identity and for one of another OS than the host's. Reading again after a wait was not chosen: a blank codepoint is the passing result under a mask, so a wait that is too short reads as a pass.
- **Evidence**: on the build PC, build 51291986730. One bare launch with the pref on: U+FC08 blank in three samples, drawn at 0.86 s. One with it off: drawn in the first sample. The probe: `unscored` before, 11 of 11 `pass` in two runs after. The table is in [`fonts-gating.md`](fonts-gating.md).
- **What misled**: the font was installed for one user only, so the blank codepoint first read as a browser that cannot see per-user fonts. The blank control showed that the reading said nothing about per-user fonts. The earlier readings on that host (U+05EF, #87) did render with the pref on, so the probe looked sound.

## #841: the wheel guard failed for identities with a fractional devicePixelRatio

**Resolved by:** the PR that refs #841.

**Symptom.** `driven-wheel-notches.py` went red at random: `an arrow key scrolled the scroller 57.6 px: three lines of 8 to 40 px, in half pixels, were expected` (run 51497422206, a Windows host).

**Root cause.** The guard drew a random Linux identity and accepted a step only in half CSS pixels. A line is a whole number of device pixels, so at a ratio of 1.25, 1.5 or 1.7647 its CSS height is another fraction. Which of these failed depends on the host's line height. On a Windows host the old verdict was red at all three (run 51510278432), 124 of 1500 drawn identities, about 8%; at 1.25 and 1.7647 its exact comparison of the scroll distance failed there too, on float rounding (345.6000061 against 345.5999908). On a Linux host, where the guard page's line is 20 px at 1, 1.25 and 1.5, it was red only at 1.7647, 16 of 1500, about 1% (run 51599977302). The browser was right: stock Firefox 159.0 reads the same lines at all four ratios.

**Fix.** The guard checks that the line is a whole number of device pixels and compares distances to one app unit (1/60 px), the unit Gecko keeps lengths in. It launches once at 1 and once at 60/34, instead of drawing the ratio. 1.25 was tried as the fractional ratio and dropped: the guard page's `sans-serif` line is 20 px at 1.25 on Linux, 25 device pixels, so that launch passed the old check too.

**Evidence.**

- Stock and this browser, with real XTest notches and one DejaVu Sans web font, agree on the step, the event fields and the distance at 1, 1.25, 1.5 and 1.7647, with stock's ratio set by `layout.css.devPixelsPerPx` and by `Xft.dpi` (run 51597322230; the table is on #841).
- Verdict tests with those readings are red at 1.25, 1.5 and 1.7647 on the guard before the fix, and green after (`ci/tests/test_wheel_guard_line_height.py`).
- The new guard passed 20 of 20 runs on Linux (run 51599977302) and 5 of 5 on Windows (run 51599977614).

**What misled the investigation.** A stock Firefox with a fresh profile took no input at all until the terms-of-use bypass prefs were set, so the first comparison read 0 px on every stock arm. `xrdb -merge` on an Xvfb with no other client is lost when `xrdb` exits, so the first `Xft.dpi` arm ran at a ratio of 1.

## #824: browser tests missed their deadlines on the hosted Windows runner

- **Symptom**: e2e run 51075269559, job 157706003637: four goapi launches in a row took 12 to 20 s (median 0.44 s), `TestDownloadOnDownload` failed its 10 s `goto` limit and `TestElementBoundingBox` its 30 s test context.
- **Cause**: the runner, not the browser. About 9 minutes into a job the Storage Service (`StorSvc`) scans the disk, and file writes and browser steps stall for about a minute. A control with nothing of Camoufox in it (a 16 MiB file, written and read back) went from 0.1 s to as much as 8.5 s in the same seconds. GitHub disables the service on its Windows images because it "wakes up in 700-800 sec and scans all files" ([runner-images#8388](https://github.com/actions/runner-images/pull/8388); it was "the most significant Disk IO consumer", [#8164](https://github.com/actions/runner-images/issues/8164#issuecomment-1755098343)), but Server 2025 x64 keeps it since [5e69d9c2](https://github.com/actions/runner-images/commit/5e69d9c205ed456125b67b18e4c5ac9f62a79b02), which added WSL2 to that image and gives no reason. Our per-process I/O samples did not show the service's disk use.
- **Fix**: the Windows leg of `e2e.yml` disables and stops `StorSvc` before anything else. No launcher change, no longer deadline, no retry.
- **Evidence**: paired jobs that launched for 20 or 75 minutes beside the control. With the service running, a `goto` passed 10 s in 5 of 8 jobs (worst 15.3 s). With it disabled, in 3 jobs, the worst `goto` was 5.5 s and the worst launch 3.9 s. The rule fixed beforehand (no control write over 1.1 s and no step over 3 s in minutes 8 to 11) was **not** met: in those minutes one job still had four control writes of up to 2.0 s and a 4.1 s `goto` while Windows was installing updates, and another one write of 1.4 s during a Defender scan that followed its platform update. The 12 to 20 s launches were never reproduced (worst 6.9 s), and the link to the failed job rests on when its launches fell in the job.
- **What misled**: the first measurement saw `TiWorker`, `TrustedInstaller` and Defender updates in the slow minutes, with one `svchost` unnamed, and blamed Windows update maintenance. Stopping that maintenance left the stall unchanged in 3 of 3 jobs; naming the services of each `svchost` showed `StorSvc`.

## #825: a canvas-noise launch's toDataURL went unrecorded

**Fixed by:** PR #835, which records the read in `HTMLCanvasElement::ExtractData` (`canvas-spoofing.patch`). **Found by:** the headless comparison work (#812).

**Symptom.** On a launch whose canvas the RFP placeholder covers, a page that read a 2D canvas only with `toDataURL()` had no `canvas` row in the Tracking Observer. The headless comparison could therefore answer `PASS` for a page that reads the canvas that way in one mode only.

**Root cause.** `ImageEncoder::ExtractDataInternal` takes its placeholder branch first: it encodes `GeneratePlaceholderCanvasData` and never calls the context's `GetInputStream`, so `CanvasRenderingContext2D::GetImageBuffer`, which holds the record, never runs. #199 fixed the same shape for `getImageData` and `readPixels`. `toBlob` asks `GetImageBuffer` for the pixels even under the placeholder, so it was recorded.

**Fix.** `HTMLCanvasElement::ExtractData`, the only caller of that synchronous path, records the read when the answer is the placeholder and the canvas has a 2D context. The placeholder answer never reaches `GetImageBuffer`, so one `ExtractData` call records once. `ToDataURLImpl` calls `ExtractData` twice for an invalid `-moz-parse-options` string, and the drain window merges the two. It runs on the main thread. A worker's `OffscreenCanvas` has no `toDataURL`; its `convertToBlob` goes through `GetImageBuffer`, where the record is dropped for want of a document, as before.

**Evidence.**
- `test_observer_records.py` makes one canvas read per launch (`probe_canvas_read.html`) and compares each count with `getImageData`'s. A covered `toDataURL` of a WebGL canvas, or of one whose `getContext('2d')` threw, must count none.
- Red on main's browser (run 51497229971): `{'getImageData, covered': 1, 'toDataURL, covered': 0, 'toDataURL, uncovered': 1, 'toBlob, covered': 1}`.
- Green on the patched build (run 51520259863): `{'getImageData, covered': 1, 'toDataURL, covered': 1, 'toDataURL, uncovered': 1, 'toBlob, covered': 1}`.
- The counts are drain windows with a read, so they show a missed read, not two records from one call.

**What misled.** #199's entry said `toDataURL` and `toBlob` were recorded under the placeholder; only `toBlob` was. The covered-launch probe left `toDataURL` out so that it would not stand in for the other reads, and the probe that calls it runs without the placeholder, so no arm read a covered `toDataURL`. The fix's first build failed on `'AccessObserverDom.hpp' file not found` (run 51513131460): `camoucfg/moz.build` lists it under `EXPORTS`, but no `DIRS` builds that directory, so each directory that includes it needs its own `LOCAL_INCLUDES += ["/camoucfg"]`.

## #345: another OS's identity on a Windows host started and opened tabs slowly

**Resolved by:** the PR that refs #345.

**Symptom.** With `os="linux"` or `os="macos"` on Windows the first page took about 12 s, against 2 s for a Windows identity, and a new tab 5.5 s against 0.4 s (run 51460746293, without uBlock Origin). Each page process used about 3 s of CPU before its first layout.

**Root cause.** Such an identity turns on the 1616 bundled font files. `gfxDWriteFontList::CreateBundledFontsCollection` gave them to `CreateCustomFontCollection`, and DirectWrite opened and parsed every file, in every process. A Windows identity uses the system collection and pays nothing.

**Fix.** DirectWrite needs five properties of a face to build the same collection: family name, face name, weight, stretch and style. `browser/scripts/data/windows-font-table.tsv` holds them, written by DirectWrite itself (`windows-font-table.cpp`), and `BundledFontTable.hpp` builds a font set from it without opening a file. When a file name or size in the folder differs, the browser reads the files as before and logs why. [FONTS.md](FONTS.md#the-windows-font-table) says when to make a new table.

The launchers no longer set `fission.webContentIsolationStrategy` to 0 there, so a cross-site iframe has its own process again. A new site in a tab and a page of cross-site iframes cost what a process costs, more than with the pref (`windows-font-table-keeps-site-isolation` in `ci/tribal-rules.yml`).

Tried and left out, timed outside the browser with a control of 2.8 to 3.5 s (runs 51402919678 and 51409297882):

- `IDWriteFontSetBuilder1::AddFontFile` still parses the files: 15% faster.
- A font set with every property of a face took 0.9 to 1.0 s, against 0.18 s with the five.
- Making single faces from file and index saves another 0.17 s, but needs new fields in the shared font list and a second path wherever a face is made.

**Evidence.**

- The collection has the same 825 families and 7615 fonts, in the same order, with 0 differences in names, metrics, axes and glyphs. Six deliberate breaks of the table are each reported (run 51423198178). In the browser every font name of a Linux and a macOS identity (358 and 538) draws the same on both builds (run 51460746293).
- `windows-bundled-font-table.py` is red on the build before the fix, 51291986730 (run 51423198178), and green on build 51429824231 (run 51460746018).
- With uBlock Origin and its compiled lists, as a release ships, medians of 8 interleaved rounds (run 51469029426): the first page went from 15.9 to 2.8 s and a new tab from 7.1 to 1.5 s (Linux) and 1.8 s (macOS). A Windows identity on the same runner took 2.3 and 0.56 s.
- A new tab is still slower than a Windows identity's. Building the font set costs about 0.2 s in a process, a new tab starts two, and in the first seconds they compete with the browser's own startup. After 8 s of rest a new tab takes 0.77 against 0.43 s (run 51479030204).
- The launchers' tests that no launch sets that pref fail on the code before, for a Linux and a macOS identity on a Windows host, in all three languages.
- 360 launches of the build, no hang and no failure (run 51469029426).

**What misled the investigation.**

- An uninterrupted wait of 5 to 6 s stayed on one page per launch and looked like fonts. It was uBlock Origin compiling its filter lists: a raw build does not carry the compiled ones. Without them 24 of 24 launches waited, a Windows identity's too, and with them 0 of 24 (run 51469029426). Measure with `fetch-ubo.py inject`.
- `system-font-alias-stall.py`'s first layout became 225 ms longer, as if the cost had moved there. The parent does the same font work for it as before. The page now comes about 8 s sooner, while the browser is still starting, and shares the parent's main thread with that. 12 s after launch both builds take 1.98 s (run 51479210139).
- A debugger that takes stacks stops the browser: 21 s of one 21.7 s launch were the capture.
- The first Windows-identity launch on a fresh runner draws 781 of 4020 text samples differently from every later launch of either build. An A/B of faces needs a second launch of the old build as its control.

## #837: the Windows font probe looked for font directories that no longer exist

- **Symptom**: `probe_windows_fonts.py --self-test` failed with `bundle/fonts/{macos,linux} are extracted (make fonts-extract)` on an extracted bundle, and `--repo-root` always ended in `FATAL: bundle directory not found`.
- **Cause**: both named `bundle/fonts/macos` and `bundle/fonts/linux`. The bundle now keeps one directory per group of OSes (`browser/bundle/FONTS-README.txt`), and `package-windows` bundles the Windows fonts too, which the script's comments denied.
- **Fix**: both read `browser/bundle/fonts` as a whole, because a Windows package bundles every group. The comments no longer describe a package without Windows fonts.
- **Evidence**: on the build PC, with the 1616 fonts of build 51291986730, the self-test exits 1 at cde432d9 and 0 with the fix. The measurement on that package is in [`fonts-gating.md`](fonts-gating.md): 7 host-only families, all refused, and a codepoint half that cannot run.
- **What misled**: `--bundle-dir`, the normal way to run the probe, reads the package itself and kept working, so #837 was first filed as stale comments only.

## #833: `headless="virtual"` could not start under WSLg

- **Symptom**: `CannotExecuteXvfb: Xvfb did not report a display (got b'', exit=1)`, with nothing about why.
- **Cause**: WSLg mounts `/tmp/.X11-unix` read-only, so Xvfb cannot create its socket on any number: each launcher starts it with `-displayfd` alone (`VirtualDisplay.get()` in `virtdisplay.py` and `virtdisplay.ts`, `startVirtualDisplay` in `virtdisplay.go`), and sent its stderr to `/dev/null`.
- **Fix**: there, the three launchers start Xvfb with `-nolisten unix` on an explicit number from :99 to :199, and `virtual-gpu` raises on a read-only mount (Xorg is reached by path, and Xorg.wrap starts it as root, so a folder only root can write to is no refusal). Outside debug, every exit before a display is reported now quotes the last 4 KiB of the server's stderr, kept in an unlinked file so that the server cannot block on it. The decision is [`displayfd-not-lockfile-scan`](../ci/tribal-rules.yml).
- **Tried and dropped**: `-nolisten unix` with `-displayfd` choosing the number. WSLg's `X0` has no abstract socket, so it chose `:0`, and other programs' `DISPLAY=:0` then reached the hidden Xvfb.
- **Evidence**: in an `ubuntu:24.04` container under `ci/readonly_x11.sh`, `VirtualDisplay().get()` raises the symptom with `main`'s launcher and returns `:99` with `X0` still `:0` with the fix. `tests.yml` launches the browser there with all three launchers.
- **What misled**: a failing Xvfb writes about 12 MB, one block per display number, so the one line that says why is easy to lose. The first version of the fix passed CI and 9 of 9 mutations with two bugs: it told a taken number by reading `/proc/net/unix` after its Xvfb had exited, which fails when the holder has stopped by then, and its tests used a fixed fake of that file that could not show the race; and it refused `virtual-gpu` wherever the launcher's user could not write the folder, although Xorg runs as root.

## #828: the resolver picked a Playwright suite above pythonlib's ceiling

- **Symptom**: run 51306318786 resolved `v1.65.0` against a `<1.63` ceiling, with only a WARN; the skiplist audit then failed with `No module named 'playwright._impl._browser_type'`, and the Playwright, e2e, leak and growth steps were skipped.
- **Cause**: `firefox_pinned_by()` returned `None` for any exception, so a failed request dropped a tag without a word. `resolve()` tested above the ceiling when no suite was left below it. `pins()` also read only the 10 newest tags before the ceiling filter, and `v1.62.0` was already the 10th. That requests failed in that run is inferred: nothing logged them.
- **Fix**: only a 404 leaves a tag out; any other error uses the built-in table and logs it. `pins()` applies the ceiling before its limit, to the table too. No suite below the ceiling is a `SystemExit` naming it.
- **Evidence**: four tests in `ci/tests/test_ci.py` with a faked `http_json` fail on the old code (a short list instead of the table, `v1.74.0` instead of `v1.62.0`, no `SystemExit`) and pass now.
- **What misled**: run 51230253044, with the same code, chose `v1.62.0`, so the resolver looked right.

## #788: every new site took about 3 s on a Windows host with another OS's identity

**Resolved by:** #788, for page loads. The cause itself was #345, whose fix removed the pref below from the launchers.

**Symptom.** With site isolation back in a driven browser, `driven-cross-site-frames.py` needed minutes on Windows. A launch with `os="linux"` took 2.8 to 2.9 s for each new site, and 8.0 to 8.5 s for a page with four cross-site iframes, against 0.03 to 0.12 s on the build before the sync.

**Root cause.** With a Linux or macOS identity on Windows every process builds DirectWrite's index of the bundled fonts before its first layout (`gfxDWriteFontList.cpp`, #345). Before the sync Juggler kept a page's sites in one process, so only the first page paid. Site isolation starts a process per site.

**Fix.** The three launchers defaulted `fission.webContentIsolationStrategy` to 0 for that host and identity, until #345 removed the cause and the default with it (`windows-font-table-keeps-site-isolation` in `ci/tribal-rules.yml`). Spare processes (`dom.ipc.processPrelaunch.enabled`) were measured and left off: the four-iframe page still took 3.5 to 3.7 s, because there are three of them.

**Evidence.** Run 51279369938 on Windows build 51230241036: the response came after 10 ms and the commit after 2.8 s, all of it process start. With `gfx.bundled-fonts.activate` 0 and nothing else changed, a new site took 0.13 to 0.18 s. Red to green in run 51292512222, same build, three launches of each: with the pref back at 1 the third and fourth sites took 2.8 to 2.9 s and the four-iframe page 7.8 to 7.9 s, with a new process for each site. With the launchers' default no process was started, the sites took 0.03 to 0.3 s and the page 0.14 to 0.31 s, apart from waits of 0.9 to 5.5 s that fell on at most two of a launch's pages. A wait of that kind is in the build before the sync too (run 51279369938). It fits uBlock Origin's hold on page requests while it compiles its lists (`ubo-lists-pinned-to-bundled`), which was not proven. All 111 guards that apply on Windows passed in the same run.

**What misled the investigation.** The guard run printed one timeout for one guard, which looked like that guard's own fault. It had a fault, and the slow navigation under it showed only when phases were timed on both builds.

## #788: three patch guards were red on Windows, and the browser was not at fault

**Resolved by:** #788.

**Symptom.** The first full guard run on a Windows build of the 18b9d659 sync (e2e run 51255371685): `context-hevc.py` failed 8 checks, `driven-cross-site-frames.py` ran into its 600 s limit, and `headless-gpu-webrender.py` found software WebRender.

**Root cause.** Each guard expected something stock Firefox does not do on that host.

- On Windows Firefox takes HEVC as supported until its GPU process has reported its codecs (`RemoteMediaManagerChild::Supports`). Headless had no GPU process before `layers.gpu-process.allow-headless`, so the guess was never corrected, and the guard took it for the host's answer.
- With no position override and location denied in Windows, Firefox asks the person at the machine, and the request's `timeout` starts only after the answer. The read after the override was cleared never came back.
- Firefox refuses a hosted runner's GPU, with a window too.

**Fix.** `context-hevc.py` takes the host's answer once it is final. `driven-cross-site-frames.py` ends that one read after 5 s, and still needs the same page to have read the override first. `headless-gpu-webrender.py` compares headless with stock Firefox with a window on the same host, feature by feature. On a host that decodes no HEVC only the launch that claims yes tells a context's own answer from the launch's, and on one whose GPU is refused the last guard does not check hardware drawing.

**Evidence.** Stock with a window went from supported to not supported after 189 and 194 ms, stock headless never did, and with that pref on it did after 174 and 133 ms. Stock, Playwright's Firefox and both Camoufox builds gave no answer to the cleared read, and all of them did with `geo.prompt.open_system_prefs` off (run 51268622977). The fixed guards are green on build 51230241036. `headless-gpu-webrender.py` is red on the build before the sync, and `context-hevc.py` is red when a context's own state is left out (run 51279369938).

**What misled the investigation.** `context-hevc.py` had been green on Windows, on a guess.

## #823: a removed iframe's `screen.orientation` answered where stock throws

**Resolved by:** #823.

**Symptom.** Found by reading while fixing #821. A page that keeps an iframe's `screen.orientation` and removes the iframe read the identity's `type` and `angle`; stock Firefox throws `NS_ERROR_UNEXPECTED` for both. One `try`/`catch` told the two apart.

**Root cause.** `screen-orientation-spoofing.patch` returned the config's value before `ScreenOrientation::GetType` and `GetAngle` looked for the document's browsing context. A removed iframe's document has none, and that is where stock throws. The launchers set both keys on every launch.

**Fix.** Both getters do stock's work first, its throw included, and then return the config's value, which each reads once per process (#821).

**Evidence.** `detached-window-stock-values.py` now runs one page in Camoufox and in stock Firefox and compares the removed frame's values. Red on Windows build 50993558062, twice each in e2e runs 51220499328 and 51223103342: `portrait-secondary` and 180 against `throws NS_ERROR_UNEXPECTED`. Green on Windows build 51230241036, in e2e run 51255371685. `getter-cost-parity.py` times `screen.orientation.angle` too: at most 1.06x stock's cost there, scaled by the control (run 51268622977).

**What misled the investigation.** The guard existed and was green: it compared four values with recorded numbers, and orientation was not among them. With the stock arm, `colorDepth` and `pixelDepth` were red on that build too, which looked like a second bug: the build is of the cfb337ba sync, and upstream's fix for those two came with 18b9d659.

## #821: `screen.orientation.type` cost over twice stock's on Windows

**Resolved by:** #821.

**Symptom.** `getter-cost-parity.py` on Windows build 50993558062: `window screen.orientation.type: 111 ns vs stock 44 ns` (e2e run 51062803288), 2.28x once scaled by the control. The limit is 2x. Run 51014471585 read 89 against 39 ns on the same build, 1.74x scaled, and two runs between them were green.

**Root cause.** Since `821979a0` every launch sets `screen:orientation`, and `ScreenOrientation::GetType` called `MaskConfig::GetString` on each read, which returns a new `std::string`. `landscape-primary` has 17 characters, over the 15 that MSVC's and libstdc++'s strings hold without a heap allocation, and it was then compared with the names. This is read in the code; the allocation was not timed on its own.

**Fix.** The value is resolved to an `OrientationType` once per process, which is safe because `CAMOU_CONFIG` is parsed once and no per-context store or setter holds an orientation. It is returned after stock's own work, as `WorkerNavigator::GlobalPrivacyControl` does. Returning it first was rejected: a getter that skips stock's work can fall under the guard's lower bound (half of stock's cost), as `screen.width` once did. An unset key still gives stock's answer, and an unknown value still gives `portrait-primary`.

**Evidence.** The old and the new `GetType`, compiled against `MaskConfig.hpp` with stand-ins for Firefox's types, give the same answer for an unset key, the four names, an unknown value, an empty string and a number, with and without RFP. On Windows build 51230241036 the guard is green on both bounds (e2e runs 51255371685 and 51268622977). In the second, `screen.orientation.type` took 40.0 ns against stock's 32.3, 1.09x once scaled, and 39.4 ns, 1.05x, in a context with its own identity.

**What misled the investigation.** The guard used this getter as its unspoofed control (#787, below), and its verdict changes between runs on one build because the cost sits near the limit.

## #788: a headless Linux window reported a height its config did not claim

**Resolved by:** #788. The decision is `maximized-linux-window-keeps-its-recorded-height` in `ci/tribal-rules.yml`.

**Symptom.** `typescript (browser)` in Tests run 50984980152, on the 18b9d659 sync: `window.outerHeight: expected 1080 to be 1061`. The config claimed 1061. The page read 1080 headless and 1061 under Xvfb. It never reached main.

**Root cause.** Upstream opens a headless Linux window maximized when it is as wide as the claimed screen and at least 0.9 of its height (`fillsClaimedScreen` in `CamoufoxWindow.sys.mjs`), because such a window has no shadow around it. `HeadlessWidget::ApplySizeModeSideEffects` then gave a maximized window the whole available area. In 667 of 1305 such draws the recorded window is shorter than that.

**Fix.** The window is still maximized, and `ClaimedMaximizedHeight` (`window-frame-headless.patch`) gives it the claimed height where the claimed window meets that rule. Rejected: expecting the available height in the test (headless and headful would differ), writing that height into the config (it replaces the record), and not maximizing (the page reads `outerWidth - innerWidth` 52 where the records have 0).

**Evidence.** `gnome-window-frame-headless.py` expects a 1920x1043 window to read 1920x1043, at `devicePixelRatio` 1 and 2, with no side frame. Upstream's version of the guard asserts 1080 for the same window and passed in that run, which is the red. A 1600x900 window that is maximized later still fills 1920x1080.

**What misled the investigation.** Upstream's own guard was green, because it asserts the height that replaces the recorded one. Only a test that compares the page with the config saw it.

## #788: goapi kept the iframes of a document its page had left

**Resolved by:** #788.

**Symptom.** Found by reading during the 18b9d659 sync, then by the test below. After a navigation `Page.Frames()` could still list the last document's iframes, whose execution contexts are gone.

**Root cause.** Since the sync, `PageHandler._forgetFramesIn` drops a frame's children when its next document commits and sends the client no `Page.frameDetached` for them, because Playwright drops them itself at that event. goapi removed a frame only on `Page.frameDetached`.

**Fix.** goapi's `Page.navigationCommitted` and `Page.frameDetached` handlers forget the frame's descendants (`dropChildFramesLocked`), as Playwright does.

**Evidence.** `TestACommittedDocumentDropsTheFramesOfTheLast`, red without the change: after a frame's own navigation, and after a frame was removed, the list still held the frame that was inside it. Green with it.

**What misled the investigation.** goapi's page-level state looked complete: it handles every execution context that is destroyed, which Juggler still reports one by one. Only the frame list depends on what the client does by itself. The first fix covered the commit alone; a removed cross-site iframe leaves its inner frames in the same way.

## #788: the GPU probe dropped the render node a caller names

**Resolved by:** #788. Refs #791 (the launchers do not set the variable themselves).

**Symptom.** Found by reading. With `CAMOU_HEADLESS_RENDER_NODE` in the launch's `env`, a headless Linux browser of this version draws on that GPU, and the identity would have claimed `llvmpipe`.

**Root cause.** The probe that reads the host's GPU runs without the variables the launcher adds, and drops every `CAMOU_*` one. This is the only one of them that chooses a device, and it is new in 18b9d659.

**Fix.** Python, TypeScript and goapi keep that one variable in the probe's environment, and so in its cache key.

**Evidence.** One test per launcher, red before: the probe's environment was empty. Green after. Not measured on a GPU: no hosted runner has one.

**What misled the investigation.** Nothing: the maintainer's reading in the issue named it.

## #811: goapi's `Connection` recorded why it ended with no synchronisation

- **Symptom**: `go test -race` reports a data race on `Connection.closeErr` when a write fails while other calls are pending; those calls read `juggler: connection closed` instead of the write's error.
- **Cause**: the read loop assigned `closeErr` outside `closeOnce`, while a pending `Call` or `Err` read it after `closed` was closed by whoever got there first. `Close` with calls pending could already do this; closing on a failed write added a second way.
- **Fix**: `closeErr` is set inside `closeOnce`, before `closed` is closed, so the first to end the connection records the reason, and `Err` reads it only once `closed` is closed.
- **Evidence**: `TestTheReasonForClosingIsWrittenOnce` under `-race`: `WARNING: DATA RACE` and `call: juggler: connection closed` before, green after. CI runs `go test` without `-race`, so there the test only checks the error each call reads.

## #811: goapi's `Page.Close` returned while `Pages()` still listed the page

- **Symptom**: `camoufox mcp`'s `tabs` list failed with `cannot find session with id` right after a new tab that failed to load, seen once on a hosted Linux runner (run 51119612814).
- **Cause**: Juggler answers `Page.close` before `Browser.detachedFromTarget`, and only that event removed the page from its context. A list taken in between asked a session that was gone.
- **Fix**: `Page.Close` removes the page once the browser accepts the close. The polling loop `CloseTab` had for this is gone. `Close` and the detach handler also call `finish` before `dropPage`: `publish` checks `closed` and then appends, so the other order could list a dropped page again, and after a detach nothing would remove it. That ordering was found by reading; it was not reproduced and has no test of its own.
- **Evidence**: `TestAClosedPageIsNotListed` answers `Page.close` and never detaches: `after Close returned, 1 pages listed` before, green after.
- **What misled**: the close of a tab on request waited for the list to drop it, so only the failed-load path showed it.

## #811: a call a browser's exit failed could return before `Done` was closed

**Resolved by:** #811.

**Symptom.** Found in review: `camoufox mcp` waited 200 ms after every failed tool call to learn whether the browser had exited.

**Root cause.** `Connection.readLoop` (`goapi/pkg/juggler/dispatcher.go`) failed the pending calls first and closed `Done` as it returned, so a caller could see its error while the connection still looked alive. A failed pipe write returned its error and left the connection open, with part of a frame possibly written.

**Fix.** `readLoop` closes `Done` and nothing else: `Call` already waits on it. A failed write closes the connection. The wait is gone.

**Red to green.** `TestDoneIsClosedBeforeAPendingCallFails` (`Done waited for the pending calls`) and `TestAFailedWriteClosesTheConnection` (`the connection is still open`) before, pass after.

## #811: goapi's `QuerySelectorAll` leaked the handle of its list

**Resolved by:** #811.

**Symptom.** Found by reading while bounding the MCP snapshot: every `QuerySelectorAll` left one handle to the node list alive in the page's execution context until the page navigated.

**Root cause.** `QuerySelectorAll` (`goapi/element.go`) got the node list as a handle, fetched each element from it, and did not dispose of the list.

**Fix.** `QuerySelectorFirst`, which `QuerySelectorAll` now calls, disposes of it.

**Red to green.** `TestQuerySelectorFirstFetchesNoMoreThanAsked` expects the `Runtime.disposeObject`.

## #811: goapi's `WithUserDataDir` failed on Linux for a directory that did not exist

**Resolved by:** #811.

**Symptom.** On Linux, `Launch` with `WithUserDataDir` naming a new directory failed with `camoufox: Browser.enable: juggler: EOF`. The same launch worked on Windows. First seen in `camoufox mcp --profile` (Tests run 50996489002, job 157447407337).

**Root cause.** `Launch` passed the path to `-profile` and made no directory. Firefox creates a missing one on Windows and macOS, but its Linux `XRE_GetFileFromPath` (`toolkit/profile/nsToolkitProfileService.cpp`) calls `realpath`, which fails for a path that does not exist, so the browser exits at startup. Every earlier test passed an existing directory.

**Fix.** `Launch` creates a caller's directory (0700) before it starts the browser, as Playwright does for a persistent context.

**Red to green.** `TestLaunchCreatesANewUserDataDir` (no browser): `the user data dir was not made` before, pass after.

**What misled.** `Browser.enable: juggler: EOF` reads as a protocol failure; it is the browser exiting.

## #811: goapi's `WaitFor` failed when the page navigated while it waited

**Resolved by:** #811.

**Symptom.** Found by reading `WaitFor` for the MCP server's `wait` tool, which follows a `click` that loads a page: a wait that overlaps a navigation fails with `Failed to find execution context` instead of waiting for the element on the new page.

**Root cause.** `waitState` (`goapi/wait.go`) returned any error of a poll. A navigation destroys the execution context a poll asks in, and `Page.Evaluate` already treats that error as "ask again" (`isContextGone`); the wait loop did not.

**Fix.** The loop goes on polling on `isContextGone`, until its own timeout or the caller's context ends it.

**Evidence.** `TestWaitForSurvivesANavigation` answers the first poll of a scripted browser with that error: red before the fix (`client never sent Runtime.callFunction`), green with it.

**What misled.** Nothing: the failure was found by reading the code, not from a report.

## #794: naming the host's own GPU added canvas noise

**Resolved by:** #794.

**Symptom.** `launch_options(os=<host>, webgl_config=<the host's GPU>)` turned on the random canvas readback and warned, although the canvas is that GPU's own.

**Root cause.** `plan_rendering` (and `planRendering` in TypeScript and goapi) took a boolean "a GPU is named" and covered every named GPU without comparing it with the host probe's answer.

**Fix.** The planner takes the names the identity will claim. With the canvas mode left to the launcher and WebGL on, a single recorded pair equal to the probe's is claimed uncovered; anything else, a failed probe included, is covered as before. The config's `webGl:*` names are kept over `webgl_config`'s device, so both must be the host's.

**Evidence.** Before the fix, with a faked probe: Python 7 failures, TypeScript 6, goapi 3 subtests (`WithWebGLConfig`, `config`, `a failed probe`). All pass after it. Not measured on a real GPU.

**What misled the investigation.** A preset naming an AMD iGPU is dropped beside some drawn core counts, so a preset test built on it could pass without the preset; the tests name an NVIDIA GPU.

## #817: the Windows goapi step was red on every branch

**Resolved by:** #817. Test-only.

**Symptom.** The `goapi browser tests` step of the Windows e2e leg failed 14 test names with no `goapi` change (run 50991276065, job 157422574845), so a new Windows failure was easy to miss.

**Root cause.** Four, unrelated. (1) Nine tests launched a fake browser named `camoufox-bin`, and `exec.LookPath` on Windows finds only a file with an executable extension. (2) `TestCommandsMatchPythonlib` put a native `<cache>` into vectors recorded on Linux and left the `/` under it. (3) Two tests need a GPU fpgen recorded, and the hosted runner renders on `Microsoft Basic Render Driver` in a spelling fpgen did not record. (4) `TestElementPrimitives` ran against a release older than its fix (#637).

**Fix.** (1) `ExeName` names every fake browser; the golden bundle, which Python and TypeScript read too, is copied and the executable added to the copy. (2) Only the path recorded under `<cache>` takes the host's separator. Replacing every `/` would break a build's name (`official/stable/152.0-beta.30`), and normalising the launcher's output would pass a wrong separator. (3) The two tests are not applicable under Windows on that driver in a spelling fpgen did not record (`windows-basic-render-driver-is-not-applicable` in `ci/tribal-rules.yml`). (4) No change; a build that holds the fix passes.

**Evidence.** Red: the job above, and locally `TestExpandCacheUsesTheHostsSeparatorInCachePathsOnly` and `TestOnlyWindowsBasicRenderDriverIsNotApplicable` before their helpers. Green: Windows e2e run 51018166739, job 157513965772, on build 50993558062: 665 passed, 0 failed, 5 skipped (the two tests above and three that generate vectors).

**What misled the investigation.** Nothing failed outside Windows, and one red step held four causes.


## #820: the screen-geometry tests failed on a zoomed draw

**Resolved by:** #820.

**Symptom.** 4 tests of `typescript/tests/screen-geometry.test.ts` failed in one of two local runs.

**Root cause.** `drawn()` named the screen of a random fingerprint and kept its `window.devicePixelRatio`. A ratio holding a browser zoom (2.22) makes the launcher move to a display mode and rescale that screen. No product code was at fault.

**Fix.** The helper sets the ratio to 1 with the screen, in Python and TypeScript.

**Evidence.** With the draw's ratio forced to 2.22: 3 Python and 4 TypeScript tests fail before the fix, all pass with it.

**What misled the investigation.** Only the TypeScript copy had failed; Python's has the same helper.

## #798: the npm launcher reread the GeoIP database and warned in Python syntax

**Resolved by:** #798. Found by the audit in #791.

**Symptom.** Every GeoIP lookup in TypeScript read the whole database (125 MB) again, and npm warnings told the caller to pass `geoip=False` or `i_know_what_im_doing=True`.

**Root cause.** `geoipDeps.openDatabase` was a `readFileSync` per call, where Python and goapi map the file. `warnings.yml` is shared with Python and was printed as written.

**Fix.** The reader of an installed database is kept until the file's mtime or size changes; a staged download is not kept. `loadWarnings()` writes the templates' `name=value` options as object keys (`geoip: false`) and Playwright's names in camelCase (`isMobile`); values put into a template keep their own text. Mapping the file was rejected: Node has no `mmap` without a native dependency. Error messages keep their text, which the goldens compare with Python's.

**Behaviour change.** The process keeps the database in memory between lookups.

**Evidence.** Red on `f100f9d9`: `typescript/tests/geoip-config.test.ts`, `typescript/tests/warnings.test.ts`. Ten lookups on the default database: 206 to 362 ms and 754 MB of peak RSS growth before, 23 to 28 ms and 126 MB after.

**What misled the investigation.** A first measurement showed no change, because the file it read was outside the database directory, which is not cached.

## #803: a context's init script kept the preset's zone over the caller's

**Resolved by:** #803.

**Symptom.** `generate_context_fingerprint(preset={"timezone": "UTC", ...}, timezone="Europe/Paris")` returned `timezone_id` Europe/Paris and an init script calling `setTimezone("UTC")`, which is the zone a page's `Date` reads.

**Root cause.** The init script took `preset['timezone']` first and the context options took `config['timezone']` first. `NewContext` also passed the caller's `timezone_id`, and the proxy exit's, only to Playwright, never to the fingerprint. goapi did the same with a preset behind a proxy.

**Fix.** The init script reads the config's zone, which already holds the preset's unless the argument or an override replaced it, and the context options no longer fall back to the preset's. `NewContext` and `AsyncNewContext` hand `timezone_id` to `generate_context_fingerprint` (`generateContextFingerprint`); goapi settles the zone before it builds the script.

**Evidence.** Red on `f100f9d9`: `python/tests/test_context_timezone.py`, `typescript/tests/context-timezone.test.ts`, `goapi/context_timezone_test.go`.

**What misled the investigation.** The issue named the preset-and-argument call; the same split reached `NewContext` through `timezone_id` and through a proxy, and goapi, which the issue had not checked.

## #800: a drawn Linux identity had Ubuntu's fonts and Mozilla's user agent

**Resolved by:** #800.

**Symptom.** 271 of 300 drawn Linux identities in Python had a user agent without `Ubuntu;`, Mozilla's own build, beside Ubuntu's fonts and voices.

**Root cause.** The user agent is fpgen's draw, and most of its Linux Firefox rows are Mozilla's build, while the fonts and voices come from Camoufox's Ubuntu catalogues.

**Fix.** After every seeded draw, `present_ubuntu_firefox` (`presentUbuntuFirefox`, `PresentUbuntuFirefox`) adds `Ubuntu; ` to a drawn `X11; Linux x86_64` user agent and derives `navigator.appVersion` again. A user agent from the caller, a preset or a saved fingerprint is kept. Rewriting before the draws was rejected: `identity_seed` hashes the user agent, so every seeded value would move.

**Evidence.** Red on `f100f9d9` at the launch and context entry points: `python/tests/test_drawn_linux_user_agent.py`, `typescript/tests/drawn-linux-user-agent.test.ts`, `goapi/ubuntu_ua_test.go`. Old against new code with the same seeds, 300 launches and 300 contexts per launcher: only `navigator.userAgent`, `navigator.appVersion` and the context options and init script built from them differ.

**What misled the investigation.** Nothing: `_set_app_version` already kept a distro token.

## #792: an available area outside its screen, and a 1366-wide Mac

**Resolved by:** #792. Found by the audit in #791.

**Symptom.** A launch could claim an available area that runs past its screen (`screen.width` 1920 with `availWidth` 1920 and `availLeft` 1920), and could claim a Mac with a 1366-wide screen, a panel no Mac has.

**Root cause.** `_check_avail_bounds` compared sizes only, never where the area starts, so the offset a recording from a second monitor carries passed. `raise_screen_to_modern_floor` lifted each axis to `MODERN_SCREEN_FLOOR` (1366x768) whatever the OS, so a drawn 1280x800 Mac became 1366x800; 14 of 500 macOS draws moved.

**Fix.** In all three launchers, the avail-bounds rule also rejects `availLeft + availWidth > width` (and the same for the height) and moves the origin back, keeping the size; a value the caller set is kept and warned about. A macOS identity has its own floor, 1280x800, the smallest screen fpgen records for Firefox on macOS (19 sizes; 1280x832 and 1296x810 are the others below 1366 wide), and a screen below it takes that size whole. A negative origin needs no rule: a drawn value is clamped to 0 and the keys are `uint`.

**What it moves.** Saved fingerprints too, on every OS, because many recordings start the available area at a second monitor or a panel. Of 500 drawn fingerprints per OS launched on the old and new code, Windows moved 32 and Linux 72 (`availLeft` or `availTop` only), and macOS 54 (10 of them the screen width, 1366 to 1280, one with a different GPU). Bundled presets do not move: none carries an origin, and no launcher path lifts a preset that carries its own GPU.

**Evidence.** Red on `ff17e056` at the launch entry points: `TestScreensNoMachineHas` in `python/tests/test_launch_geometry.py`, `typescript/tests/screen-geometry.test.ts` and `goapi/screen_geometry_test.go`; green with the fix, and red again with the origin check and the Mac floor turned off in each launcher. goapi and TypeScript replay the new rows of `coherence-vectors.json`.

**What misled the investigation.** The floor reads as covering presets under `NewContext`, but the call sits inside the GPU draw, which a preset with a recorded GPU skips. Lifting a Mac one axis at a time was rejected: it makes sizes no Mac reports.

## #793: geoip overwrote the caller's coordinates, and Python ignored `exclude_addons=["UBO"]`

**Resolved by:** #793. Found by the audit in #791.

**Symptom.** With `geoip` set, `geolocation:latitude` and `geolocation:longitude` from `config` were replaced by the exit's (Python, TypeScript). `exclude_addons=["UBO"]` in Python installed uBlock Origin anyway.

**Root cause.** The geoip merge in `launch_options` (`launchOptions`) kept a caller's `timezone` only and assigned every other key. `add_default_addons` compared `DefaultAddons` members against the list, which no string equals.

**Fix.** Both coordinates from the caller replace geoip's whole position, accuracy included; the timezone, locale and WebRTC address still come from the exit. `exclude_addons` takes members or names, and an unknown name raises `ValueError`.

**Behaviour change.** Where geoip runs, set by the caller or on by itself with a proxy, a config with exactly one of the two coordinates now fails with `InvalidPropertyType` before any lookup, in all three launchers. Before, goapi paired the caller's one with the exit's other, a point that is neither place, and Python and TypeScript discarded it. Without geoip nothing changes. A name in Python's `exclude_addons` that is no `DefaultAddons` value, ignored before, now raises `ValueError`; TypeScript and goapi still ignore one.

**Evidence.** Red on `ff17e056`: `python/tests/test_geoip_merge.py`, `python/tests/test_addons.py`, `typescript/tests/caller-position.test.ts` and `goapi/caller_position_test.go`; green with the fix, and red again with the check, the position skip and the name lookup turned off. The decision is in `a-proxy-turns-geoip-on` (`ci/tribal-rules.yml`).

**What misled the investigation.** goapi already kept both coordinates, which read as if it needed no change; it was the launcher that paired a lone one with the exit's other.

## #797: launches that failed although they could work

**Resolved by:** #797. Refs #791.

**Symptom.** Found by comparing with camoucore (#791). A launch behind a proxy raised when the weekly GeoIP refresh failed, although last week's database was on disk. A download from a server that stopped sending held the launch. Python failed the host GPU probe after 30 s on a slow machine, inside the probe's 120 s bound. Python 3.15 installed the package and could not draw an identity. An asset `<package>.zip.sha256` matched as the package.

**Root cause.**

- All three launchers downloaded a stale database before the lookup and let the error out (`get_geolocation`, `getGeolocation`, `LocateIn`). The new file went over the old one unchecked, and a bare `.mmdb` source was written straight into it (Python, TypeScript).
- `webdl()` called `requests.get` with no timeout; `fetch()` in Node waits five minutes; goapi used `http.DefaultClient`, bounded only by the caller's context.
- `_read_host_gpu` called `firefox.launch` without `timeout`, so Playwright's own 30 s applied. TypeScript and goapi already pass the probe's bound.
- `python = "^3.11"` admits 3.15, where fpgen 1.3.0 raises `binascii.Error: Incomplete Base85 group`.
- The asset pattern was anchored at the start only.

**Fix.** A failed refresh keeps a database that still reads, warns how old its data is (`geoip_refresh_failed`) and tries again in a day; with none it raises. A download replaces the database only when it opens as one, in one step. A download fails after 30 s without the response or its next piece (in goapi, the GeoIP download; its browser download is bounded by the caller's context, as before); the whole download has no limit. Python's `write_atomic` names its temporary file per thread, so two launches refreshing at once cannot install each other's half-written file. The probe's browser launch gets the probe's bound (`host-gpu-probe-timeout`). Python is `>=3.11,<3.15`. The pattern matches whole names.

**Evidence.** New tests in each launcher, red on `ff17e056` and green with the fix; each key line was then broken again and its test turned red. No browser was launched: the probe's test replaces Playwright.

**What misled the investigation.** `python/tests` refuses every download in `conftest.py`, so a first version of the stall test was red for that refusal and not for the stall. A mutation that removed the database check left the test green, because the default source is a zip and the served junk already failed to unzip. The stall signal first replaced the 20 s bound of the release requests, which pass their own; the review caught it.

## #796: a refused CPU pin was silent

**Resolved by:** #796. Refs #791.

**Symptom.** Found by comparing with camoucore (#791). An identity that reports fewer cores than the host keeps its count because the browser is pinned to that many. When the system refused the pin, the launch went on unpinned without a word, and a page timing parallel workers could measure more cores than `navigator.hardwareConcurrency` claimed.

**Root cause.** `cpu_affinity.pin` returned `None` both for "nothing to narrow" and for a refused change (`EPERM` from `sched_setaffinity`, a Windows mask that cannot be read or set, a failing `taskset`), and Python skipped the pin when it found no driver process. goapi's `startPinned` and `pinProcess` dropped the errors.

**Fix.** A refused pin is one `LeakWarning` per launch (`cpu_pin_failed`) and the launch goes on. `pin` raises `PinFailed` and the launch goes through `pin_driver` (`pinDriver`); goapi warns where the call fails. A host with no pinning API says nothing, as before.

**Evidence.** New tests in each launcher fake the refusal; red on `ff17e056` (goapi's on Linux, in a container), green with the fix, and red again with the warning or the raise removed. goapi's Windows decision is tested on Linux without the Windows calls; the calls themselves are compiled (`GOOS=windows go vet`) and not run.

**What misled the investigation.** A TypeScript test that faked `process.platform` before importing the launcher failed in `impit`, which picks its native binary by platform: the fake belongs after the imports.

## #787: `getter-cost-parity` used a spoofed getter as its control

**Resolved by:** #787. The cost itself is #821.

**Symptom.** On the Windows build of the cfb337ba sync (e2e run 51014471585): `control window screen.orientation.type differs (89 vs 39 ns): the two browsers are not comparable here`. The guard had passed on Windows on 2026-12-07 (run 47889694318), with the same guard and the same `screen-orientation-spoofing.patch`.

**Root cause.** Since `821979a0` every launch sets `screen:orientation`, and `ScreenOrientation::GetType` reads it from the config on each call. The control, a getter Camoufox leaves alone, had become a spoofed getter. It also scales the other window getters' costs, so its config read made the slower test up to 2.3x too lenient for them.

**Fix.** `screen.orientation.type` is timed as a spoofed getter, and `navigator.onLine` is the control in a window too. No threshold changes.

**Evidence.** With run 51014471585's own numbers no getter fails, and `screen.orientation.type` reads 1.74x (launch) and 1.68x (context) stock's cost after scaling, 29 ns over it where the limit is 2x and 30 ns. `test_a_control_is_a_getter_the_browser_does_not_spoof` is red with the old control.

**What misled the investigation.** The message blames the machine. Linux stayed green, so the red looked like a slow Windows runner.

## #787: a `timezone` ICU cannot load crashed the browser without naming it

**Resolved by:** #787. Refs daijro/camoufox#1252.

**Symptom.** With `config={"timezone": "Mars/Olympus_Mons"}`, a misspelled zone or an empty one, no launcher objected. Until the cfb337ba sync the browser fell back to the host's zone, a silent leak. Since it, the process that formats `document.lastModified` crashes (`timezone_invalid`), and Playwright reports only that the page or the browser closed.

**Root cause.** The sync's `TimezoneManager::ExplodeLocalTime` (`timezone-spoofing.patch`) crashes rather than answer in the host's zone, which is right for an anti-detect browser, but the launchers checked only that `timezone` is a string. Upstream's own launcher gained the check in camoucore 0.8.3, which a sync here leaves out (`fork-keeps-its-launchers`).

**Fix.** `validate_timezone` (`validateTimezone`, goapi's `config.ValidateTimezone`) refuses a zone that is neither in `timezones.json`, spelled exactly, nor a GMT offset, for the launch config, a preset and a context, and the error names it. A context's check reads the one zone it settles on, so a preset's unknown zone that the caller or the proxy's exit replaced is not refused. An empty zone is refused in the launch config only: in a preset or a context it claims no zone and never reaches the browser. The list is written from the pinned Firefox's `intl/tzdata/source/zoneinfo64.txt` by `python/scripts/icu-timezones.py`, without the placeholders `Factory` and `Etc/Unknown`, and `ci/tests/test_timezones.py` fails when `browser/upstream.sh` moves past it. The check is stricter than ICU in one more form: an offset with seconds (`GMT+05:30:15`).

**Evidence.** The new tests, before the check: Python 10 failed, 13 passed; TypeScript 10 failed, 13 passed; goapi `error <nil>, want ErrInvalidPropertyType`. With it: 23 passed, 23 passed, `ok`. The browser half is guarded by `timezone-local-time.py`.

**What misled the investigation.** Nothing in the merge pointed at the launchers: upstream's commit that adds the crash and the one that adds the launcher check are weeks apart, and the second reads as a version bump of a package the fork does not use.

## #784: a caller's locale did not get a launch past an exit with no shipped language

**Resolved by:** #784. Refs #783.

**Symptom.** After #783, `launch_options(geoip=<an exit in FO>, locale="fr-FR")` raised `UnknownTerritory: No language of FO has a Firefox build.` The caller had chosen the locale, and the launch still failed. TypeScript did the same; goapi did it for `WithLocale` only, because its config-key forms already skipped the draw.

**Root cause.** `launch_options` called `get_geolocation(..., seed=locale_seed(...))` before it read the caller's locale, and `get_geolocation` always ran `SELECTOR.from_region`. The draw raised for a territory with no shipped language, and a locale the caller set (`own_locale`, computed after the call) could not prevent it. The merge below the call already discarded the drawn locale for such a caller, so the draw only had a failure to give. goapi's `applyGeo` drew for `WithLocale` on purpose, "to fail as Python does". The IPv6 check (`_keeps_ipv6`, `keepsIPv6`) called `get_geolocation` for the host's IPv6 address and so drew a locale as well, whose only use was `locale:region` as a stand-in for the country.

**Fix.** `get_geolocation` (`getGeolocation`) takes `draw_locale` (`drawLocale`), and `Geolocation` carries its `territory`, with `locale` optional. `launch_options` reads the caller's locale first and asks for no locale when it holds one; the merge loop lost its locale filter. The IPv6 check asks for no locale and compares timezone and territory, which is what goapi's compared. goapi's `applyGeo` skips the draw for `localeSet` too. The error without a caller locale names `locale=` (`WithLocale`) among the ways out. Rule `geoip-caller-locale-skips-the-territory-draw`.

**Evidence.** Red on `6373a98e`: the `locale=`, `locale:language`, `navigator.language` and `headers.Accept-Language` cases of `test_a_callers_locale_gets_a_launch_past_an_exit_with_no_shipped_language` raised `UnknownTerritory`, as did the TypeScript cases of `at an exit with no shipped language (#783, #784)` and goapi's `TestPlanLaunchCallersLocaleGetsPastAnExitWithNoShippedLanguage` (`WithLocale`). Green with the fix. Mutation: restoring the draw on the caller-locale path (`draw_locale=True`, `drawLocale` true, `if !ownLocale` without `&& !localeSet`) turned 12 Python, 11 TypeScript and 2 goapi tests red. The draw moves no other draw: each launcher compares the launch at the FO exit with the same launch with no geoip, key for key outside the exit's place.

**What misled the investigation.** The merge below the draw already skipped the locale keys for a caller who set one, which read as if the draw were harmless for that caller. It was not: it ran, and could raise, before the merge. The IPv6 check is a second caller of the same function; a fix at the one call in `launch_options` would have left an FO or LA IPv6 address raising `UnknownTerritory` from a launch whose IPv4 exit was fine.

## #783: a geoip locale draw claimed languages Firefox ships no build for

**Resolved by:** #783. Refs #562, #784.

**Symptom.** A launch behind a German exit IP claimed `navigator.language` `bar-DE` about once in 15 launches (`nds-DE` once in 20); behind a Kenyan one, `sw-KE` 43% of the time and `ki-KE` 11%. Measured on `main` against Firefox 159's `browser/locales/shipped-locales`: of the 257 territories with language data, 60 drew an unshipped language for at least half of the draw, 101 for a quarter, 152 for one percent.

**Root cause.** `StatisticalLocaleSelector.from_region` (`fromRegion`, goapi's `territory-locales.json`) drew from every `languagePopulation` of `territoryInfo.xml`, which is CLDR's census of who speaks what. A real Firefox reports the locale of its own build, and there is no Bavarian, Low German, Swahili or Gheg Albanian build, so the identity claimed a browser that does not exist.

**Fix.** `python/src/camoufox/shipped-locales.json` holds `browser/locales/shipped-locales` of the pinned Firefox with its release tag. `_load_territory_data` (`loadTerritoryData`) keeps the languages whose base language (`zh_Hant` is `zh`, `sr_Latn` is `sr`) is the base language of a shipped locale (`pt-BR` is `pt`), and renormalises. TypeScript reads the same file (`DATA_FILES`); goapi's table is regenerated from Python's draw. A territory with nothing left raises `UnknownTerritory`, whether it comes from a geoip exit (the error names the ways out), a context placed at an exit, or an explicit `locale="FO"`. 171 of 257 territories change their draw and 7 raise: AQ, BV, CP, GS, HM (only `und`), FO and LA, which are inhabited and failed a geoip launch until #784, which lets a caller's locale past them. `ci/tests/test_shipped_locales.py` fails when the recorded Firefox version stops matching `browser/upstream.sh`. `from_language` is unchanged. Decision and counts: [`geoip-locale-draw-keeps-the-languages-firefox-ships`](../ci/tribal-rules.yml).

Tried and dropped: aliasing `fil` to `tl` and `no` to `nb` (PH, CA, US and NO keep other languages); falling back to the unfiltered draw for a territory with nothing shipped (a silent claim of a browser that does not exist).

**Evidence.** Red on `main`: `test_a_geoip_launch_in_germany_claims_a_language_firefox_ships_a_build_for` drew `bar` or `nds`; `test_a_geoip_launch_in_a_territory_with_no_shipped_language_fails` did not raise; `TestPlanLaunchGeoIPGermanyClaimsAShippedLanguage` drew `bar`, `nds`, `ksh`, `swg` and others; the TypeScript `the languages Firefox ships a build for` tests failed. Green with the filter. Removing the filter line turns 9 Python, 6 TypeScript tests and goapi's table tests red.

**What misled the investigation.** The brief's first reading was that only five uninhabited territories lose every language. FO and LA also do. And XK does not draw only `sq`: `sr` and `sr_Latn` are both `sr`, which Firefox ships.

## #562: a geoip launch from a Kosovo exit IP failed in all three launchers

**Resolved by:** #562. Refs #551, #783.

**Symptom.** A geoip launch whose exit IP is in Kosovo raised `InvalidLocale: Invalid locale: 'aln-XK'. Must be either a region, language, language-region, or language-script-region.` TypeScript raised the same; goapi refused the country on purpose since #551, to match Python.

**Root cause.** `StatisticalLocaleSelector.from_region` drew one of XK's four languages in `territoryInfo.xml` (`sq` 92, `aln` 74, `sr` 5, `sr_Latn` 5) and passed `<language>-XK` to `normalize_locale`. XK is a user-assigned ISO 3166 code, so the language-tags registry has no such region and `tags.check` refuses every tag with it. Measured over the 258 territories, with both the Python registry and the npm one: XK is the only region affected. `from_language` had the same hole: `locale="sq"` drew the region XK with weight 0.26 and failed.

**Fix.** `locale_in_region` (`localeInRegion`, goapi's `setLocale`) gives the language alone when the registry has no such region, and `from_region` and `from_language` both use it. `normalize_locale` stays strict. A region-less locale reaches the browser as `navigator.language`, and the geoip merge skips its locale when `locale=` is given. The rule `region-the-registry-lacks-gives-a-region-less-locale` holds the reasoning, the browser-side readers and the known limit (#783).

Tried and dropped: a nearby registry region (`sq-AL`) claims Albania under a Kosovo geolocation; an error asking the caller to pass `locale` was not chosen by the maintainer.

**Evidence.** Red on `main`: `test_a_geoip_launch_in_kosovo_claims_its_language_with_no_region` raised `InvalidLocale ... 'aln-XK'`; four of the new TypeScript tests failed with the same error and `Locale.asConfig() needs a region`; `TestPlanLaunchGeoIPKosovoClaimsItsLanguageWithNoRegion` failed with `no locale data for country "XK"`. Green with the fix, and red again with the registry check, the `navigator.language` write, the skip or goapi's `setLocale` removed, one at a time.

**What misled the investigation.** The issue said Kosovo was the only territory that fails, which held; but the first reading was that dropping the region was enough. It is not: with `locale:language` alone the browser ignores the locale.

## #716: apt calls outside `ci/apt_install.py` still read third-party sources

**Resolved by:** #716. Refs #712, #275.

**Symptom.** Latent: #712 made `ci/apt_install.py` read Ubuntu's sources alone after `packages.microsoft.com` answered 403 on 2026-12-14, but other steps still ran `apt-get update` over every source the hosted image lists, so the same refusal could fail them: the build-host action and `build.yml` (when the browser changes or on a release), `smoke.yml`, and the e2e job's `playwright install --with-deps`.

**Root cause.** Those steps called `apt-get update` themselves. `playwright install --with-deps` and `llvm.sh` run an update of their own and take no apt options, so `ci/apt_install.py`'s `-o Dir::Etc::SourceParts=/dev/null` cannot reach them.

**Fix.** `ci/apt_install.py` installs the build, smoke and build-host packages. For the two tools that update by themselves it gains `--drop-third-party`, which removes every file but `ubuntu.sources` from `/etc/apt/sources.list.d` first (the runner is not reused); the tool's own update then reads Ubuntu's sources, plus `apt.llvm.org` which `llvm.sh` adds. Playwright's dependency list is its own, so a missing dependency still fails. Settled in `ci-apt-reads-ubuntu-and-llvm-only` (`ci/tribal-rules.yml`). Not chosen: dropping `llvm.sh` for Ubuntu's `clang-18`, which is 1:18.1.3 (Launchpad, noble) where `apt.llvm.org` ships 1:18.1.8, so the compiler that builds the browser would change and only a cold build could verify it. The `apt-get remove`, `autoremove` and `clean` calls fetch nothing and are unchanged.

**Evidence.** `ci/tests/test_apt_install.py`: `test_no_step_updates_apt_from_every_source` listed every offending line before the change and passes after; `test_drop_third_party_leaves_only_the_ubuntu_sources` is red with the `rm` replaced by `true`.

**What misled the investigation.** The issue suggested restricting `llvm.sh`'s update to Ubuntu plus `apt.llvm.org`; the script's own update ignores apt options, so the files have to go before it runs.

## #443: the CSP report of `context-http-user-agent` never reached the server on macOS

**Resolved by:** #443.

**Symptom.** On hosted macOS arm64 the guard failed in about 10% of runs (2 of 19 jobs, runs 43397049876 and 44018867092): the server saw the other six paths with the context's user agent, and `/csp-report` was `None` (`FAIL: /csp-report: never requested`). Windows passed 27 of 27 and Linux 151 of 151.

**Root cause.** uBlock Origin, which every default launch loads, cancels CSP reports on Firefox: `src/js/background.js:144` of 1.75.4 sets `no-csp-reports: * true`, `pagestore.js` `filterCSPReport()` returns 1 for it and `traffic.js` answers `{ cancel: true }`. A report sent while `pageStoreFromTabId()` is still null takes the `onBeforeBehindTheSceneRequest` path (`if (pageStore === null) { return; }`) and goes out, so the guard passed only when its report beat uBO. The page's `securitypolicyviolation` event fired every time. Firefox sends the report from `nsCSPContext::SendReportsToURIs` (`dom/security/nsCSPContext.cpp`, v159.0), which creates a channel and calls `AsyncOpen`; nothing in that path throttles or defers it (`ShouldThrottleReport` is off for one report), so the cancel is not Firefox's.

**Fix.** The guard launches with `exclude_addons=[DefaultAddons.UBO]`, as other guards do. It still checks all seven paths; no wait was lengthened and nothing retries. The browser is unchanged: the maintainers decided to accept uBO's behaviour and record it as `ubo-drops-page-csp-reports` in `ci/tribal-rules.yml`, with a line in `AGENTS.md`.

**Evidence.** A throwaway probe (in the history of this branch, at `2384d976`, deleted before merge) ran the guard's page in a fresh browser per launch, alternating the guard's launch with one that excludes uBO, and recorded the page's marks (`securitypolicyviolation`, `<img>` appended and errored) and the server's arrival time of each path. Three e2e runs on the macOS arm64 build of main (47866286980): 50334257550, 50436136452 and 50446604351, 25 launches of each arm per run. With uBO, 8 of 75 launches never delivered the report within 20 s (2, 3 and 3) and 2 delivered it after 10.7 and 11.0 s, with every other request held for as long; the other 65 delivered it, one of them (run 50446604351, launch 46) scored `img-never-appended` by the probe although its report arrived at 0.1 s (see below); without uBO, 75 of 75 delivered it. In the misses the violation event fired and the image errored, and `MOZ_LOG=nsHttp` shows the report's `nsHttpChannel::Init` with no transaction after it (launches 38 and 44 of the first run); a delivered report created one. A control page with no CSP header showed no violation and no report. The fixed guard then passed 50 of 50 runs on the same build (run 50446604351); the unfixed guard was not looped, since the probe's default arm is its launch and page.

**What misled the investigation.** The issue's hypothesis was the keepalive promise: the `<img>` is appended after it settles. It settled and the image was appended in every miss; in one other launch (run 50446604351, launch 46) the keepalive promise did not settle within 20 s while `/keepalive` reached the server at 5.1 s, and that launch still delivered its report at 0.1 s. In the launches that delivered, the report arrived before the script appended the `<img>` (the violation fired about 50 to 100 ms after load, the image seconds later), so the guard's `/csp-report` is the first report of the page, not necessarily the `<img>`'s. The late reports (10.7 and 11.0 s) looked like a slow runner, but every request of those launches was held the same time, which fits uBO's start-up suspension (`ubo-lists-pinned-to-bundled`) and not the report path. Rule: [`ubo-drops-page-csp-reports`](../ci/tribal-rules.yml).

## #777: the goapi CLI vectors held rich-click's abort text

**Resolved by:** #777. Refs #594.

**Symptom.** Latent: nothing failed yet. Any change to what rich-click prints for an abort, or to the name of `rich_click.rich_click.FORCE_TERMINAL`, would turn `test_goapi_browser_cli_vectors_match_pythonlib` red on every pull request, whatever the change.

**Root cause.** The generator ran pythonlib's `camoufox` command in click's test runner, so the 20 vectors that end in an unanswered question held rich-click's own `Aborted.` line. That line is coloured when rich-click sees a CI environment at import, so the generator patched `FORCE_TERMINAL` to keep it plain: an `AttributeError` if rich-click renames it.

**Fix.** The generator wraps the command's `invoke` and, on `click.Abort`, records `"aborted": true` and exits 1 itself, so rich-click's handler never prints. The line is gone from the vectors and the patch with it. The Go replay checks the flag (set when its `Confirm` returns `ErrAborted`) and the exit code, strips goapi's own `Aborted.` and compares the rest; `cli_test.go` pins that line. Not chosen: pinning rich-click in CI (CI would test a version users may not get) and accepting the drift.

**Evidence.** On `main`, with the abort text changed in the installed rich-click, the drift test fails (with and without `GITHUB_ACTIONS=true`). With the fix the regenerated JSON is byte-identical with the text changed, with the stock text, and with `GITHUB_ACTIONS=true`. Only the 20 abort vectors differ from before. Breaking the Go flag check turns 20 cases red.

**What misled the investigation.** `Error: invalid input` looks like rich-click's but is click's prompt.

## #763: a virtual display that exited at once was reported as `exit=None`

**Resolved by:** #763. Refs #745.

**Symptom.** `test_an_xvfb_that_exits_at_once_raises_the_launchers_error` failed once on Tests run 49953683775 (PR #761): `Xvfb did not report a display (got b'', exit=None)`, where the test expects `exit=1`. It passed on other runs.

**Root cause.** The `-displayfd` read loop in `VirtualDisplay.get()` sees EOF when the server closes its end of the pipe, which comes as it exits but before it can be reaped. It then read the status with `self.proc.poll()`, which is `None` until the reap. The TypeScript port read `proc.exitCode` the same way. goapi read its status only if Xvfb was already reaped, and otherwise printed `not reaped`; its `kill()` also ran first, so a status read after it was the kill's `signal: terminated`, not the server's own exit.

**Fix.** After EOF each launcher waits, bounded (5 s), for the server's exit before it reads the status (`proc.wait(timeout=)`, the `exit` event, the `exited` channel), then kills. An expired bound is named, never `exit=None`: Python `still running 5s after closing the pipe`, goapi `still running 5s after closing the pipe`, TypeScript `still running 5000ms after closing the pipe` (ms, as its other messages). The bound is pinned across the three: `reap_timeout_s` in `goapi/testdata/virtual-display-vectors.json` and a TypeScript test that reads Python's `EXIT_REAP_TIMEOUT_S`. The GPU display path (`gpudisplay.py`) reads no pipe of its own: it inherits `get()`.

**Evidence.** A fake Xvfb that closes the pipe, lingers 0.5 s and exits 1 is red on `main` in all three: Python `exit=None` (3 of 3 runs), TypeScript the same message without `exit=1` (3 of 3), goapi `signal: terminated` (3 of 3). Green with the fix: Python 20 of 20 runs, TypeScript 3 of 3 (`vitest tests/virtdisplay.test.ts`), goapi 3 of 3 (`go test -run TestStartVirtualDisplayFailures`), and the full `go test ./...`. No other fix was tried.

**What misled the investigation.** The issue named only the Python `poll()`. goapi looked safe because it already waited on a channel, but it read the status after `kill()`, so its real failure was a different wrong status.

## #758: goapi kept fpgen's recorded appVersion on a drawn identity

**Resolved by:** #758. Refs #753.

**Symptom.** A drawn identity whose fpgen fingerprint carried `navigator.appVersion` `5.0 (Windows)` beside a Linux user agent kept it in goapi. pythonlib sent `5.0 (X11)`.

**Root cause.** `applyFingerprint` copies every key fpgen.yml maps, `appVersion` included, and `setAppVersion` runs only for an unset value. `from_fpgen` calls `_set_app_version` on the cast fingerprint, which replaces the recorded value with the one the fingerprint's own user agent gives.

**Fix.** `applyFingerprint` derives `navigator.appVersion` from the cast user agent, as `from_fpgen` does. The issue text says "the final user agent", which is not what pythonlib does: it derives from the fingerprint's own user agent, before the caller's config merges (`fingerprints.py` `from_fpgen`: `_set_app_version(camoufox_data)`), so a caller's own user agent does not change it (#753). A caller's own `navigator.appVersion` is still kept.

**Evidence.** `TestGenerateDerivesTheAppVersionOfAFingerprint` and the conformance scenario `fpgen_app_version_mismatch`, in a Linux container:

```text
main cf5aa00d + the scenario:  unlisted difference: fpgen_app_version_mismatch: config:navigator.appVersion   # 1 unlisted, exit 1
$ go test -run DerivesTheAppVersionOfAFingerprint ./pkg/fingerprint/     # main
fpgen_test.go:249: appVersion "5.0 (Windows)", want 5.0 (X11) from the fingerprint's user agent
with the fix:  105 of 134 scenarios compared, 7154 keys matched; 0 unlisted differences   # exit 0; TypeScript golden 135 passed
```

The red run is the mutation check: the fix removed is main.

A second scenario, `fpgen_no_app_version_caller_ua` (a fingerprint with no recorded `appVersion` and a caller's macOS user agent), was also red on main (goapi `5.0 (Macintosh)`, pythonlib `5.0 (X11)`) and is green with the fix: 106 of 135 scenarios compared, 7222 keys matched, 0 unlisted differences.

**What misled the investigation.** The earlier measurement compared a drawn identity whose recorded `appVersion` agreed with its user agent, so no scenario differed; only a fingerprint with a mismatched value shows it.

## #766: three launch tests started the placeholder browser on a macOS host

**Resolved by:** #766. Refs #753.

**Symptom.** On a macOS host, three tests in `a navigator.userAgent of another OS than the preset's` failed with `browserType.launch: Failed to launch the browser process`, launching `ci/golden/launch/bundle/camoufox-bin`, which exits 1. Linux CI was green.

**Root cause.** A Mac user agent makes the identity's OS the host's OS on a macOS host, so `planRendering` probes `deps.hostGpu`, which launches the browser. The describe never called `stubHost()`, which replaces `hostGpu`; the other macOS describes in `tests/launch.test.ts` do. On Linux the identity is never the host's OS, so the probe never runs.

**Fix.** `beforeEach(() => stubHost());` in that describe.

**Evidence.** Only a macOS host can show the red; Linux CI cannot. `vitest run tests/launch.test.ts -t "a navigator.userAgent of another OS than the preset's"`:

```text
Tests  3 failed | 1 passed | 207 skipped (211)   (exit 1, before)
Tests  4 passed | 207 skipped (211)                (exit 0, after)
```

**What misled the investigation.** Linux CI never probes the GPU for this identity, so it was green; the failure looked like a broken fixture binary.

## #768: two launches could present the same device in test_two_browsers_get_different_fingerprints

**Resolved by:** #768. Refs #153.

**Symptom.** `test_two_browsers_get_different_fingerprints` failed with `two separate browser launches produced an identical fingerprint` on a pull request that changed one line of a TypeScript test (Tests run 50030843421). The same code had passed on the head before a merge of `main`.

**Root cause.** The test compared fonts, voices, GPU and coarse values, and its docstring said fonts, voices and the GPU together cannot match. They can: a Windows font list is one weighted base plus optional units, and the candidates the page probes see few of those variants. Over 4000 seeds of `_generate_random_font_subset('windows')` and `_generate_random_voice_subset('windows', 'en-US')`, measured on `main`:

```text
P(fonts equal)=0.2102  P(voices equal)=0.7291  P(fonts and voices equal)=0.1560
```

The user agent, 4 cores, 1920x1080 and an Intel HD GPU are common values, so a full match was rare but real.

**Fix.** The test also compares the canvas hash (`CANVAS_HASH`). Each launch draws its own `canvas:seed` or gets `privacy.resistFingerprinting`'s random readback, which is what `test_two_browsers_on_one_preset_still_differ` already relies on. No retry and no loosening: the check still fails when nothing differs, and the docstring now says the other probes can match.

**Evidence.** The browser cannot be run on the development machine; the measurement above is from the issue, and the proof is the CI run on the pull request. `pytest --collect-only` on the file collects the test.

**What misled the investigation.** #153 had fixed the same failure by adding probes, and the docstring's claim that fonts, voices and the GPU together cannot match made a recurrence look impossible.

## #759: a camelCase `firefoxUserPrefs` replaced the TypeScript launcher's prefs

**Resolved by:** #759. Refs #750.

**Symptom.** `launchOptions({ firefoxUserPrefs: { "layout.css.devPixelsPerPx": "-1" } })` returned a `firefoxUserPrefs` holding only that pref: every pref the launcher had set was gone, and #750's pref check never ran. `executablePath` did the same to the resolved binary, which `validateConfig` and the env had not been built for.

**Root cause.** The result is built in Playwright's camelCase and the caller's unrecognised options are spread last, so a camelCase twin of a snake_case option the launcher reads wins:

```ts
	const result: Record<string, any> = {
		executablePath: resolvedExecutable,
		args,
		env: envVars,
		firefoxUserPrefs: firefox_user_prefs,
		headless,
		...passthrough,
	};
```

Only `executablePath` and `firefoxUserPrefs` can collide: `args`, `env`, `headless` and `proxy` are destructured, so they never reach `passthrough`. pythonlib cannot collide at all, because its named parameters are all snake_case.

**Fix.** `launchOptions` throws, before any work starts, when `passthrough` has an own key that is a camelCase twin (`CAMEL_TWINS`), naming the snake_case option to use. Refusing every unknown key was rejected (Playwright options pass through by design), and so was merging (it skips the launcher's checks or duplicates the option). An own-key test, not `in`, so `constructor` or `toString` is not refused.

**Evidence.** `tests/passthrough-collision.test.ts` on `origin/main`, then with the fix:

```text
× firefoxUserPrefs is refused
× executablePath is refused
AssertionError: promise resolved "{ …(5) }" instead of rejecting
Tests  2 failed | 1 passed (3)

Tests  4 passed (4)
```

With the guard disabled the two refusals fail again.

**What misled the investigation.** The typed `LaunchOptions` has no camelCase key, so the bug looked unreachable; its `[key: string]: any` index signature lets it through.

## #762: a Windows display mode at 175% was claimed as 1.75, which no Firefox reports

**Resolved by:** #762. Refs #749, #725.

**Symptom.** A Windows identity drawn at the ratio Firefox reports at 175% (60/34, 1.7647058823529411) claimed `window.devicePixelRatio` 1.75 and a screen 18 px too wide. On a 3840x2160 monitor the claim was 2194x1234; the browser renders 2176x1224. A drawn 60/35 (1.7143) claimed the same 2194x1234 against 2240x1260 rendered.

**Root cause.** The display-mode table, `plausibleDpr` in `launcher-constants.json`, lists the OS's nominal steps, and the launchers compared a drawn ratio with it as floats:

```python
return float(dpr) not in {float(v) for v in allowed}
```

Gecko rounds app units per device pixel to a whole number (`gfx/src/nsDeviceContext.cpp:52-55`), so only 1.75 of those entries is not a ratio it reports: 175% is 60/34. A drawn 60/34 was "zoomed" and repaired to 1.75 with the geometry rescaled by 1.0084, while the pref the launcher writes for 1.75 renders at 60/34.

**Fix.** A ratio is a display mode when its rendered scale is the rendered scale of a table entry (`rendered_scale`, moved from `utils.py` to `coherence.py` so the rule can use it; `renderedScale` in TypeScript, `RenderedScale` in goapi). The repair target and the claimed ratio are that rendered scale, and a mode's nominal 1.75 or a preset's 15-digit 1.76470588235294 is repaired to it. A zoom (60/55, 60/35, macOS 2.4) is still repaired to the nearest mode. `coherence.validate` flags a ratio that is a mode's nominal 1.75 or truncated value too ("... is not the ratio Firefox reports for a display mode win offers, 1.7647058823529411"), so a caller's `window.devicePixelRatio` of 1.75 is kept and gets the second `LeakWarning` naming 60/34. A preset launch never carries a ratio in the config (`from_preset` drops it, measured: a v150 preset at 1.76470588235294 launches with none), so it needs no normalisation. The rendered display modes are built once per OS (`DISPLAY_MODES`). The table is unchanged. The rule is `a-display-mode-is-the-scale-it-renders-at` in [`ci/tribal-rules.yml`](../ci/tribal-rules.yml).

Rejected: listing every 60/n as a mode, because a zoom is a 60/n too (1.0909 is 60/55) and none would be repaired; a tolerance, a constant to tune that leaves 1.75 in the config.

**Evidence.** The entry-point tests on main's code (4 Windows rows and a macOS control, each port):

```text
FAILED python/tests/test_claimed_screen.py::test_a_windows_ratio_is_claimed_at_the_scale_the_browser_renders_at[1.7647058823529411-css0-want0]
E       AssertionError: assert 1.75 == (60 / 34)
E       assert (2194, 1234) == (2176, 1224)
4 failed, 3 passed, 61 deselected
```

```text
     × claims a Windows ratio at the scale the browser renders at: 60/34
AssertionError: expected 1.75 to be 1.7647058823529411 // Object.is equality
AssertionError: expected [ 2194, 1234 ] to deeply equal [ 2176, 1224 ]
      Tests  4 failed | 64 passed (68)
```

```text
    --- FAIL: TestAWindowsRatioIsClaimedAtTheScaleTheBrowserRendersAt/60/34
        claimed_screen_test.go:293: window.devicePixelRatio 1.75, want 1.7647058823529411
        claimed_screen_test.go:296: screen [2194 1234], want [2176 1224]
```

Green with the fix (local, exit status 0 each):

```text
python/tests:  1323 passed, 74 skipped        exit 0
ci/tests:      525 passed, 1 skipped          exit 0
goapi:         go vet ./... ok; go test ./... ok   exit 0
typescript:    claimed-screen, coherence and launch caller-config tests pass
               (4 identity-golden webgl cases and 3 #753 bundle-launch cases fail here: no fpgen model, no runnable bundle)
```

Tests and goapi runs of the head that claims green are in the PR body.

Changed numbers in the vectors, each from the rule:

- `goapi/pkg/fingerprint/testdata/coherence-vectors.json`: a repaired ratio of 1.75 is 1.7647058823529411; a repaired ratio of 1 is written `1.0`, the float rendered scale (read as the same number); six new `ratios` rows (60/34, 1.75, 1.76470588235294, 60/35 on Windows, 1.75 on Linux, 2.4 on macOS); four new `rules` rows, `win` with a ratio of 1.75, 60/34, 1.76470588235294 and 60/35 (1.75 and 1.76470588235294 now violate with the "ratio Firefox reports" text and repair to 60/34, 60/34 is coherent, 60/35 is no display mode).
- `goapi/testdata/display-scale-vectors.json`: 1.1 and 1.75 are no longer claimed ratios (they render at 12/11 and 60/34), so the rows use 12/11 and 60/34. The screens are unchanged.
- `python/tests/test_coherence.py`: the midpoint of two steps repairs to the lower step's rendered ratio, so the one below 2 on Windows is 60/34.

**What misled the investigation.** The issue read the table as a list of OS percentages, and the fpgen data as "1.75 is never drawn". It is drawn (0.88% of 2500 Windows draws), next to 60/34 (0.44%), and the v150 presets hold 60/34 only truncated to 15 digits (8 Windows presets), which is no float64 equal to 60/34. At 1920x1080 the geometry floor hid the effect; a 4K identity shows it.

## #753: a user agent of another OS drew two identities and no warning

**Resolved by:** #753. Refs #746 and #758.

**Symptom.** A macOS `navigator.userAgent` beside the Windows preset gave macOS fonts and voices in pythonlib and Windows ones in goapi, with `navigator.appVersion` `5.0 (Windows)` in the first and `5.0 (Macintosh)` in the second. The reverse pair also differed in two scrollbar prefs. No launcher said the user agent contradicted `navigator.platform`.

**Root cause.** goapi's `applySource` returned the preset platform's OS while its later steps took the user agent's (`uaOSDir`), and it derived `appVersion` from the final user agent where `from_preset` keeps the preset's. No coherence rule compared the user agent with the platform, and a rule with no repair could not report the caller's keys. pythonlib and TypeScript redrew voices beside the preset's other voice key: the browser reads `voices:speechd` first (`AddSpoofedVoices` in `voice-spoofing.patch`), so a Linux preset under a Windows user agent gave a Windows identity Linux voices.

**Fix.** goapi takes the OS from the final user agent (`targetOSOf`) and sets a preset's `appVersion` from the preset's own. All three launchers gained the report-only coherence rule `ua-matches-platform`, and pythonlib and TypeScript drop both preset voice keys before the redraw. The decision is `a-user-agent-of-another-os-is-kept-and-warned` in `ci/tribal-rules.yml`. Not taken: refusing the launch, and deriving `platform`, `oscpu` and `appVersion` from the user agent; both would replace values the caller or the preset gave, and the maintainer chose to keep the user agent and warn.

**Evidence.** `goapi/ua_other_os_test.go`, `python/tests/test_ua_other_os.py` and the `preset_*_ua_*`, `fpgen_windows_ua_macos` and `generate_os_windows_ua_macos` conformance scenarios, in a Linux container. On main the new scenarios give:

```text
$ python -m ci.run_conformance        # main 1ec82875 + the scenarios
111 of 140 scenarios compared, 7522 keys matched; 60 unlisted differences      # exit 1
$ go test -run AUserAgentOfAnotherOS .   # main
ua_other_os_test.go:54: ... on Win32 preset: fonts lack "Helvetica Neue"
ua_other_os_test.go:60: ...: warned false, want true
$ pytest python/tests/test_ua_other_os.py   # coherence rule removed
2 failed, 1 passed
```

With the fix:

```text
111 of 140 scenarios compared, 7575 keys matched; 0 unlisted differences      # exit 0
ok  	github.com/lang315/camoufox/goapi
3 passed                     # pytest
Tests  141 passed (141)      # TypeScript launch-golden
```

Mutation: goapi's `applySource` back on the preset platform's OS fails 3 checks; the TypeScript rule disabled fails 4 golden scenarios.

**What misled the investigation.** The issue listed five differing keys, all from a macOS user agent on the Windows preset. A Linux user agent differs in 15 or more, because pythonlib also rewrites `navigator.platform` and `navigator.oscpu` for it.

## #750: a devPixelsPerPx of -1, a word or a number was misread

**Resolved by:** #750. Refs #725, #749.

**Symptom.** With `-1` or `0` the launch claimed a drawn zoomed ratio's nearest display mode while the browser rendered at the system's scale. `'abc'` failed only a Linux headed Python launch; TypeScript and goapi launched. `'inf'` claimed a 0x0 screen. A number (`2`, `1.5`) started a browser that quit at once.

**Root cause.** Each reader parsed the pref on its own, and the value still reached the browser:

```python
pref = float((prefs or {}).get('layout.css.devPixelsPerPx') or -1)
```

The launcher's own pref is set with `setdefault`, so a caller's `-1` stayed. A float pref is a string: `camoufox.cfg`'s `setIntPref` fails on it with `NS_ERROR_UNEXPECTED` and quits (e2e run 49828888611).

**Fix.** `_check_scale_pref` (Python), `checkScalePref` (TypeScript and goapi) run before anything reads the pref: `<= 0` and `''` are dropped, a positive finite decimal string is kept, everything else raises. A positive pref too small to render is refused too: `60 / 1e-40` overflows float32, `1e-50` is 0 as float32, and `1e-400` parses to 0 outright. goapi's `checkScalePref` returns the rendered scale, so it parses the pref once. The rule is `a-scale-pref-is-a-positive-string-or-none` in [`ci/tribal-rules.yml`](../ci/tribal-rules.yml).

Rejected: widening goapi's type switch to every numeric type, as the issue proposed, because a number never renders. Rejected: turning a number into a string for the caller, which hides a launch that never worked. Rejected: keeping a `<= 0` pref and leaving `window.devicePixelRatio` out, which leaves the window fit with no scale to use.

**Evidence.** The new entry-point tests on #749's sources (excerpts of the failing lines):

Python:

```text
FAILED python/tests/test_claimed_screen.py::test_a_pref_that_names_the_systems_scale_is_no_pref[-1]
FAILED python/tests/test_claimed_screen.py::test_a_pref_firefox_cannot_take_as_a_scale_is_refused[abc]
FAILED python/tests/test_claimed_screen.py::test_a_pref_firefox_cannot_take_as_a_scale_is_refused[1e-50]
FAILED python/tests/test_claimed_screen.py::test_a_pref_firefox_cannot_take_as_a_scale_is_refused[2]
22 failed, 76 deselected in 1.20s
```

TypeScript:

```text
     × takes "-1" as no pref
     × refuses the scale pref "abc"
     × refuses the scale pref "1e-50"
     × refuses the scale pref 2
      Tests  21 failed | 79 skipped (100)
```

goapi:

```text
--- FAIL: TestAScalePrefIsAPositiveStringOrNone (0.27s)
    claimed_screen_test.go:351: "-1": window.devicePixelRatio 0x7fdba48fd5c0, pref -1, want 1 and "1"
    claimed_screen_test.go:351: "0": window.devicePixelRatio 0x7fdba788a2a0, pref 0, want 1 and "1"
    claimed_screen_test.go:351: "": window.devicePixelRatio 0x7fdba4a53060, pref , want 1 and "1"
    claimed_screen_test.go:351: "-0.5": window.devicePixelRatio 0x7fdba4b28290, pref -0.5, want 1 and "1"
    claimed_screen_test.go:356: "abc": error <nil>, want one naming the pref
    claimed_screen_test.go:356: "nan": error <nil>, want one naming the pref
    claimed_screen_test.go:356: "inf": error <nil>, want one naming the pref
    claimed_screen_test.go:356: "-inf": error <nil>, want one naming the pref
    claimed_screen_test.go:356: "1e39": error <nil>, want one naming the pref
    claimed_screen_test.go:356: "1e-40": error <nil>, want one naming the pref
    claimed_screen_test.go:356: "1e-50": error <nil>, want one naming the pref
    claimed_screen_test.go:356: "1e-400": error <nil>, want one naming the pref
    claimed_screen_test.go:356: " 2": error <nil>, want one naming the pref
    claimed_screen_test.go:356: "1_0": error <nil>, want one naming the pref
    claimed_screen_test.go:356: "0x2": error <nil>, want one naming the pref
    claimed_screen_test.go:356: 2: error <nil>, want one naming the pref
    claimed_screen_test.go:356: 2: error <nil>, want one naming the pref
    claimed_screen_test.go:356: true: error <nil>, want one naming the pref
    claimed_screen_test.go:365: named string: window.devicePixelRatio 0x7fdba7a009e0, want 1.25
FAIL	github.com/lang315/camoufox/goapi	0.692s
```

With the fix:

```text
Python: 22 passed, 76 deselected in 0.59s
TypeScript: Tests  21 passed | 79 skipped (100)
goapi: ok  	github.com/lang315/camoufox/goapi	0.690s
```

**What misled the investigation.** goapi's `float64` and `int` cases read as support for numeric prefs; a launch with one never got as far as rendering.

## #749: a devPixelsPerPx pref was taken as written, not as Gecko renders it

**Resolved by:** #749. Refs #724, #725.

**Symptom.** At a caller's `layout.css.devPixelsPerPx` of `2.66667`, the launchers claimed a 1439x809 screen on a 3840x2160 monitor. That is 3925 device pixels wide. Found by reading the code, then measured.

**Root cause.** Gecko counts 60 app units per CSS pixel and rounds the app units per device pixel to a whole number (`nsDeviceContext::ComputeAppUnitsPerDevPixelForWidgetScale`, `std::max(1, NS_lround(AppUnitsPerCSSPixel() / aScale.scale))`, a float division), so `2.66667` renders at 60/22. All three launchers fitted the window, and moved a drawn zoomed ratio, at the number as written:

```python
return pref if pref > 0 else float(_dpr_pref(config.get('window.devicePixelRatio') or 1))
```

Measured on main's browser under Xvfb (e2e run 49828888611, a 1000x700 window with no ratio in the config):

| pref | `devicePixelRatio` | X window |
|---|---|---|
| 2.66667 | 2.72727 | 2727x1909 (as written: 2667x1867) |
| 2.72727 | 2.72727 | 2727x1909 |
| 1.25 | 1.25 | 1250x875 |
| 1.09091 | 1.09091 | 1091x764 |

**Fix.** `_rendered_scale` (Python), `renderedScale` (TypeScript and goapi) return `60 / max(1, floor(float32(60 / float32(pref)) + 0.5))`, used where the pref is read as a scale: the window fit and the target of a drawn zoomed ratio. That is Gecko's arithmetic in the version CI builds: [`ComputeAppUnitsPerDevPixelForWidgetScale`](https://github.com/mozilla-firefox/firefox/blob/FIREFOX_159_0_RELEASE/gfx/src/nsDeviceContext.cpp#L52-L55) divides the `int32_t` 60 by a `float` scale and rounds with [`NS_lround`](https://github.com/mozilla-firefox/firefox/blob/FIREFOX_159_0_RELEASE/xpcom/ds/nsMathUtils.h#L27-L29), half away from zero. `float32` matters: 60 / 4.8 rounds to 12 there and to 13 in float64.

Rejected: dividing by the pref as written, #724's approach, which is what this bug is. Rejected: rounding in float64, which gives another scale than Gecko at 4.8. Rejected: deciding whether a ratio stays claimed from the written pref while rescaling by the rendered one, which names two scales for one window.

This corrects #724's premise that `1.66667` renders at 1.66667. A caller's `1.75` renders at 60/34, which is no display mode, so `window.devicePixelRatio` now stays out of the config and the browser reports the ratio it renders at. (Corrected by #762: 60/34 is the display mode 1.75 renders at, so a caller's `1.75` is claimed as 60/34.) The rules are `claimed-screen-keeps-a-desktop-size` and `a-pref-no-display-mode-offers-leaves-the-ratio` in [`ci/tribal-rules.yml`](../ci/tribal-rules.yml).

**Old expectations that moved.** `goapi/testdata/display-scale-vectors.json` was regenerated from pythonlib: its `scale` is now the rendered one (`1.66667` becomes `1.6666666666666667`, which is 60/36), so each screen divided by it moved.

| pref | rendered at | 1920x1080 monitor, before and after |
|---|---|---|
| `1.66667` | 60/36 | 1151x647, 1152x648 |
| `1.09091` | 60/55 | 1759x989, 1760x990 |
| `1.1` | 60/55 | 1745x981, 1760x990 |
| `1.75` | 60/34 | 1097x617, 1088x612 |

The launcher tests changed for the same reason. 1151 became 1152 and 1759 became 1760 (rows above). 719 became 704 because a ratio of 8/3 writes `2.66667`, which renders at 60/22. The float-product guard used the pref `1.1`, which now renders at 60/55 and no longer overshoots its 1430 px monitor. It uses `2.06897` (60/29) on 1740 px, where `int(1740 / (60/29)) * (60/29)` passes 1740, and its expected width moved from 1299 to 840, which is that monitor's 841 less the one pixel the guard takes back.

**Evidence.** The new and moved tests on `origin/main`'s launcher sources:

Python:

```text
E       assert (1439, 809) == (1408, 792)
E       assert (1600, 900) == (1536, 864)
E       assert (1440, 810) == (1408, 792)
3 failed, 40 deselected in 0.46s
```

TypeScript:

```text
AssertionError: expected [ 1440, 810 ] to deeply equal [ 1408, 792 ]
AssertionError: expected [ 1439, 809 ] to deeply equal [ 1408, 792 ]
AssertionError: expected [ 1600, 900 ] to deeply equal [ 1536, 864 ]
AssertionError: expected [ 1151, 647 ] to deeply equal [ 1152, 648 ]
AssertionError: expected [ 1759, 989 ] to deeply equal [ 1760, 990 ]
      Tests  5 failed | 39 skipped (44)
```

goapi:

```text
--- FAIL: TestTheScreenIsCutAtTheScaleGeckoRoundsThePrefTo (0.24s)
    claimed_screen_test.go:311: pref 2.66667 headless=false: screen [1439 809], want [1408 792]
    claimed_screen_test.go:311: pref 4.8 headless=false: screen [1600 900], want [1536 864]
    claimed_screen_test.go:311: pref 2.66667 headless=true: screen [1440 810], want [1408 792]
FAIL	github.com/lang315/camoufox/goapi	0.734s
```

With the fix:

```text
Python: 3 passed, 40 deselected in 0.56s
TypeScript: Tests  5 passed | 39 skipped (44)
goapi: ok  	github.com/lang315/camoufox/goapi	0.625s
```

**What misled the investigation.** `1.09091`, `1.25` and `1.66667`, the values the earlier tests used, render within a fraction of a pixel of the number written, so dividing by either passed everywhere but at a boundary.

## #739: every context of a browser answered HEVC as the launch did

**Resolved by:** #754.

**Symptom.** A context of another OS than the launch's claimed the launch's HEVC decoders: on a Linux host launched as Windows, a Linux context answered `canPlayType('video/mp4; codecs="hvc1…"')` with `probably`. A context of another OS in a launch of the host's own claimed the host's. Found by reading the code.

**Root cause.** `media-codec-spoofing.patch` answered only from `mediaCapabilities:canPlayType` and `:decodingInfo`, which `MaskConfig` reads once per process from `CAMOU_CONFIG`. The launchers set them for the launch's OS alone, and none of the per-context setters covered codecs. goapi drew the codec maps for each context and never sent them.

**Fix.** A per-context setter, `window.setHevcSupport("yes" | "no" | "real")`, stored in `RoverfoxStorageManager` (`HevcSupportManager`). `canPlayType`, `decodingInfo` and `MediaSource::IsTypeSupported`, whose five callers (EME and `changeType` among them) now pass the context id, read it for `hvc1`/`hev1`; unset keeps the launch keys. All three launchers send it in every context's init script, the host's own OS as `real`, unless the caller set the launch's codec keys (recorded where the launch decides them, not by comparing values: a caller may pass exactly the launcher's claim) or the launch is goapi's `WithNoFingerprint`, which claims none. A context whose preset names no platform keeps the launch's and is sent nothing. Sending only for a foreign OS was rejected: on a Linux host, a Linux context of a Windows launch would keep the Windows claim. Passing `HostOS` to goapi's `Generate` for a context was rejected too: it narrows the font draw.

**Evidence.** The entry-point tests on the tree before the fix: Python `test_context_hevc.py` 10 failed and 3 passed, TypeScript `context-hevc.test.ts` 9 failed and 3 passed, goapi `TestContextIsSentItsOwnHEVCState` `sent ""` in all nine cases; green after. The guard `context-hevc.py` ran red on main's browser and green on the patched one (the CI runs are in #754). Linux has no HEVC decoder, so `real` and `no` read alike in CI.

**What misled.** The guard's first control codec was H.264, which the CI runner cannot decode, so the red run on main's browser also failed on the control, for a reason of its own.

## #746: an empty navigator.userAgent built an identity of two operating systems

**Resolved by:** #746. Refs #728, #744 and #753.

**Symptom.** With a preset and `config={'navigator.userAgent': ''}`, goapi and pythonlib differed in 7 keys (fonts, `voices:speechd`, both `mediaCapabilities`, `navigator.appVersion`, `screen.availHeight`, `window.outerHeight`). On a Linux host a macOS preset got Linux fonts and speechd voices from pythonlib beside `MacIntel`, and pythonlib and goapi sent the empty user agent to the browser. A preset whose own `navigator.userAgent` was `""` was read as having none.

**Root cause.** No launcher refused the value. pythonlib's `get_target_os` (`utils.py`) reads an empty user agent as unset and takes the host's OS, while the preset still supplies the rest. goapi's `applySource` keeps the preset's OS, its later `uaOSDir` calls take the host's, and `setAppVersion` derives nothing from `""`. A preset's `""` was skipped as absent by `from_preset`, `fromPreset` and `applyPreset`.

**Fix.** All three refuse the config key where they refuse an empty CPU key (`coherence.refuse_empty_identity`, `refuseEmptyIdentity`, `fingerprint.RefuseEmptyIdentity`), and a preset's own value where the preset is read (`from_preset`, `fromPreset`, `applySource`). A Go `Preset` field cannot tell `""` from absent, so `PresetNavigator.UnmarshalJSON` notes an explicit empty one; a preset without the key is still accepted. The decision is `empty-user-agent-is-refused` in `ci/tribal-rules.yml`. Copying pythonlib's OS choice into goapi was not taken: every launcher would then build the mixed identity.

**Known edge.** Playwright's own `user_agent=""` (TypeScript `userAgent: ""`) to `NewContext` is not refused: it is Playwright's option, not a config key, and `AGENTS.md` says not to pass it.

**Evidence.** `python/tests/test_empty_user_agent.py`, the `an empty navigator.userAgent` block of `typescript/tests/launch.test.ts` and `goapi/empty_identity_test.go`. With the check removed:

```text
$ pytest python/tests/test_empty_user_agent.py
E       Failed: DID NOT RAISE ValueError
6 failed in 0.75s

$ cd typescript && vitest run tests/launch.test.ts -t 'an empty navigator.userAgent'
AssertionError: expected [Function] to throw error including 'navigator.userAgent must be a user ag…' but got 'browserType.launch: Failed to launch …'
AssertionError: expected [Function] to throw an error
      Tests  6 failed | 201 skipped (207)

$ cd goapi && go test -count=1 -run 'RefusesAnEmptyIdentityKey|APresetsEmptyUserAgentIsRefused' .
empty_identity_test.go:48: navigator.userAgent (preset): error <nil>, want "camoufox: navigator.userAgent must be a user agent string, not ''"
empty_identity_test.go:77: empty userAgent, context: error <nil>, want refused true
FAIL	github.com/lang315/camoufox/goapi	0.630s
```

With the fix:

```text
6 passed in 0.19s
      Tests  6 passed | 201 skipped (207)
ok  	github.com/lang315/camoufox/goapi	0.210s
```

The conformance scenarios, with goapi's checks left out and then in:

```text
unlisted difference: config_empty_user_agent: error
unlisted difference: preset_empty_user_agent: error
unlisted difference: preset_own_empty_user_agent: error
104 of 133 scenarios compared, 7094 keys matched; 3 unlisted differences    # exit 1
104 of 133 scenarios compared, 7094 keys matched; 0 unlisted differences    # exit 0
```

**What misled the investigation.**

- The issue reported differences for an empty `navigator.platform` and `navigator.oscpu` too. Neither reproduced after #742; `preset_empty_platform` and `preset_empty_oscpu` keep them that way.
- On a macOS host the red TypeScript launches and goapi's drawn and launch cases fail in the host-GPU probe of a stub browser, because `""` makes the host's OS the identity's. The context cases and goapi's preset case show the value going through.

## #744: an empty cpu:arch or cpu:manufacturer was not refused

**Resolved by:** #744. Refs #728 and #596.

**Symptom.** `launch_options(config={'cpu:arch': ''})` raised `ValueError: No GPU fpgen has recorded from Firefox on win sits beside a  CPU` (`on mac`) for a drawn Windows or macOS identity. A drawn Linux one launched claiming llvmpipe, and with a preset, a `webgl_config`, the host's GPU or `block_webgl` the empty value went to the browser. goapi launched in every case. Where the GPU implied a maker, it added that `cpu:manufacturer` beside the empty architecture and, on an x86 one, set `general.cpu_identity`.

**Root cause.** No launcher checked the caller's CPU keys. In pythonlib `cpu_conflict` turns `resolve_cpu`'s `ValueError` into a warning, so the only refusal was the GPU draw's (`gpu_fits_cpu` compares `arch is None`, and `''` is not). goapi's `gpuFitsCPU` and `CPUIdentityPref` read `""` as an unset architecture, and `SetCPUDefault` filled in a maker beside it where pythonlib's `set_cpu_default` stops.

**Fix.** All three refuse an empty `cpu:arch` or `cpu:manufacturer` where they first read the caller's keys, before any draw and before the manual-config warnings: `coherence.refuse_empty_identity` in `launch_options` and `generate_context_fingerprint`, `refuseEmptyIdentity` in the TypeScript port, `fingerprint.RefuseEmptyIdentity` in `planLaunch` (goapi's `NewContext` takes no config). The decision is `empty-cpu-key-is-refused` in `ci/tribal-rules.yml`. Making goapi copy pythonlib's old behaviour was not taken: it would have kept the llvmpipe claim on Linux.

**Evidence.** The entry-point tests in `python/tests/test_cpu.py`, `typescript/tests/launch.test.ts` (the `an empty` blocks) and `goapi/empty_cpu_test.go`: a launch, a preset launch and, in pythonlib and TypeScript, a context override. Two more pin that no leak warning about another key comes before the refusal. First with every call to the check removed, then with the fix:

```text
$ pytest python/tests/test_cpu.py -k empty_cpu
E       Failed: DID NOT RAISE ValueError                                        # launch, preset, context
E       assert ['Please use ...doing=True`.'] == []                             # the warning about timezone
6 failed, 61 deselected, 3 warnings in 1.08s                                    # without
6 passed, 61 deselected in 0.04s                                                # with

$ cd typescript && vitest run tests/launch.test.ts -t 'an empty'
AssertionError: promise resolved "{ …(5) }" instead of rejecting                # two launches and the preset
AssertionError: expected [Function] to throw an error                           # two context overrides
TypeError: Cannot read properties of undefined (reading 'message')              # the warning order: nothing was thrown
Tests  6 failed | 195 skipped (201)                                             # without
Tests  6 passed | 195 skipped (201)                                             # with

$ cd goapi && go test -count=1 -run RefusesAnEmptyCPUKey .
empty_cpu_test.go:44: cpu:arch (drawn): error <nil>, want "camoufox: cpu:arch must be one of ('x86', 'arm'), not ''"
empty_cpu_test.go:44: cpu:arch (preset): error <nil>, want "camoufox: cpu:arch must be one of ('x86', 'arm'), not ''"
FAIL    github.com/lang315/camoufox/goapi    0.740s                             # without, 6 cases
ok      github.com/lang315/camoufox/goapi    0.233s                             # with
```

#746 later renamed `goapi/empty_cpu_test.go` to `empty_identity_test.go` and its test to `TestPlanLaunchRefusesAnEmptyIdentityKey`; the output above is as those runs printed it.

The conformance scenarios `config_cpu_arch_empty`, `config_cpu_arch_empty_preset` and `config_cpu_manufacturer_empty`, with goapi's check left out:

```text
unlisted difference: config_cpu_arch_empty: error
unlisted difference: config_cpu_arch_empty_preset: error
unlisted difference: config_cpu_manufacturer_empty: error
102 of 128 scenarios compared, 6946 keys matched; 3 unlisted differences    # exit 1
102 of 128 scenarios compared, 6946 keys matched; 0 unlisted differences    # exit 0, with it
```

**What misled the investigation.**

- The issue said pythonlib refuses the value through `cpu_conflict`. It does not: the one `ValueError` seen came from the GPU draw, on an identity that happened to draw one. Probing one launch says nothing about the other paths.
- Running the launch goldens on macOS makes every scenario differ, the controls too, so a comparison there is no evidence. The matrix was taken in a Linux container with control rows that matched.

## #732: goapi contexts of one preset shared their fonts and voices

**Resolved by:** #732.

**Symptom.** Found by reading. Every `NewContext(WithContextPreset(p))` of one preset drew the same fonts and voices; Python's `NewContext(preset=p)` draws them anew for each context.

**Root cause.** `planContext` passed the preset to `fingerprint.Generate` as `Options.Preset`, and `PinnedSalt` salts any preset with `IdentitySalt(preset)`. That is `launch_options`' rule. `generate_context_fingerprint` calls `from_preset` with no salt, which draws a fresh one.

```go
// PinnedSalt, pkg/fingerprint/generator.go
case opts.Preset != nil:
    from = opts.Preset
```

```python
# from_preset, python/src/camoufox/fingerprints.py
if salt is None:
    salt = identity_salt()
```

**Fix.** `Options.UnpinnedPreset`, set only by `planContext`, leaves the identity unpinned, so `Generate` draws the salt from the context's random source. The launch path keeps a `WithPreset` identity pinned. Setting `FreshSalt` instead does not work: a preset wins over it.

**Behaviour change.** A caller who relied on contexts of one preset repeating their fonts and voices now gets fresh ones.

**Evidence.**

```text
# base: origin/main's context_identity.go and generator.go, with the new test
$ go test -run TestTwoContextsOfOnePresetDrawTheirOwnIdentity -v .
=== RUN   TestTwoContextsOfOnePresetDrawTheirOwnIdentity
    context_plan_test.go:85: two contexts of one preset drew the same 281 fonts
--- FAIL: TestTwoContextsOfOnePresetDrawTheirOwnIdentity (0.00s)
FAIL
FAIL	github.com/lang315/camoufox/goapi	0.391s
FAIL

# with the fix
=== RUN   TestTwoContextsOfOnePresetDrawTheirOwnIdentity
--- PASS: TestTwoContextsOfOnePresetDrawTheirOwnIdentity (0.00s)
PASS
ok  	github.com/lang315/camoufox/goapi	0.388s

# mutation: UnpinnedPreset: true removed from planContext
=== RUN   TestTwoContextsOfOnePresetDrawTheirOwnIdentity
    context_plan_test.go:85: two contexts of one preset drew the same 281 fonts
--- FAIL: TestTwoContextsOfOnePresetDrawTheirOwnIdentity (0.00s)
FAIL
FAIL	github.com/lang315/camoufox/goapi	0.383s
FAIL
```

**What misled.** A first test also compared voices. They stayed equal with the fix, because most seeds draw the stock Windows voice list, so only the fonts show the salt.

## #745: three launch-argv rule tests captured no `Popen` call on a macOS host

**Resolved by:** #745.

**Symptom.** Three tests in `browser/tests/native/test_tribal_rules.py` failed on macOS and passed on Linux, because no `Popen` call was captured: the two Xvfb tests printed `argv was: []` and the GPU display test printed a `None` argv. CI runs the suite on Linux only, so it never saw them.

**Root cause.** Test-only. The tests faked `Popen` but not the host. `VirtualDisplay.get()` calls `_assert_linux()` (`python/src/camoufox/virtdisplay.py`) before it reaches `Popen`, and that gate refuses any other host:

```python
if OS_NAME != "lin":
    raise VirtualDisplayNotSupported("Virtual display is only supported on Linux.")
```

**Fix.** Both fakes also set `virtdisplay.OS_NAME` to `"lin"`, so the rules are checked on every host.

**Evidence.** `pytest browser/tests/native/test_tribal_rules.py` on macOS, before and after:

```text
# before
FAILED browser/tests/native/test_tribal_rules.py::test_displays_are_claimed_with_displayfd_not_a_lockfile_scan
FAILED browser/tests/native/test_tribal_rules.py::test_xvfb_carries_a_parent_death_signal
FAILED browser/tests/native/test_tribal_rules.py::test_the_gpu_display_claims_its_display_with_displayfd
3 failed, 56 passed in 2.29s
# after
59 passed in 2.08s
```

With the fix, each mutation of `virtdisplay.py`, also on macOS, turns its test red:

```text
# -displayfd dropped
FAILED browser/tests/native/test_tribal_rules.py::test_displays_are_claimed_with_displayfd_not_a_lockfile_scan
FAILED browser/tests/native/test_tribal_rules.py::test_the_gpu_display_claims_its_display_with_displayfd
2 failed, 57 passed in 1.70s
# pass_fds=()
FAILED browser/tests/native/test_tribal_rules.py::test_displays_are_claimed_with_displayfd_not_a_lockfile_scan
1 failed, 58 passed in 1.56s
# setpriv wrapper dropped
FAILED browser/tests/native/test_tribal_rules.py::test_xvfb_carries_a_parent_death_signal
1 failed, 58 passed in 1.73s
```

**What misled.** The helper's `except Exception: pass` around `get()`, and `pytest.raises(Exception)` in the GPU test, swallowed the host refusal. The failure then blamed the rule when the launch never reached `Popen`.

## #725: a devPixelsPerPx no display mode offers could fail a headful launch

**Resolved by:** #725. Refs #719.

**Symptom.** A headful launch with a caller's `layout.css.devPixelsPerPx` such as `1.09091` or `2.66667` (or `1.25` for a macOS identity) was refused for an identity drawn at a browser zoom: `window.outerWidth 1919 at display scale 1.09091 needs 2093.46 pixels, but this monitor has 1920`. A Windows or macOS host raised too when its monitor was smaller than the drawn screen (1490 px on 1366), and on a larger monitor launched with a config naming a ratio of 1 or 2 while the pref was another.

**Root cause.** `launch_options` moved the drawn ratio to the pref, rescaled the geometry and fitted the window at that scale. `coherence.apply` then saw a ratio that is no display mode, and its `device-pixel-ratio` rule moved it to the nearest mode and rescaled again, growing the fitted window:

```python
Rule('device-pixel-ratio', _check_device_pixel_ratio, repair_device_pixel_ratio, CSS_GEOMETRY_KEYS),
```

The same in TypeScript (`coherence.ts`) and goapi (`coherence.go`).

**Fix.** `repair_device_pixel_ratio` leaves `window.devicePixelRatio` out of the config when the target it was given is no display mode. The geometry is still rescaled to the target, the browser reports the ratio it renders at, and the rule finds nothing to move. A pref that is a display mode is claimed as before, and a `window.devicePixelRatio` the caller set is not touched. Headless launches change the same way: their geometry stays at the pref's scale.

Rejected: keeping the pref's value in the config and exempting it from the rule, either by counting it among the caller's keys (a `LeakWarning` naming a key the caller never set) or by passing the pref to `apply()` (a new argument in three ports). Fitting the window again after `apply()` stops the refusal but leaves the config naming one ratio while the browser renders another. The decision is `a-pref-no-display-mode-offers-leaves-the-ratio` in [`ci/tribal-rules.yml`](../ci/tribal-rules.yml).

**Evidence.** The fix's entry-point tests, on `dc6767c7`'s sources and then with the fix. On the old sources the eight headful cases are refused, the headless case finds a ratio of 1 and a 1920x1080 screen, and the two display-mode controls pass.

```text
$ pytest python/tests/test_claimed_screen.py -k 'pref_no_display_mode or pref_that_is_a_display or headless_launch_leaves'
9 failed, 2 passed, 29 deselected in 1.32s       # dc6767c7
11 passed, 29 deselected in 0.80s                # with the fix

$ cd typescript && vitest run tests/claimed-screen.test.ts -t 'leaves the ratio|display mode'
Tests  9 failed | 2 passed | 30 skipped (41)     # dc6767c7
Tests  11 passed | 30 skipped (41)               # with the fix

$ cd goapi && go test -count=1 -v -run 'APrefNoDisplayMode|APrefThatIsADisplayMode' .
--- FAIL: TestAPrefNoDisplayModeOffersLeavesTheRatioToTheBrowser (0.31s)            # dc6767c7, all 8 subtests
--- FAIL: TestAPrefNoDisplayModeOffersLeavesTheRatioToTheBrowserHeadless (0.01s)    # dc6767c7
ok  	github.com/lang315/camoufox/goapi	0.753s                                    # with the fix, all pass
```

With the new condition disabled, the same nine cases fail in each port, and so do the new vector rows that goapi and TypeScript replay from pythonlib. A sweep of 4500 seeded pythonlib launches (100 seeds, three OSes, five prefs, a Linux host on 1080x1920, 1440x2560 and 1920x1080) raised 148 times without the fix and never with it.

**What misled the investigation.** The older fits-on-display tests set the pref but draw a ratio of 1, so no zoom was repaired and `apply()` never rescaled.

## #733: goapi hashed WithMainWorldEval, WithCanvasNoise and WithWebRTCLocalIP into a pinned identity's salt

**Resolved by:** #733. Refs #705, #628.

**Symptom.** A goapi launch whose `Config` names `navigator.userAgent`, with `WithMainWorldEval(true)`, drew other fonts, voices, WebGL parameters, media devices and locale than the same launch without the option, and than pythonlib's `main_world_eval=True` for the same config. Found by reading the code, not by a run.

**Root cause.** #726 made the options write the launch's own copy of the config, but did it right after `cfg.Promote(schema)`, at the top of `planLaunch`. Everything after it read the config with the options already in it:

```go
cfg.Promote(schema)
if lc.mainWorldEval && cfg.AllowMainWorld == nil { cfg.AllowMainWorld = config.Bool(true) } // and the canvas noise, the WebRTC IP
keep, _ := fingerprint.CallerKeys(cfg)       // counted allowMainWorld as a key the caller set
fingerprint.PinnedSalt(cfg, ...)             // WithNoFingerprint: hashes cfg.Marshal()
fingerprint.Generate(cfg, ...)               // pinnedSalt hashes cfg.Marshal() when the UA is named
```

`utils.py` takes `identity_salt(dict(config))` and `_caller_keys = frozenset(config)` before it writes `set_into(config, 'allowMainWorld', True)`. Before #726 the options wrote into the caller's `Config`, so the salt hashed them then too.

**Fix.** The three writes moved to where `planLaunch` writes `allowAddonNewtab`, after the salt, the caller-key snapshot, the draw and the geoip lookup, which is where Python writes `main_world_eval`. The decision is `goapi-options-write-after-the-salt` in `ci/tribal-rules.yml`. The #726 precedence is unchanged: `WithMainWorldEval` applies only when the caller's config has no `allowMainWorld`; the canvas noise and the WebRTC IP options win. `WithCanvasNoise` and `WithWebRTCLocalIP` have no Python option; they go to the same place because they are written the same way, and a key written by an option is no more a caller's key than `allowMainWorld` is.

**Evidence.** `TestPlanLaunchOptionsDoNotMoveAPinnedIdentity` (`goapi/option_salt_test.go`) plans a UA-pinned config with and without each option, on the drawing path and on `WithNoFingerprint` with geoip (the one draw a pinned salt moves there is the locale), and requires every key the option does not write to equal the launch without it.

```text
origin/main launch.go:  FAIL, 33 lines, e.g.
  WithMainWorldEval (no fingerprint false): webGl:renderer is "ANGLE (AMD, Radeon HD 3200 ...", want "ANGLE (AMD, Radeon R9 200 Series ..."
  WithCanvasNoise (no fingerprint true): locale:language is "de", want "en" as without the option
with the fix:           ok
```

Putting each option's write back after `Promote`, one at a time, turns the test red again: 12 lines for `WithMainWorldEval`, 11 for `WithCanvasNoise`, 10 for `WithWebRTCLocalIP`. The conformance scenario `config_ua_main_world` (a UA-pinned config with `main_world_eval=True`) turns the gate red on the unfixed code:

```text
$ python -m ci.run_conformance    # in a Linux container, origin/main's goapi/launch.go
unlisted difference: config_ua_main_world: config:fonts
unlisted difference: config_ua_main_world: config:mediaDevices:microphoneGroups
unlisted difference: config_ua_main_world: config:mediaDevices:microphoneLabels
unlisted difference: config_ua_main_world: config:mediaDevices:micros
unlisted difference: config_ua_main_world: config:mediaDevices:speakerLabels
unlisted difference: config_ua_main_world: config:voices
89 of 112 scenarios compared, 6060 keys matched; 6 unlisted differences    # exit 1
$ python -m ci.run_conformance    # with the fix
89 of 112 scenarios compared, 6066 keys matched; 0 unlisted differences    # exit 0
```

**What misled the investigation.**

- `allowMainWorld` in the caller-key snapshot has no effect a test can see: coherence reads identity keys only, so the snapshot's extra key changes nothing there. The salt is the observable harm, and the move fixes both.
- The first version of the test compared plans built from separate temporary browser directories, so every plan differed in its `addons` paths and the test was red for a reason that had nothing to do with the bug. The plans now share one directory.
- On a `WithNoFingerprint` launch nothing is drawn, so the pinned salt moves no fonts or voices; only a geoip locale shows it. A test without geoip is green there on the unfixed code.

## #728: goapi drew over an empty value the caller set, where Python keeps it

**Resolved by:** #728. Refs #705 (whose empty-is-unset rule this is the exception to) and #596.

**Symptom.** `Config{Voices: []config.Voice{}}`, `Extra{"voices": []}` and `{"voices": []}` decoded from JSON all launched with a drawn voice list; Python's `config={'voices': []}` reaches the browser as an empty list. A caller's `timezone: ""` or `locale:language: ""` lost to the geoip draw, an empty `mediaDevices:microphoneLabels` list in a field did not stop the device draw, and `navigator.appVersion`, `cssMedia:*`, `screen:orientation`, the WebGL strings, lists and maps, `mediaCapabilities:canPlayType` and `webrtc:ipv4` were all drawn over; with a preset, so were the keys its merge fills (user agent, platform, `oscpu`, the GPU strings).

**Root cause.** Python reads these keys by presence: `_user_set_voices = is_domain_set(config, 'voices', 'voices:speechd')`, `config.setdefault('timezone', value)`, `own_locale = is_domain_set(config, 'navigator.language', 'headers.Accept-Language', 'locale:')`, and a merge that keeps a key already in the config. goapi read the named fields, which are `omitempty`, so an empty one cannot be told from an unset one:

```go
if osKey(targetOS) != "lin" && len(cfg.Voices) == 0 { /* draw */ }
if info.Timezone != "" && cfg.Timezone == "" { cfg.Timezone = info.Timezone }
```

A drawn field also wins over the same key in `Extra` when the config is marshalled, so a kept `Extra` value was overwritten. A JSON `""` or `[]` went into its field and was dropped by `omitempty`, so it never reached the browser at all.

**Fix.** An empty value now stays in `Config.Extra`, which `Config.Has` and `fingerprint.DomainSet` read as a key the caller set: `UnmarshalJSON` puts it there instead of in its field, and `Promote` records an empty list or map a field holds. Every draw that tested a field for emptiness where Python tests for the key now also asks `Has`, or `DomainSet` for a domain: `Generate`'s voices, `setAppVersion`, the `cssMedia:`, orientation and codec defaults, `claimDevice`'s WebGL keys, and `applyPreset`, and `applyGeo`'s timezone, locale and WebRTC address. `fonts: []` is still drawn, as in Python (`elif not _user_set_fonts or not config.get('fonts')`). Tried and dropped: a pointer field type (a public API change). A string field set to `""` in Go code stays indistinguishable from unset, so it is set through `Extra` or JSON; the README says so.

**Evidence.** Python was the oracle: every string, list and map key of `config.Config` set empty in a launch recorded from `launch_options()`, then planned by goapi. After the fix every key matches Python's, except `fonts` (drawn in both ports, with different fonts on a macOS host) and `cpu:arch` (Python raises). `TestPlanLaunchKeepsACallersEmptyValue` (`goapi/empty_values_test.go`) plans a launch through `Extra`, JSON and the named field, for voices (Windows and Linux), media devices, app version, the CSS media keys, orientation, codecs, the WebGL keys, a geoip timezone, locale and WebRTC address; a second test does the same over a preset. Breaking each gate in turn turned it red again, except the `webGl2:` keys: they are gated like `webGl:` but drawn only for a device with WebGL2, which no probe reached. The conformance scenarios `voices_config_empty`, `voices_config_empty_linux`, `config_media_devices_empty`, `config_empty_values`, `config_host_hiding_empty`, `config_webgl_pair_empty`, `config_webgl_vendor_empty`, `preset_empty_timezone`, `geoip_empty_timezone`, `geoip_empty_locale`, `geoip_empty_navigator_language`, `geoip_empty_webrtc` and `locale_empty_script` record Python's answer. Python sets `webgl.force-enabled` whenever it merges a WebGL identity, whatever the vendor reads, while goapi's `setWebGL` tested `webglVendor != ""`; with the vendor kept empty it left the pref unset, so `setWebGL` now takes whether the launch claims an identity (`TestPlanLaunchForcesWebGLOnForACallersEmptyVendor`, with WebGL blocked, or turned off by the caller's `webgl.disabled` pref, still leaving it unset). A `WithLocale` launch drops a caller's empty `locale:script` as Python's `handle_locales` pops it (`TestPlanLaunchLocaleOptionDropsACallersEmptyScript`).

```text
$ cd goapi && go test -run 'TestPlanLaunchKeepsACallersEmptyValue|TestPlanLaunchLocaleOptionDrops' .   # the fix's tests, origin/main's sources
--- FAIL: TestPlanLaunchKeepsACallersEmptyValue (0.95s)
    empty_values_test.go:77: voices via Extra: voices sent as "[{\"voiceUri\":\"urn:moz-tts:sapi:Microsoft David - ...", want the caller's []
    empty_values_test.go:81: locale via JSON: locale:script drawn as "Latn" over the caller's empty value
--- FAIL: TestPlanLaunchKeepsACallersEmptyValueOverAPreset (0.04s)
    empty_values_test.go:117: navigator.platform sent as "\"MacIntel\"", want the caller's empty value over the preset's
    empty_values_test.go:117: timezone sent as "\"Asia/Tokyo\"", want the caller's empty value over the preset's
--- FAIL: TestPlanLaunchLocaleOptionDropsACallersEmptyScript (0.03s)
    empty_values_test.go:139: locale:script "" sent as "" beside WithLocale("zh-CN"), want it dropped as Python's handle_locales pops it
FAIL	github.com/lang315/camoufox/goapi	1.496s     # 72 lines in all

$ go test -count=1 -v -run '...same...' .   # with the fix
--- PASS: TestPlanLaunchKeepsACallersEmptyValue (0.99s)
--- PASS: TestPlanLaunchKeepsACallersEmptyValueOverAPreset (0.04s)
--- PASS: TestPlanLaunchLocaleOptionDropsACallersEmptyScript (0.03s)
ok  	github.com/lang315/camoufox/goapi	1.452s
```

**What misled.** `Extra{"voices": []}` already counted in `DomainSet`, and the `mediaDevices:` case through `Extra` already passed, so the bug looked like one key. It was a class: every draw that tests a field for emptiness where Python tests for the key. Only the oracle over every key showed its size. The first `setWebGL` change gated on `WithBlockWebGL` alone and forced WebGL on over a caller's `webgl.disabled` pref, which the `webgl_disabled_pref` scenarios caught in the Linux conformance job: a macOS run of the conformance check differs from the goldens on about a thousand host lines, so compare its differences with `origin/main`'s per scenario, not by eye.

## #724: the screen clamp divided by a scale the browser does not render at

**Resolved by:** #724. Refs #706.

**Symptom.** On a Linux headful launch the claimed screen differed by one pixel between the launchers for a fractional page scale: at 5/3 on a 1920-wide bound Python and TypeScript claimed 1152 and goapi 1151; at 12/11 on 1920x1080, 1760x990 against 1759x989. TypeScript also wrote `layout.css.devPixelsPerPx` as `1.6666666666666667` where Python writes `1.66667`.

**Root cause.** The pref is written with `%g`, six significant digits, so the browser renders at 1.66667, and 1920 / 1.66667 is 1151.99. Python's clamp ran before the pref was set and fell back to the raw ratio:

```python
return pref if pref > 0 else float(config.get('window.devicePixelRatio') or 1)
```

so it divided by 5/3 and claimed 1152, which is 1920.004 device pixels. Only the window is checked against the monitor, so nothing refused it. TypeScript had the same fallback, and wrote the pref with `String(dpr)`. goapi already divided by the written value.

**Fix.** The clamp divides by the pref as written, in all three launchers: `_physical_scale` (Python) and `physicalScale` (TypeScript) read the ratio back through `_dpr_pref` / `dprPref` when the caller set no pref, and TypeScript writes the pref with Python's `%g` spelling. A caller's own pref was already the written value and is unchanged. goapi needed no change; vectors from pythonlib hold it and TypeScript to Python.

**Evidence.** Red on `origin/main`: the Python and TypeScript entry-point tests got `(1152, 648)` and `(1760, 990)` where `(1151, 647)` and `(1759, 989)` are expected. Green with the fix. Reverting the fallback in `_physical_scale` or `physicalScale` turns the entry-point tests red again; reverting TypeScript's pref write turns the vector replay red (`expected '1.6666666666666667' to be '1.66667'`).

**What misled the investigation.** A launch cannot reach this by itself: the ratios a drawn identity carries are display modes (1.25, 1.75, 2), whose `%g` spelling is exact, and a ratio no display offers is repaired to one. The tests reach 5/3 by putting it in the plausible set for the run. Only a repaired zoom or a caller's `screen` bound lands on a fractional scale, so the one-pixel difference is rare in practice.

## #612: the host answered what an identity should have, and goapi set prefs Firefox already answers

**Resolved by:** #612.

**Symptom.** A launch read the machine behind it where a page asks the identity: `matchMedia('(color-gamut: p3)')` and `(video-dynamic-range: high)` on a wide-gamut or HDR monitor, `screen.orientation` on a rotated one, `canPlayType('video/mp4; codecs="hvc1"')` and `decodingInfo` on a host whose decoders belong to another OS than the identity's (a Linux host claiming Windows answered `""` where Windows says `probably`), and `navigator.storage.estimate().quota` of a goapi launch on a tmpfs temp dir. goapi differed from Python on 19 keys (`ci/conformance-diffs.yml`, owner #612), and set ten prefs and two config keys the browser does not need.

**Root cause.** Python and TypeScript set none of `cssMedia:*`, `screen:orientation*` and `mediaCapabilities:*`, so `css-media-spoofing.patch`, `screen-orientation-spoofing.patch` and `media-codec-spoofing.patch` fell through to the host (`Gecko_MediaFeatures_ColorGamut` reads `dx->GetColorGamut()`, `ScreenOrientation::GetType` the real orientation, `GetMediaCanPlayType` returns `nullopt`, so the real decoder answers). goapi had no `dom.quotaManager.temporaryStorage.fixedLimit` (`utils.py` pins it to the disk a stock profile lives on). The other way round, goapi set prefs and keys that restate or duplicate the browser: `browser.sessionhistory.max_entries` (`camoufox.cfg:265` is 50), `max_total_viewers` (Firefox's `all.js` is -1), `network.http.http3.enable` under a proxy (`HttpBaseChannel::Http3Allowed()` in Firefox 159 already refuses a non-direct, non-HTTP/3 proxy), `network.http.http3.enabled` (no such pref), six `ui.font.*` (`nsLayoutUtils::ComputeSystemFont` answers a content document first, and goapi's Linux `Cantarell` disagreed with the patch's `Ubuntu`), `disableTheming` (removed in 156.0.1-beta.37) and a coin-flipped `cssMedia:prefersColorScheme` (`camoufox.cfg` leaves it to the host since a pinned scheme contradicted a dark desktop).

**Fix.** Python (`utils.set_host_hiding_keys`) and TypeScript (`setHostHidingKeys`) set `cssMedia:colorGamut` srgb, `cssMedia:dynamicRange` standard, `screen:orientation` from the final screen's shape with angle 0, and goapi's HEVC pair, the last only when the identity's OS is not the host's (`_host_os_key`, `hostOsKey`, `config.HostOS`). `mediaCapabilities:*` are registered in `properties.json` as `dict`. goapi (`quota.go`) pins the quota pref with Python's arithmetic and loses those ten prefs, `disableTheming` and the colour-scheme draw. Decided in `launchers-claim-a-standard-monitor`, `colour-scheme-follows-the-host`, `hevc-is-claimed-only-for-another-os` and `goapi-sets-no-pref-firefox-already-answers` (`ci/tribal-rules.yml`). `goapi/testdata/quota-limit-vectors.json` holds pythonlib's `quota_limit_kb` for 15 disk sizes, the int32 edges among them.

**Evidence.** Each port's test on the unfixed code, then with the fix:

```text
$ pytest python/tests/test_host_hiding_config_keys.py      # before
12 failed, 6 passed    # KeyError: 'mediaCapabilities:canPlayType', no cssMedia:colorGamut
$ vitest run tests/host-hiding-keys.test.ts                # before
Tests  12 failed | 6 passed (18)
$ go test -run 'TestHEVCIsClaimedOnlyForAnotherOS|TestPlanLeavesTheThemeToTheHost|TestPlanSetsNoPrefFirefoxAlreadyAnswers' .   # before
windows identity on a windows host: claims HEVC true, want false
the plan sets "cssMedia:prefersColorScheme"
plain launch sets browser.sessionhistory.max_entries = 50
proxied launch sets network.http.http3.enable = false
proxied launch sets ui.font.caption = Segoe UI
$ go vet .   # the quota test before quota.go
undefined: SetStockProfileDiskKB, undefined: quotaLimitKB

$ pytest python/tests/test_host_hiding_config_keys.py      # fix
18 passed
$ vitest run tests/host-hiding-keys.test.ts
Tests  18 passed (18)
$ go test -run 'TestHEVC|TestPlan|TestQuota|TestTheStockProfile' .
ok
```

Dropping the host condition turns Python 3 tests red, TypeScript 3 and `TestHEVCIsClaimedOnlyForAnotherOS` red; dropping the angle turns Python's red; dropping the quota line turns `TestPlanPinsTheStorageQuotaToTheHostsDisk` red (`fixedLimit = <nil>`). With the keys in both, all 19 entries left `ci/conformance-diffs.yml`: the gate's comparison, run here against goldens recorded on macOS, differs on none of the 19 keys, and a control that must differ shows the golden and the plan both carry them.

**What misled the investigation.** The brief and the first note called the dynamic-range media query unhooked, a gap. Firefox 159's `Gecko_MediaFeatures_DynamicRange` returns `standard` unconditionally (bug 1759772), so only `video-dynamic-range` reads the monitor, and the patch hooks that. And `network.http.http3.enabled` looked like a second spelling of the real pref; it is in no `StaticPrefList.yaml`, so goapi had been setting a pref nothing reads.

## #723: concurrent `Browser.Close` calls raced on `exec.Cmd.Wait`

**Resolved by:** #723. Refs #588 (found in the review of #718).

**Symptom.** Two goroutines calling `Close` on one goapi `Browser` made `go test -race` report a data race, and the second call's result was undefined.

**Root cause.** Every `Close` started its own goroutine around the process wait, so two calls ran `exec.Cmd.Wait` at once and wrote the command's state together:

```go
go func() { done <- b.proc.Wait() }()
```

The managed display's `kill()` already acted once through a `sync.Once`; the process teardown beside it did not.

**Fix.** The whole teardown (graceful `Browser.close`, connection close, process signal, wait and kill, profile directory removal, display kill) moved into `Browser.teardown`, run through a `sync.Once` on the `Browser`. Every `Close` waits for that one teardown, and the display is still killed after the browser is gone. `Close` returns nil on every path, as before.

**Evidence.** `TestBrowserCloseConcurrentCallsTearDownOnce` (`goapi/close_test.go`) calls `Close` twice at once on a `Browser` around a fake `browserProc` that keeps state in `Wait`, as `exec.Cmd` does, so no real browser is needed. Before the fix `go test -race` printed `WARNING: DATA RACE` and `the process was waited on 2 times, want 1`; after it the test passes. Replacing `b.closeOnce.Do(b.teardown)` with `b.teardown()` turns it red again.

**What misled.** Nothing in `Close` looked unsafe from one caller: the race needs two, and the existing tests all call it once, so only `-race` with concurrent callers shows it.

## #722: an early Xvfb exit raised AttributeError, and a timed-out start stranded its socket

**Resolved by:** #722. Refs #588 and #718 (goapi's port found both).

**Symptom.** With `headless="virtual"`, an Xvfb that exited before reporting a display made `VirtualDisplay.get()` raise `AttributeError: 'NoneType' object has no attribute 'poll'` instead of `CannotExecuteXvfb`. A start that hit the 30 s timeout could leave `/tmp/.X11-unix/X<n>` behind, which pushes every later `-displayfd` number up.

**Root cause.** Python's EOF branch read the exit code after `kill()`, which sets `self.proc = None`:

```python
if not chunk:
    self.kill()
    raise self._error(f"... exit={self.proc.poll()})")
```

On the timeout path both ports' `kill()` sent SIGKILL while the display number was still unknown. Xvfb cannot remove its socket after SIGKILL, and the launcher cannot name `<n>` to remove it, so it was left. The TypeScript port already read the exit code first.

**Fix.** Python reads the exit code before `kill()`. In both ports `kill()` sends SIGTERM first while the number is unknown, so Xvfb removes its own files: Python waits up to 5 s then SIGKILLs, TypeScript's `kill()` is synchronous, so it arms an unref'd 5 s SIGKILL timer that an exit clears. This is goapi's ordering (#718).

**Evidence.** `python/tests/test_virtdisplay_fake_xvfb.py` and the "an Xvfb that does not report a display" tests in `typescript/tests/virtdisplay.test.ts` run a fake `Xvfb` and a pass-through `setpriv` from a temp dir, so they need no Xvfb and never touch `/tmp/.X11-unix`. The fake creates its socket, never reports a display, and removes the socket on SIGTERM. Red before the fix: Python `AttributeError` and `SIGKILL stranded the socket`; TypeScript timed-out test red. Green after. Breaking either fix's key line turns its test red again. The TypeScript early-exit test is green before the fix too (that port was not affected); it guards the behaviour.

**What misled.** The early-exit bug hides behind a green launcher test suite: every virtdisplay test either used a real Xvfb or a mock `VirtualDisplay`, so `get()`'s failure branches never ran. In TypeScript the early-exit message reads `exit=null`, because the pipe's end can arrive before the child's exit event; that is unchanged here.

## #721: the TypeScript launch tests left a temp directory behind on every run

**Resolved by:** #721. Refs #269 (the cache-escape check this sits beside).

**Symptom.** On one development machine `$TMPDIR` held 1341 `camoufox-launch-test-*` directories and 61.6 GB after a week of `vitest run`. Each held an isolated camoufox cache and a `home/`.

**Root cause.** `typescript/tests/launch-host.ts` makes its scratch directory when the module loads and nothing ever removed it:

```ts
export const SCRATCH = fs.mkdtempSync(path.join(os.tmpdir(), "camoufox-launch-test-"));
```

Every test file that imports the module makes one, so each full run leaked one per importing file. The suite's other scratch directories had a teardown (`tests/isolate-cache.ts` and `tests/cache-home.ts` remove theirs in `afterAll` and `afterEach`); this one was written without one, and the cache-escape check from #269 asks whether a path escapes the temp root, not whether anything is left in it.

**Fix.** `launch-host.ts` registers `afterAll(() => fs.rmSync(SCRATCH, { recursive: true, force: true }))` next to the `mkdtempSync` that makes it. `force` ignores only a directory that is already gone; any other failure throws, and vitest fails the file when an `afterAll` hook throws (its runner marks the suite failed and still runs the remaining hooks). `ci/run_typescript.py` now runs vitest with a temp dir of its own (`TMPDIR`, `TMP`, `TEMP`) and records the test "the suite leaves no camoufox-launch-test-* behind": the directory is empty when the run starts, so any matching entry in it afterwards is a leak from a test file. The private directory is what makes that safe on a machine where other processes also write to the shared temp dir.

Not done: deleting the directories already on a machine. They may belong to a run in progress.

**Evidence.** The gate, `python -m ci.run_typescript`, with the check and the old `launch-host.ts`, then with the fix:

```text
# before the fix
[typescript] left behind in the temp dir: camoufox-launch-test-...   (10 directories)
the suite leaves no camoufox-launch-test-* behind: fail

# after the fix
the suite leaves no camoufox-launch-test-* behind: pass
```

A mutation check: making the removal throw (it removed `SCRATCH/nope`) turned `tests/quietly.test.ts` red with `ENOENT`, so a failed removal does fail the suite. `ci/tests/test_ci.py` has two tests of the check, one that leaves a directory and one that does not.

**What misled.** The issue counts 13 importing test files, the tree now has 16, and the unfixed run left 10 directories, not 16: six of the files (`apple-silicon-cores-warning`, `canvas-seed`, `context-core-count`, `host-rendering`, `launch`, `socks5-auth`) already removed `SCRATCH` in an `afterAll` of their own, and the other ten did not. Those six copies are gone now that the module removes it, so a new test file that imports `launch-host.ts` cannot forget it. A count of importing files is not a count of leaks, so the check asserts that nothing is left, not a number.

## #690: `webgl.disabled` in the caller's prefs did not turn WebGL off in Python and TypeScript

**Resolved by:** #690. **Related:** `host_identity` already read the pref for contexts, truthily (`bool(prefs.get('webgl.disabled'))`), so a pref of `'true'` left the launch drawing a GPU while its contexts treated WebGL as off; goapi read it for the launch plan, bool only.

**Symptom.** `firefox_user_prefs={'webgl.disabled': True}` still probed the host GPU, drew a device (`webGl:*` and `webGl2:*` keys, `webgl.enable-webgl2`, `webgl.force-enabled`), and failed with `No recorded WebGL data` for a GPU name fpgen never recorded. `block_webgl=True` did none of that, and goapi did none of that for the pref.

**Root cause.** The launch plan read the option only:

```python
cover_canvas, host = plan_rendering(..., bool(block_webgl), lambda: host_gpu(...))
...
if block_webgl:
    firefox_user_prefs['webgl.disabled'] = True
```

**Fix.** `webgl_off = bool(block_webgl) or firefox_user_prefs.get('webgl.disabled') is True` (`webglOff` in `utils.ts`) is computed once and read at both sites, and `host_identity` asks the same predicate (`webgl_pref_off`, `webglPrefOff`). Only a real `True` counts, as in goapi (`.(bool)`): the string `'true'` does not. The `block_webgl` LeakWarning stays on the option. goapi is unchanged.

**Alternative tried.** A truthy read, `bool(prefs.get('webgl.disabled'))`, which is what `host_identity` already did. Rejected: goapi reads only a real bool (`.(bool)`), so a truthy read would make the same `firefox_user_prefs` mean WebGL off in Python and TypeScript and on in goapi, and `'true'` left a launch drawing a GPU while its contexts treated WebGL as off. The review caught the mismatch; the tests `test_only_a_real_true_turns_webgl_off` and its TypeScript twin fail on the truthy read.

**Evidence.** The Python and TypeScript tests, with the launcher sources as they were before this change (my `utils.py` and `utils.ts` diff reversed) and then with the fix:

```text
$ pytest python/tests/test_host_rendering.py -k "WebglOffByPref or HostIdentity"     # before
FAILED ...TestWebglOffByPref::test_the_pref_probes_and_draws_nothing - assert [('/nonexistent/camoufox', False)] == []
FAILED ...TestWebglOffByPref::test_the_pref_matches_block_webgl - assert ['webGl2:para...Formats', ...] == []
FAILED ...TestWebglOffByPref::test_the_pref_does_not_refuse_a_gpu_fpgen_never_recorded - ValueError: No recorded WebGL data for vendor 'AMD' and renderer 'Radeon Unrecorded, or similar' from Firefox on Linux.
FAILED ...TestWebglOffByPref::test_the_pref_leaves_webgl_config_unused_as_block_webgl_does - assert ['webGl2:para...Formats', ...] == []
FAILED ...TestHostIdentity::test_only_a_real_true_turns_webgl_off - assert ('lin', None) == ('lin', ('AMD'...
5 failed, 8 passed, 33 deselected
pytest exit 1
$ vitest run tests/host-rendering.test.ts                                              # before
 × the pref probes and draws nothing
 × the pref matches block_webgl
 × the pref does not refuse a GPU fpgen never recorded
 × the pref leaves webgl_config unused as block_webgl does
 × only a real true turns WebGL off
 Tests  5 failed | 41 passed (46)
vitest exit 1

$ pytest python/tests/test_host_rendering.py -k "WebglOffByPref or HostIdentity"     # with the fix
13 passed, 33 deselected
pytest exit 0
$ vitest run tests/host-rendering.test.ts                                              # with the fix
 Tests  46 passed (46)
vitest exit 0
```

`test_only_a_real_true_counts` (the string `'true'` as a launch pref) passes both ways: it is the control. A mutation check: with the pref dropped from `webgl_off`, the `webgl_config` test fails on `webGl2:*` keys. The launch goldens `webgl_disabled_pref`, `webgl_disabled_pref_string` and `webgl_disabled_pref_webgl_config` put the same inputs through the `conformance` gate: against pythonlib before the change, goapi's plan for the first differed on `config:webGl:*`, `config:webGl2:*`, `pref:webgl.enable-webgl2` and `pref:webgl.force-enabled`, and with the fix none of the three differs on a WebGL key.

**What misled the investigation.** Run on a Mac, the conformance comparison lists dozens of differences unrelated to WebGL (fonts, `cssMedia`, `ui.font.*`), because the goldens are recorded for Linux. Only the WebGL keys carry the pref's evidence; the string scenario, which differs on the same unrelated keys and none of the WebGL ones, is the control.

## #684: `fonts=` replaced the identity's font list instead of adding to it

**Resolved by:** #684. **Related:** #617 (`WithFonts`).

**Symptom.** `launch_options(fonts=["My Font"])` claimed `["My Font"]` and nothing else, a font list no real device reports, while the README, the docstrings and the TypeScript types all said the families are added to the OS's own.

**Root cause.** daijro/camoufox#519 replaced the `else` branch of `custom_fonts_only`, which called `update_fonts` (a merge of the OS's list into the caller's), with the seeded font draw. The draw was gated on the caller not having set fonts, and `fonts=` counted as having set them:

```python
_user_set_fonts = bool(fonts) or is_domain_set(config, 'fonts')
...
if fonts:
    config['fonts'] = fonts
...
elif not _user_set_fonts or not config.get('fonts'):
    config['fonts'] = _generate_random_font_subset(...)
```

TypeScript (`userSetFonts`) and goapi (`WithFonts` assigned over `cfg.Fonts` after the draw) copied that. The docs were never updated.

**Fix.** `fonts=` no longer skips the draw. After the draw, the caller's families are appended to the identity's list without repeats, in the caller's order (an exact-string match: `Arial` and `arial` are two families, as in all three ports):

```python
if fonts:
    config['fonts'] = fonts if custom_fonts_only else list(
        dict.fromkeys([*(config.get('fonts') or []), *fonts]))
```

All three launchers change together. Drawn lists are not sorted (one OS-version base, then the essentials, the addition units and the marker fonts), so the merge appends rather than sorting as the old `update_fonts` merge did. `custom_fonts_only=True` claims `fonts` alone, as before. A `config` that sets `fonts` itself is a manual identity key: it still skips the draw, and `fonts=` now adds to it where it used to replace it (the same rule as for the drawn list). With goapi's `WithNoFingerprint()` no draw runs, so the list is `Config.Fonts` plus `WithFonts`.

**Every launch that passes `fonts` now claims more fonts than before:** the drawn list plus the caller's. A Linux identity's drawn list holds 276 to 316 families (mean 286.8 over seeds 0 to 199, `_generate_random_font_subset('linux', seed=s)`). Callers who relied on the replacement pass `custom_fonts_only=True`, or `config={'fonts': [...]}` for a launch that must claim exactly their list without the leak warning `custom_fonts_only` prints; the e2e journey, two patch guards (`legacy-family-names-first-measure.py`, `system-font-alias-stall.py`) and one probe (`other_names_stall.py`) that claim an exact list now do the latter. The other callers pass a launch list that contains their contexts' lists, which the drawn list does not break.

**Windows 11 draws.** `fonts=` used to replace the list, which dropped the Windows 11 marker fonts and so gave classic scrollbars (`ui.useOverlayScrollbars` 0). The drawn list keeps them now, which gives overlay scrollbars for a draw that holds them. A caller font that is itself a marker flips a Windows 10 draw to Windows 11 scrollbars.

**Alternative tried.** None: the first design was the one shipped. The sorted merge `update_fonts` uses (`np.unique`) was not used, because it would reorder a drawn list that is not sorted.

**Evidence.** The font tests of each port, with the merge line replaced by the old plain assignment (`config['fonts'] = fonts`, `config.fonts = fonts`, `cfg.Fonts = lc.fonts`), and then as shipped:

```
python     fix reverted (old replace)  exit=1  5 failed, 2 passed in 0.12s
typescript fix reverted (old replace)  exit=1  Tests  3 failed | 2 passed | 190 skipped (195)
goapi      fix reverted (old replace)  exit=1  --- FAIL: TestPlanLaunchFonts, TestPlanLaunchFontsWithoutAFingerprint
python     with the fix                exit=0  7 passed in 0.06s
typescript with the fix                exit=0  Tests  5 passed | 190 skipped (195)
goapi      with the fix                exit=0  ok  github.com/lang315/camoufox/goapi
```

(`pytest python/tests/test_fonts_option.py`; `vitest run tests/launch.test.ts -t "fonts adds"`; `go test -run 'TestPlanLaunchFonts|TestPlanLaunchCustomFontsOnly'`.) The conformance scenarios `fonts_custom`, `fonts_config_custom` and `fonts_duplicates` (`fonts=['Arial', 'My Font', 'My Font', 'arial']`) agree across the three ports on `config:fonts`.

**What misled.** `fonts_custom` and `fonts_custom_only` had passed the conformance gate all along: with `fonts=` replacing the list in all three ports, they agreed on a behaviour the docs contradict. A gate that compares ports cannot see a bug they share.

## #628: the geoip locale was an unseeded draw

**Resolved by:** #628.

**Symptom.** One saved identity behind one Swiss exit IP claimed `de`, `gsw`, `en`, `fr`, `it` or `lmo` on successive launches, so a site that kept its cookies saw the language of the same machine change. goapi differed from Python on the same input (`config:locale:language`, `pref:intl.locale.requested` and `config:locale:script` in `ci/conformance-diffs.yml`).

**Root cause.** `StatisticalLocaleSelector.from_region` and `from_language` (`python/src/camoufox/locales.py`) drew with `np.random.choice(items, p=probabilities)`, numpy's global generator, while the identity's fonts, voices, GPU and media devices draw from `Random(identity_seed(config, salt))`. The TypeScript port drew with `Math.random()` and goapi with the launch's `rand.Rand`, so the three launchers could not agree even given a seed.

**Fix.** The draw is `Random(seed).choices(items, weights)[0]`, one generator per draw, in all three launchers. `launch_options` passes `locale_seed(config, _identity_salt)` (`identity_seed ^ 0x10CA1E`, `LocaleSeed` in goapi, `localeSeed` in TypeScript) to `get_geolocation` and `handle_locales`. `identity_seed` hashes the UA, platform, screen, core count and salt, and none of the locale keys, so the seed does not depend on the locale it draws, and the locale moves no other draw. The constant sets the stream apart: the other draws seed from `identity_seed` itself, and sharing it would give the locale the first uniform they draw. A fresh identity has a fresh salt, so it still draws by the territory's population share. goapi's `TerritoryLocale` and `HandleLocales` take a seed in place of a uniform. A `WithNoFingerprint` launch whose config names a user agent takes its salt from that config before the launch writes into it, as `utils.py` does: hashed after the canvas seed, the salt moved on every launch and so did the language (`TestPlanLaunchNoFingerprintLocaleBelongsToTheCallersConfig`, red first: 5 languages in 40 launches). A context's locale (`NewContext` behind a proxy) stays an unseeded draw: `generate_context_fingerprint` and `from_preset` give every Python context a fresh salt, so a context is never a pinned identity, and it is placed at the exit before its identity is drawn. goapi's context locale takes a random seed too.

**Behaviour change.** A saved identity may claim another language once after the upgrade, then keeps it.

**Evidence.** Each port's test against `origin/main`, then with the fix:

```text
$ pytest python/tests/test_geoip_locale_seed.py       # origin/main
3 failed, 2 passed
    assert 6 == 1    # {'de', 'en', 'fr', 'gsw', 'it', 'lmo'} behind CH over 40 launches
$ go test -run TestPlanLaunchGeoIPLocaleBelongsToThePinnedIdentity .   # origin/main
    one identity behind one country claimed 5 languages: map[de:true en:true fr:true gsw:true rm:true]
$ vitest run tests/launch.test.ts -t "claims one language"             # origin/main
AssertionError: expected 4 to be 1

$ pytest python/tests/test_geoip_locale_seed.py       # fix
5 passed
$ go test -run TestPlanLaunchGeoIPLocaleBelongsToThePinnedIdentity .
ok
$ vitest run tests/launch.test.ts -t "claims one language"
Tests  1 passed
```

Breaking the seed at the geoip call or at the `locale=` call turns the Python test red, and so does seeding goapi's plan from the launch's generator again. `goapi/testdata/locale-vectors.json` holds pythonlib's answer for each input and seed, and `locale-seed-vectors.json` the seed it takes from an identity's presented values and salt (48 cases, one salt past 2**63, one browser version apart); goapi and TypeScript replay both, so all three derive and draw the same locale. For a pinned Windows identity with `locale="de-CH"`, all 41 keys of the launch (fonts, voices, GPU, media devices) are identical on `origin/main` and on the fix; with `locale="CH"` only `locale:language` differs.

**What misled the investigation.** The launch goldens pinned numpy's `choice` to a fixed uniform draw (`ci/golden/launch_golden.py`), so no scenario ever saw the locale vary, and the difference sat in `ci/conformance-diffs.yml` as an open item. Repeating a launch of a pinned identity is the only way to see it, which is why the new tests pin the identity with a fingerprint: a fresh one has a fresh salt, and so a fresh locale, by design.

## #705: goapi dropped or misread a `Config.Extra` key that has a named field

**Resolved by:** #705. **Related:** #614 put such values in `Extra` when a config is decoded; #701 made the core count and the pin read `Extra`; #728 files the empty-value case.

**Symptom.** `Config{Extra: {"navigator.hardwareConcurrency": 2}}` reported another count, and `cpu:arch` with `cpu:manufacturer` in `Extra` left `general.cpu_identity` unset. Python keeps both.

**Root cause.** `Config.Marshal` lets a named field win over the same key in `Extra`, so a drawn field replaced the caller's value, and code that reads fields never saw it:

```go
// pkg/fingerprint/cpu.go
if cfg.CPUArch == "x86" || cfg.CPUArch == "" {
    return int(launcher.CPUIdentityPref["x86/"+cfg.CPUManufacturer])
}
```

**Fix.** `planLaunch` calls `Config.Promote(schema)` after the type check: each such key moves into its field, through the decoding `UnmarshalJSON` uses. The same key set as a field and in `Extra` fails the launch, naming both. An empty `Extra` value (`""`, `[]`) is as unset as an empty field, so it is no second setting (#728). A value the field does not hold (`"fonts": [1]`, a bool for a number, `1<<32` for a `uint32`) fails with `ErrInvalidPropertyType`, naming the key and the field's type; the schema accepts these. A key `properties.json` marks removed is not moved and not checked. Teaching each reader to look in `Extra` was not done: every new reader would have to remember it. The decision is `goapi-extra-key-with-a-field-is-moved-into-it` in `ci/tribal-rules.yml`.

The options that write config keys (`WithMainWorldEval`, `WithCanvasNoise`, `WithWebRTCLocalIP`) used to write fields of the caller's `Config` through the pointer `WithConfig` stores, so a launch changed its argument and `WithMainWorldEval` before `WithConfig` was lost. They record their values on the launch, and `planLaunch` writes them into its own copy after `Promote`.

**Behaviour change.** `WithMainWorldEval(true)` now follows Python's `set_into(config, 'allowMainWorld', True)` (`utils.py`): an `allowMainWorld` the caller's `Config` sets, as a field or in `Extra`, is kept, where the option used to overwrite the field. `WithMainWorldEval(false)` sets nothing, as in Python. `WithCanvasNoise` and `WithWebRTCLocalIP` have no Python option and still win over the caller's keys. A launch whose `Config` held `{"screen.width": true}` now fails instead of passing the value on.

**Evidence.** `goapi/extra_keys_test.go` fails on `c86bb509` and passes with the fix: a value the field cannot hold raised no error, `Timezone` with an empty `Extra["timezone"]` was refused as set both ways, and the caller's `Config` was written to by the options. On `2a773d03`, before the first fix, the count read 0 where `Extra` said 2, there was no `general.cpu_identity`, and no error for a key set both ways. Removing the `Promote` call, or the caller's-key check of `allowMainWorld`, turns the tests red again.

**What misled the investigation.**

- The first both-set check read the config after the options had written into it, so a key in `Extra` beside `WithMainWorldEval` looked like a caller setting both. The first repair deleted the key from the caller's `Extra` in each option, which wrote the caller's map; the options now never touch it.
- `UnmarshalJSON` never fails a value the field cannot hold; it keeps it in `Extra`, and the schema check accepts a bool for a number and any array. "Fails as the decoder fails it" is therefore a new check in `Promote`.

## #699, #700, #706: a headful launch claimed a screen no desktop has

**Resolved by:** #699, #700, #706.

**Symptom.** A headful launch on a 1080x1920 monitor claimed 1080x1080 or 1080x1440, or, for a drawn identity, a screen cut to the monitor's width such as 1080x768 or 1080x982. On a Linux host, an identity with a `devicePixelRatio` of 2 claimed 960x540 on a 1920x1080 monitor. With a caller's `layout.css.devPixelsPerPx`, pythonlib and the TypeScript port claimed a screen larger than the monitor holds at that scale, and failed the launch when the drawn window did not fit it.

**Root cause.** `clamp_screen_to_display` (`fingerprints.py`, and its ports) capped each axis by itself, after `repair_screen_orientation` had run, so nothing repaired what it left. The same clamp was all that bounded a drawn window to the monitor. pythonlib and TypeScript passed it `_physical_scale(config)` without the caller's prefs; the window fit check read them.

**Fix.** A measured portrait or square monitor bounds neither the draw nor the screen. On a landscape one the clamp leaves the screen alone when the result would not be landscape and at least 1024 wide (`claimed-screen-keeps-a-desktop-size` in `ci/tribal-rules.yml`). The window is now bounded by the monitor itself (size, and the position `CamoufoxWindow.sys.mjs` moves it to), not only through the screen. The screen clamp measures the monitor at the caller's scale. A caller's `screen` bound shrinks the screen to any shape, as before, now at the caller's scale in all three. goapi's window bound also takes pythonlib's step-down of a pixel where the float product passes the monitor (`int(1430 / 1.1) * 1.1`): it refused a filled window at pref `1.1` on a 1430-wide monitor, which #671 left open.

**Failed first.** Keeping the screen only where the cut result was portrait or narrow left a 1366x768 screen on a 1080x1920 monitor at 1080x768: the cut result is landscape.

**Tried before.** #671 passed the pref to pythonlib's screen clamp and took it out again, because it changed `screen.*` for drawn identities. #706 decided that change, and the shape rule keeps it from halving a screen.

**Behaviour change.** On a portrait or square monitor preset and `fingerprint=` launches keep their screen (1366x768 on 1080x1920, not 1080x768), and a drawn launch draws as if there were no monitor. A launch whose screen is now kept, or measured at the caller's scale, has another screen than before, and so other fonts, media devices and GPU draws (`identity_seed` reads the screen). Seeded headful launches of pythonlib and goapi against 4dbc9207, 5040 each: on a landscape monitor they differ only in a kept screen or a caller's page scale. On a portrait monitor the draw is no longer bounded, so a seed draws another identity. pythonlib has no launch that raises and did not before; goapi has 2, seeds that now draw an identity the limit below catches. Over 100 seeds per cell on portrait monitors, raising launches fell from 119 to 58 of 3000 in goapi and from 2759 to 90 in pythonlib.

**Evidence.** The three new test files against `4dbc9207`, then with the fix:

```text
$ pytest python/tests/test_claimed_screen.py          # 4dbc9207
23 failed, 4 passed
    assert (1080, 1080) == (1920, 1080)               # portrait monitor
    assert (960, 540) == (1920, 1080)                 # ratio 2
$ go test -run TestClaimedScreen .                    # 4dbc9207, in goapi/
    screen [960 540], want [1920 1080]
    windows seed 0: screen [1080 1080] and [960 768] on portrait monitors, [2560 1080] with none
FAIL
$ npx vitest run tests/claimed-screen.test.ts         # 4dbc9207, in typescript/
Tests  23 failed | 4 passed (27)

$ pytest python/tests/test_claimed_screen.py          # fix
27 passed
$ go test -run TestClaimedScreen .
ok      github.com/lang315/camoufox/goapi
$ npx vitest run tests/claimed-screen.test.ts
Tests  27 passed (27)
```

**What misled the investigation.** Only a Linux host divides the monitor by a drawn ratio, so two older fits-on-display tests passed on macOS and failed in CI. And seeding `random` does not seed the identity salt, drawn from `secrets`: a first comparison showed fonts and GPUs differing where nothing had changed.

**Not covered.** A fullscreen page measures the monitor, which differs from a kept screen. A caller's `layout.css.devPixelsPerPx` that is no display mode of the claimed OS could still fail a headful launch of an identity drawn at a browser zoom, as before: the coherence repair rescales the geometry after it was fitted, and can also leave the window's position partly off the monitor (#725, since fixed, see above).

## #588: goapi's cancelled `Launch` could return the dead browser's pipe error

**Resolved by:** #588.

**Symptom.** `Launch` with a context cancelled part way through could return an
error for which `errors.Is(err, context.Canceled)` was false. First seen as one
failure in a Linux `-race -count=20` run: `write |1: broken pipe`.

**Root cause.** A cancel does two things at once. It kills the browser, which
breaks its pipe:

```go
cmd := exec.CommandContext(ctx, lc.executablePath, args...)
```

and it ends the context each protocol call waits on. `juggler.Connection.Call`
returns the write error if the pipe is already dead, and otherwise selects
between `<-ctx.Done()` and `<-c.closed`, which Go picks at random when both are
ready. `Launch` returned whichever error the step saw.

**Fix.** At the public entry, not at each call:

```go
if err != nil && ctx.Err() != nil && !errors.Is(err, ctx.Err()) {
	err = fmt.Errorf("camoufox: launch stopped by its context: %w (%w)", ctx.Err(), err)
}
```

Both errors stay reachable through `errors.Is`. Dropping the test's
`context.Canceled` assertion was tried first and hid the bug.

**Evidence.** `TestLaunchManagedDisplayStopsXvfbWhenTheLaunchFails/cancelled_in_the_plan`
cancels from inside the plan, whose error knows nothing of the context. Without
the wrap it fails 5 of 5; with it, `-count=50` is green on macOS and Linux.

**What misled.** The `cancelled ctx` case stayed green without the wrap in 100
plain and 100 `-race` runs on Linux: the race between the kill and the call is
too rare to prove a fix with.

## #717, #711: a context claimed cores its browser does not have, and a small host was silent

**Resolved by:** #717, #711. **Related:** #707 named both as not covered.

**Symptom.**

- Contexts of one browser claimed different `navigator.hardwareConcurrency` values, whatever the launch claimed and the host had: 38 macOS contexts of 300 claimed 2 or 6, Windows ones from 2 to 32 (#717).
- A launch of an Apple Silicon Mac on a host under 8 cores claimed 8 and said nothing (#711).

**Root cause.** `generate_context_fingerprint` (and its TypeScript and goapi twins) drew each context's count and never saw the launch's. `NewContext` passed it nothing of the launch's count:

```python
# sync_api.py, and async_api.py alike
fp = generate_context_fingerprint(
    preset=preset, os=os, ff_version=ff_version, webrtc_ip=webrtc_ip, webgl_config=webgl_config,
    canvas_seed=context_canvas_seed(browser),
    launch_window=getattr(browser, '_camoufox_launch_window', None),
    cpu_arch=launch_cpu_arch(browser),
)
```

The init script then read the count from the source's `navigator` block before the config, so a preset's raw count won, and a `navigator.hardwareConcurrency` in `config_overrides` never reached the page:

```python
# fingerprints.py, generate_context_fingerprint
'hardwareConcurrency': nav.get('hardwareConcurrency') or config.get('navigator.hardwareConcurrency'),
```

**Fix.** `NewBrowser` records the launch's final count on the browser, and `NewContext` fits it to the context's machine (`fit_core_count`, `fitCoreCount`, `FitCoreCount`): the count itself, or the next lower one the machine has, or its lowest. A drawn context is fitted before the GPU draw, so the GPU is one that stands beside the count, and again once the GPU is final. The count the page gets is the config's. For #711 the launch warns; no draw changes. The decision is `context-claims-the-launch-core-count` in `ci/tribal-rules.yml`.

**Behaviour change.** An existing seeded context can claim another count, and a drawn one can draw another GPU with it. Its fonts, voices and seeds are drawn before the count is set and do not move.

**Evidence.** `test_context_core_count.py` and `test_apple_silicon_cores_warning.py` (`python/tests`), their TypeScript twins, `goapi/context_core_count_test.go` and `apple_silicon_cores_warning_test.go` fail on `4dbc9207`. `goapi/testdata/fit-core-count-vectors.json` holds the three fits together. Seeded contexts on `4dbc9207` and after (9720 each in pythonlib and goapi: launch counts 4 to 32, every `os`, x86 and ARM, drawn and preset) differ only in the count and the GPU, and none newly fails.

**What misled the investigation.**

- The first fit stepped 22 down to 21, a count no machine ships. Only the tables' counts are candidates now.
- An AMD integrated GPU cannot sit beside a count only Intel ships, which the first tests did not cover.
- The first goapi comparison differed between two runs of `main` itself: the canvas seed was not seeded.

## #707, #710: a drawn identity claimed a core count its machine does not have

**Resolved by:** #707, #710. **Related:** #697 left both open; #463 added the Intel Mac tables.

**Symptom.** Three, all on `cfd1aa43`:

- On a host with 18 or 22 logical CPUs, an Apple Silicon Mac claimed 20 or 24, more than the browser has to run on.
- A pinned launch on a 22-core host capped a Mac's draw to 22: an x86 Mac failed with `No recorded mac GPU fits a 1536x960 screen`, and an Apple Silicon Mac claimed 24.
- `os='linux'`, `cpu={'arch': 'arm'}` came out x86 and Intel on a count of 10, 14, 18, 22 or 28.

**Root cause.**

- The `apple-silicon-cores` repair (`coherence.py`, and its ports) snapped a count Apple does not ship up to the next one it does.
- `fix_hardware_concurrency` capped a pinned draw into `plausibleCoreCounts`, which holds 22. No Mac, Intel or Apple Silicon, reports 22.
- `hardware_cpu` took the Intel vendor, and so x86, from the count alone when the GPU named no CPU (llvmpipe). `set_cpu_default` wrote `intel` beside `arm`, and the `cpu-matches-hardware` repair then wrote x86 over the caller's `arm`.

**Fix.** The repair snaps down, so a launch that can pin runs the browser on the claimed count; below 8 there is no lower Apple count and it stays 8. A pinned Mac's cap takes only a count some Mac reports (`cores_fit_os`, from the existing tables). A count no longer names a vendor for a claimed ARM CPU. No draw is added or moved. The decision is `core-count-takes-the-lower-count` in `ci/tribal-rules.yml`.

**Behaviour change for a caller-set count.** With `os='linux'` and a count only Intel has set in `config`, an ARM CPU stays ARM too: `cpu={'arch': 'arm'}` came out x86 and Intel, and `config={'cpu:arch': 'arm'}` claimed an Intel ARM CPU with a `LEAK: config sets cpu:arch` warning, which is gone. The count stays the caller's, and an x86 CPU is judged as before.

**Evidence.** `python/tests/test_core_count_of_the_machine.py`, `typescript/tests/core-count-of-the-machine.test.ts` and `goapi/core_count_machine_test.go` fail on the old code. Planned launches seeded alike on `f3586336` and after, in pythonlib and goapi, give the same `window.outer*` in every one and:

- Hosts of 4 to 32 cores, pinned and not, every `os`, with no `cpu`, x86 and ARM (5760 pythonlib and 8640 goapi launches): only Mac counts on 18 and 22 cores, ARM Linux identities on a count only Intel has, and one failing pythonlib launch that now works differ.
- Pinned on 22 and 23 cores (12000 launches each): the Mac GPU failure goes from 30 launches to none, every Mac count of 24 is 20, and only ARM Linux identities differ besides.

**Not covered.** A host under 8 cores still gets an Apple Silicon Mac that claims 8, with a `LeakWarning` since #711. Where the launch cannot pin (macOS, `launch_server`, a caller's own `launch(**launch_options())`), a page measures every host core, more than the lower count claimed. A pinned launch whose source draws no count reports the host's, 22 included. On a browser that computes as ARM, every Linux context is refused, because `llvmpipe` names no CPU and the claim defaults to x86.

**What misled the investigation.** The issue named 22 cores, but 18 had the same fault.

## #708: a headless TypeScript launch kept a scaled preset's screen

**Resolved by:** #708. **Related:** #40 (the Python resample), #671 (the window fill).

**Symptom.** Headless, a preset recorded at a ratio other than 1 claimed its CSS screen at `devicePixelRatio` 1: a 1280x720 screen recorded at 1.5 stayed 1280x720, where Python and goapi claim one recorded at ratio 1.

**Root cause.** The TypeScript `launchOptions` had no counterpart of `resample_screen_for_dpr1`.

**Fix.** `resampleScreenForDpr1` (`typescript/src/fingerprints.ts`), called where Python calls it, with the same pool, filter and `identitySeed` draw, so one identity gets the same screen from both. No alternative was tried: this is a straight port of Python's function. Draws seeded from the identity (fonts, voices, media devices, WebGL) follow the new screen, as in Python. So an existing TypeScript identity of this kind (a headless launch of a scaled preset with no `screen`) changes once, to what Python already gave it.

**Evidence.** `typescript/tests/preset-window.test.ts` claimed 1280x720 on `f3586336` where Python claims 1920x1080, and passes on the fix; `identity-golden.test.ts` replays the draw against pythonlib. Over every bundled v150 preset, headless and headed, only headless scaled launches without `screen` differ from `f3586336`.

**What misled the investigation.** The Python test's `outer == avail` assertion: ported as it was, it would have passed before the fix, because #671 fills the window from whatever screen is there.

## #712: a job failed while preparing, on a short browser download or a third-party apt source

**Fixed by:** #712. **Found by:** Tests run 49272125506, attempt 1 (jobs 151608093567, 151608093719, 151594629159), and run 49240993814.

**Symptom.** Two jobs failed in `Unpack` with `camoufox-dist.tar.zst : Read error (39) : premature end`, after `actions/download-artifact` had reported success. Other jobs of the run unpacked the same artifact. Separately, `apt-get update` failed with `403  Forbidden` from `packages.microsoft.com`.

**Root cause, download.** `download-artifact@v4` (`@actions/artifact` 2.3.2), `streamExtractExternal`: after 30 s without a chunk its timer calls `response.message.destroy()` and never rejects. The promise never settles, node runs out of work and exits 0, so the step is a success with a partial file. The digest is compared only after the unzip closes, so it is never compared. Had it been, v4 only warns on a mismatch and the step still succeeds. The failed jobs have no `SHA256 digest of downloaded artifact` line; healthy ones do. **Not known:** why the stream stopped. A connection closed early and one that stays open and sends nothing give the same log.

**Root cause, apt.** `ci/apt_install.py` updated every source the hosted image lists, and one refusing third-party source fails `update`. The packages CI installs with it are all Ubuntu's.

**Fix.** The jobs that pack the browser write `camoufox-dist.tar.zst.sha256` into the same artifact (`ci/dist_digest.py record`), and `prepare-browser` and `carry-browser` check it right after the download, naming both digests and the size. `carry-browser` relays the file it was given and never records its own. `ci/apt_install.py` reads `/etc/apt/sources.list.d/ubuntu.sources` alone, and fails if that file is missing. `playwright install --with-deps` and the `apt-get update` steps that do not go through the script still read every source.

**Alternative not taken.** `download-artifact@v6` and later reject on the timer, and v8 also fails on a digest mismatch, but v6 to v8 then download again, up to five times with only a debug line: a short download that succeeds the second time would pass unseen (`browser-artifact-is-checked-not-downloaded-again` in `ci/tribal-rules.yml`).

**Evidence.** The v4 bundle against a stand-in results service that promises the whole artifact and sends part of it: exit 0 after 30 s with half the file, for both a closed and a stalled connection; `ci/dist_digest.py check` then exits 1. v8 against the same service: five downloads, then exit 1. The tests in `ci/tests/test_apt_install.py` and `ci/tests/test_dist_digest.py` failed before the fix (12 failed).

**What misled the investigation.** The step's `outcome=success`, and the digest printed before the download, which is the one expected, not the one received.

## #671: a preset launch opened a window larger than the screen it claims

**Resolved by:** #671. **Related:** #166 and #571 (goapi's fill), #514 (the macOS visible frame), #164 (`NewContext` reads the launch window).

**Symptom.** With a fingerprint preset, or a `fingerprint=` with no outer size, Python and TypeScript set no `window.outerWidth`/`outerHeight`, so the browser opened at `browser-init.patch`'s 1280x1040 on any screen: a 1366x768 identity had a window taller than its screen. Over the 398 bundled presets, 127 did headless and 217 on a 1920x1080 display. goapi filled the size, but from the preset's `screen.avail*` when the caller had set a `screen.*` or `window.*` key, so `screen.width` 800 on a 1920x1080 preset got a 1920 window.

**Root cause.** `from_preset` writes no `window.*` key, and the window block in `launch_options` only clamped a size that was already there. goapi's caller-set branch (`pkg/fingerprint/generator.go`) filled from `screen.avail*`, which a caller's `screen.*` does not bound, and applied no display bound, so `checkWindowFits` refused the launch over a size nobody had set.

**Fix.** `fill_window_size` (all three launchers) gives a missing outer axis the available screen the browser will report: the smallest of `screen.avail*`, `screen.width` and `screen.height` less the OS's taskbar. With a caller's key, a headful launch also bounds the filled axis by the display and the visible frame. A size that is set still raises when the monitor cannot hold it. An axis whose filled size could not hold a pinned `window.inner*` plus its chrome stays unset: filled, `coherence` grew it back to the viewport plus 86px, past the monitor, and the fit check refused a launch that worked before. Filling without the display bound was tried: a headed launch that set only a position then raised for 99 of 398 presets on 1920x1080. Bounding by `screen.height` alone was rejected: the browser reports `availHeight` as the screen less the taskbar whatever the config holds. The caller's `layout.css.devPixelsPerPx` bounds the filled window on Linux, and nothing else. The screen clamp did not take it here, because that changes `screen.*` for drawn identities; #706 decided that change, and since then the screen clamp reads the same scale. The bound uses the scale the fit check reads: Python writes the pref at six digits, so dividing by the full `window.devicePixelRatio` filled a window that 1.0909090909090908, 5/3 or 8/3 then refused. It also steps down a pixel where the float product passes the monitor (`int(1430 / 1.1) * 1.1`). goapi's preset fill goes through the same `fillWindowSize` for both kinds of launch, so a hand-written preset with part of a screen gets a window there as in the other two.

**Remaining limits.** With a pinned viewport the monitor cannot hold, the browser still opens at its own 1280x1040 on that axis. A caller's `window.screenX`/`screenY` is kept and the filled size ignores it, so the window can reach past the screen's edge. #699, #700 and #706 closed two goapi limits first listed here: a preset refused at pref `1.1` on a 1430-wide monitor, and a screen clamp at the caller's pref that Python and TypeScript lacked.

**Who can see a different identity.** Only `window.*` changes, in a launch that sets no outer size; no `screen.*` key does, and no identity that carries its window size changes. What follows from a preset launch now carrying `window.*` keys, in Python and TypeScript:

- new pages default to `no_viewport=True`, not Playwright's 1280x720 (`spoofs_window_dimensions`), as the `no-viewport-when-window-is-spoofed` rule wants;
- so `device_scale_factor` without a `viewport` now gets Playwright's `"deviceScaleFactor" option is not supported with null "viewport"`, as with a drawn identity (read in the driver's `validateBrowserContextOptions`, not run); pass a `viewport` too;
- `NewContext` reads the filled launch window instead of 1280x1040, so a context whose screen cannot hold it claims the launch's screen.

**Evidence.** `python/tests/test_preset_window.py`, `typescript/tests/preset-window.test.ts` and `goapi/preset_window_test.go` each have tests that fail on `a342600c`; the rest of each file is regression guards that pass there. All three files pass on the fix, and the launch conformance gate passes with its `#671` entries removed.

**What misled the investigation.** The issue named goapi as right. It was, only while the caller set no `screen.*` or `window.*` key.


## #704: goapi tests that launch with no OS failed under `CAMOUFOX_TEST_OS`

**Resolved by:** #704. **Related:** #672, the same root cause in two other tests; #345.

**Symptom.** `TestALaunchClaimsTheGPUWithWebGLConfigNames` failed in e2e's Windows leg: `no windows machine has a CPU made by 'apple'`. Run on macOS with the variable set, five more tests failed: `TestPlanLaunchPassesUnknownConfigKeysThrough`, `TestPlanLaunchChecksConfigValueTypes`, `TestPlanLaunchPinsTheCoreCount` and `TestACPUIsWrittenForTheUserAgentsOS` (`macos`), and `TestPlanLaunchLocaleOverGeoIP` (`linux`). The pinned-core tests arrived with #659.

**Root cause.** `goapi/export_test.go` makes `CAMOUFOX_TEST_OS` the default OS of every launch with no `WithOS`. These tests launch with none, so the variable gave them an OS they must not have. That OS had no record of the CPU or the WebGL pair the launch named. Or it was the planned host's own OS, so the plan probed the host GPU by running the fake build.

**Fix.** The six tests clear the default OS (`SetDefaultOS("")`, restored by `t.Cleanup`). All only plan a launch. This supersedes #672's note that the two config tests fail under `macos`.

`TestTheOSContextsLaunchTakesEveryOSItAsksFor` still fails under `macos`, and is left so: it plans the launch `TestContextsClaimTheOSTheyAskFor` makes, which keeps the pinned OS, and a launch pinned to macOS can draw an ARM Mac, which has no Windows context. No CI leg pins `macos`.

**Evidence.** `go test ./...` in `goapi` with the variable unset, `windows`, `macos` and `linux`: before, unset passed and the other three failed; after, unset, `windows` and `linux` pass, and `macos` fails only that contexts test. Taking the clear out of the WebGL config test turns it red again under `windows`.

**What misled.** Under `macos` the WebGL config test passed, because the pin handed it the OS its CPU would have drawn. The Linux gate sets no default OS, so pull request CI was green.

## #697: an x86 Mac failed on a host with 22 logical CPUs

**Resolved by:** #697. **Related:** #498 refuses an AMD CPU on a host count only Intel reports.

**Symptom.** On a host with 22 or 23 logical CPUs, a launch with an x86 `cpu` that claimed macOS failed with `No recorded mac GPU fits a 1440x900 screen`: an `os='macos'` launch, and each one that drew a Mac with no `os` or several. With `block_webgl=True` or a `webgl_config` there is no GPU draw to fail, so it launched a 22-core Intel Mac.

**Root cause.** The launch claims the host's core count, snapped into `plausibleCoreCounts` (`fix_hardware_concurrency`, and its ports), and 22 is in that table but in neither `intelMacIgpCores` nor `intelMacDgpuExtraCores`. No Intel Mac GPU sits beside it (`_intel_mac_misfit`), and the GPU draw's message named the screen.

**Fix.** The count is judged before the draw, in `_os_for_cpu` (`osForCpu`, `OSForCPU`): when the launch will report a count no Intel Mac has whatever it draws, an x86 launch does not draw macOS, and `os='macos'` alone fails naming the count. The count judged is the caller's `navigator.hardwareConcurrency` when set, else the host's. None is judged when the drawn count stays: the launch pins the cores, or the caller set another `navigator.` key. `NewContext` reports the count it draws, not the host's, so it did not fail this way. A count of 22 is never written in the code: it follows from the two lists. A caller's `fingerprint` or preset dict brings its own OS, so no count is judged there. **Behaviour change:** the `block_webgl` and `webgl_config` launches above are refused now, as no Intel Mac reports their count.

**Evidence.** `python/tests/test_intel_mac_core_count.py`, `typescript/tests/intel-mac-core-count.test.ts` and `goapi/intel_mac_core_count_test.go` stub a 22-core host and fail on the old code. Over the same seeds, launches on 10 and 16 cores are identical before and after, in all three.

Planned goapi launches, x86, macOS host, headless, seeds `PCG(0..149, 679)`; "failed" is the screen message before and, for `os='macos'`, the core-count refusal after:

| `os` | 10 and 16 cores, before and after | 22 and 23 cores, before | 22 and 23 cores, after |
|---|---|---|---|
| none | 31 Mac, 80 Windows, 39 Linux | 31 failed, 80 Windows, 39 Linux | 101 Windows, 49 Linux |
| `macos`, `linux` | 72 Mac, 78 Linux | 72 failed, 78 Linux | 150 Linux |
| `macos` | 150 Mac | 150 failed | 150 failed |

With several OSes on 22 or 23 cores, some seeds that launched before draw another identity now, because the candidate list changed.

**Not covered.** A launch that pins the cores on such a host still caps a drawn count above it: a drawn 24 becomes 22 (`fix_hardware_concurrency` called directly), which no Intel Mac GPU fits. 33 of 3000 pythonlib Intel Mac draws are 24. A launch with no `cpu` is not judged: on a stubbed 22-core host, `os='macos'` claimed an Apple Silicon Mac with 24 cores in 60 of 60 pythonlib launches, above the host's count. A Mac `fingerprint` or preset dict on a 22-core host is not judged either, and fails with the screen message as before.

**What misled the investigation.** The message names the screen, which has nothing to do with it.

## #677: a screen bound on both axes held only the height, and one nothing fitted failed the launch

**Resolved by:** #677. **Related:** #590 ported the bug to goapi on purpose; #463 and #679 hit the same fpgen rule for the Intel Mac screen.

**Symptom.** `Screen(max_width=1366, max_height=1080)` drew screens up to 1920 wide. A macOS identity bounded to 1366x768 or 1280x720, such as a headful launch on such a display, failed with fpgen's `RestrictiveConstraints`, and `os=['macos', 'linux']` bounded to 1280x648 failed with a bare `StopIteration` (goapi: `empty distribution`).

**Root cause.** `Screen.as_conditions` returned one predicate on `screen.width` and one on `screen.height`. fpgen keeps one condition per node, so the second replaced the first. The best-effort fallback waited for `InvalidConstraints`, which fpgen raises only when no recorded screen fits at all. When some fit but none of the claimed OS, it raises the subclass `RestrictiveConstraints` (Python compared the class name and goapi's two types are unrelated), and with several OSes it raises nothing until sampling meets an empty distribution: fpgen checks a predicate only against conditions fixed to one value.

**Fix.** The bound is one predicate on the `screen` node in all three launchers, and the Intel Mac rule joins it. Before the draw, the launcher asks fpgen's `trace` for the screens possible beside the draw's other conditions, and leaves the bound out when none fits, so such a draw equals the unbounded draw of its seed. Catching the errors was tried: it missed the several-OS case, whose error comes after random numbers are used. Over 1760 Python draws (every `os` choice, 22 display sizes, 5 seeds, with and without the Intel Mac rule), 176 failed on `main` and none now. Keeping the height bound as a middle step was rejected: it is a second fallback.

**Who can see a different identity.** A seeded launch whose screen bound has both axes, which includes every headful launch bounded by the real display.

**What it costs.** A headless caller's bound that nothing fits is ignored without a message. A headful launch still caps each axis of the screen to the display, so a Mac on a 1366x768 or 1280x720 display usually claims that size; no recorded Mac screen is that short. `clamp_screen_to_display` keeps that job, and bounds presets and caller fingerprints. On a 1080x1920 portrait display the screen still ends 1080 wide with a drawn height (1080x1080 and 1080x1440 are the commonest), before and after.

**Evidence.** Red on `72693aa8`, green with the fix: `python/tests/test_screen_bound.py` (17 of 18), `typescript/tests/screen-axes.test.ts` (8 of 18; its single-OS macOS cases already passed there) and `goapi/screen_bound_test.go`. In `goapi/testdata/identity-draw-vectors.json` only cases that bound both axes changed (11), and seven nothing-fits cases are new.

**What misled the investigation.** The fallback's comment says a display the model has nothing to fit is covered. It was only when no recorded screen of any OS fitted, such as a 1x1 Xvfb.

## #679: an x86 launch that drew macOS among several OSes failed

**Resolved by:** #679. **Related:** #463 added the Intel Mac screen rule; this is the case it missed.

**Symptom.** A launch with an x86 `cpu` and no `os`, or several, failed now and then with `No recorded mac GPU fits a 1728x1117 screen`: at `2c28e152`, 52 of 500 planned goapi launches seeded `PCG(0..499, 679)` (macOS host, headless, 10 cores). The issue's 42 of 500 is another seed set.

**Root cause.** The Intel Mac conditions were applied only when the launch already knew its OS was macOS (`os == 'macos'` in `utils.py` and `utils.ts`, `OSForCPU` returning only `macos` in `launch.go`). A Mac that fpgen drew among several OSes kept an Apple Silicon screen, which no Intel Mac GPU fits.

**Fix.** The rule moved into the fingerprint draw (`generate_fingerprint`, `generateFingerprint` in TypeScript and Go), as a flag for an x86 CPU. fpgen conditions each node on its own, so one draw cannot say "this screen only on a Mac": the draw is made as before, and a Mac is drawn again as macOS with the Intel Mac conditions. Retrying until a GPU fits, or dropping macOS from the candidates, would both change which identities a launch draws.

**Evidence.** The entry tests (`python/tests/test_intel_mac_draw.py`, `typescript/tests/intel-mac-draw.test.ts`, `goapi/intel_mac_launch_test.go`) use seeds whose first draw is a Mac, and fail on the old condition. Over the 500 goapi seeds, 52 failures became 0, the 384 Windows and Linux launches kept identical configs (`addons`, a temporary path, aside), and the 116 Mac draws stayed Macs. New cases in `goapi/testdata/identity-draw-vectors.json` hold goapi's second draw to Python's, with and without a screen bound.

**What misled the investigation.** A one-item list (`os=['macos']`) looks as if it misses the old `== 'macos'` check, but with a `cpu` all three launchers already collapse a single fitting OS to that OS. A first before-and-after comparison read every config as changed, because `addons` holds a temporary path.


## #693: `setViewportSize` never returned at a fractional display scale

**Resolved by:** #694. **Found by:** the scroll test of #691.

**Symptom.** `Page.setViewportSize` never returned for some sizes at a fractional `devicePixelRatio`: on Linux, headless, height 601 and 603 at 1.25 waited until the caller's timeout. 1.25 is a common Windows display scale.

**Root cause.** `awaitViewportDimensions` (`browser/additions/juggler/content/main.js`) resolved only when `innerWidth` and `innerHeight` equalled the request. Gecko sizes the content area in whole device pixels, so 601 CSS px at 1.25 (751.25) holds 751, which is 600.8 CSS px. A page reads 601, rounded. Juggler is a system caller, and Firefox 159's `nsGlobalWindowOuter::GetInnerSize` returns a system caller the unrounded 600.8, so the equality never held; 153 rounded for every caller. The wait also divided the request by the zoom, a quotient that need not be a size the zoomed content area holds (by reading, not measured).

**Fix.** The chrome side computes the CSS size the content area will hold, from the chrome window's device pixels per CSS px (`toTopLevelWidgetRect`) and, for a page zoom, `ApplyFullZoomToAPD`'s rounding. The content side compares `innerWidth` and `innerHeight` with it, within half a device pixel. Tried and dropped: comparing device pixels on the content side. There `devicePixelRatio` is the identity's ratio even for a system caller, and `toTopLevelWidgetRect` throws while a committed navigation's document has no root frame, a moment no `resize` event follows.

**Evidence.** Guard `viewport-fractional-scale`, on this branch without the fix (Tests run 49100487157, job 151039017963): 19 of 32 calls never return, with 1.25, 1.5 and 1.75 each affected and ratio 1 clean. Playwright 1.62.0's Firefox 153.0 returns from all 32 (run 49100502949). The call made during a navigation hung at all four ratios on the content-side comparison (run 49109315056, job 151077814430). With the fix the guard passes (run 49121823668).

**What the guard cannot see.** A wait that resolves too early: with the wait widened to one CSS px it stayed green (run 49115443489). Its size check has never been seen red; only a hung call and a setup that did not pin the ratio have.

**What misled the investigation.** The issue expected the page to read a neighbouring integer. It read the request exactly at every hung call; only `visualViewport` showed the fraction. And at 175 % the ratio is 60/34, not 1.75.

## #557: a caller's locale kept the script geoip drew

**Resolved by:** #557.

**Symptom.** With geoip drawing `en-US`, `locale="zh-TW"` launched with `locale:script` `Latn` and asked for `zh-Latn-TW`, a tag no Firefox reports. A locale set in `config` (`locale:language` fr, `locale:region` FR) got geoip's script too.

**Root cause.** Two paths wrote the three `locale:*` keys one by one. `handle_locales` (`locales.py`, and `handleLocales` in the port) did `config.update(...)`, and `Locale.as_config` writes no `locale:script` for a language with no default one, so geoip's stayed. The geoip merge in `launch_options` used `setdefault` per key, so a caller's language and region still received a drawn script. goapi's `applyLocale` copied the first path for parity.

**Fix.** The three keys are one unit in Python, TypeScript and goapi: a `locale` drops any older `locale:script` before writing, and geoip writes its three only when the config sets no `locale:*` key, `navigator.language` or `headers.Accept-Language`, as goapi's `applyGeo` already did. One behaviour changes: a config with any of those, such as only `locale:language`, no longer receives geoip's locale keys.

**Evidence.** `test_callers_locale_replaces_geoips_as_one_unit` (`test_geoip_merge.py`), its twin in `launch.test.ts` and `TestPlanLaunchLocaleOverGeoIP` fail on the old code and pass on the new one. Before the fix the goapi test read `intl.locale.requested zh-Latn-TW, want zh-TW`. The two `geoip_manual_timezone` entries left `ci/conformance-diffs.yml`. The rule is `caller-locale-is-one-unit` in `ci/tribal-rules.yml`.

**What misled.** goapi's `TestPlanLaunchLocaleOverGeoIP` and `applyLocale`'s comment pinned `zh-Latn-CN` as parity with Python, so the wrong tag read as intended. The browser builds its own locale only from `locale:language` plus `locale:region`, or `navigator.language` (`locale-spoofing.patch`, `GetCamouLocale`), so a config with only `locale:language` gets no C++ override, with geoip or without.

## #686: geoip moved a seeded or pinned goapi identity

**Resolved by:** #686. **Related:** #615's `WithLocale` (PR #681) had the same two problems and fixed them the same way.

**Symptom.** Under `WithRand`, turning geoip on changed a fresh identity's salt, and with it the fonts, media devices and WebGL values, and the canvas seed, which is drawn from the same generator. A pinned identity (a config naming `navigator.userAgent`) drew other fonts behind another exit IP. Python does neither.

**Root cause.** `planLaunch` ran geoip first: `applyGeo` drew the locale from the launch's generator before the salt and the fingerprint's draws, and `fingerprint.Salt` marshalled a config that already held geoip's locale, timezone and position. Python salts from the caller's config, resolves geoip after the fingerprint and draws its locale with numpy's own generator.

**Fix.** The lookup runs after the fingerprint step, where Python's does, and `applyGeo` writes and draws after the canvas seed. The voices are then redrawn for geoip's locale, with the seed the first draw used. One behaviour changes with the order: a preset's timezone now stays over the exit's, as `merge_into` followed by `setdefault` gives in Python. No bundled preset carries a timezone, so only a `WithPreset` caller sees it.

**Evidence.** `TestPlanLaunchGeoIPMovesNothingElse` fails on the old order, seeded and pinned, and passes on the new one. `TestPlanLaunchGeoIPVoices` fails without the redraw.

**Also fixed.** With the lookup after the draw, a failed lookup left the drawn identity in the caller's `WithConfig` Config, and a retry with it was pinned to that identity. A successful launch already wrote into it before this change. `planLaunch` now fills in a copy, as `launch_options` does; `TestPlanLaunchLeavesTheCallersConfig` covers both.

**What misled.** Comparing two exit countries under one seed passed on the old code: the locale draw shifted the generator by one value whatever the country. The seeded control is a launch whose config names the locale, which draws nothing. `TestLaunchErrorsMatchPythonsExceptions` then caught that moving `applyGeo` late also moved the no-locale-data error behind the IPv6 check, so the lookup step runs `applyGeo` once on a copy of the config.

## #657: `driven-move-device-pixels` failed on a browser with sub-pixel steps

**Resolved by:** #657. **Found by:** red `Patch guards: stock parity` jobs on branches that do not touch the browser.

**Symptom.** `no mousemove without movement: sub-pixel steps give them on a real mouse`, now and then.

**Root cause.** The guard moved 20 times to one CSS pixel and required one of the mousemoves to have `movementX == movementY == 0`. `_placeMove` draws a random device pixel inside that CSS pixel for each move, and movement is zero only when two reported positions in a row round to the same screen pixel. Moves within one frame coalesce, so the 20 moves reached the page as 10 or 11 mousemoves, about a quarter of them without movement: a correct browser can give none.

**Fix.** After the 20 moves the guard keeps moving to that pixel until a mousemove without movement arrives, at most 300 times. Each move is a new draw. A browser that drops moves within a pixel never gives one, and no threshold is lowered.

**Evidence.** The old check failed on main's browser in runs 49094785622 and 49099981807. With the fix, run 49102908709 failed 0 of 30 Windows launches; none needed an extra move, so the loop has not been seen to rescue a run. The same guard under a Linux identity, whose moves within a pixel `_placeMove` drops, failed the check after all 300 moves, which took 0.5 s.

**What misled.** The failure came and went on branches that change no browser code, and a re-run passed, which reads like a fault of the runner. It is the guard's own draw.

**What it cannot see.** An exact repeat of a position also has no movement, and no Windows check of this guard rejects one.

## #691: `TestScrollToBottom` failed on a page that was at its bottom

**Resolved by:** #691. **Found by:** a red `Tests` run (49078976947) on a branch that does not touch scrolling.

**Symptom.** `expected scrollY at the bottom (3826), got 3825.60009765625`, on some launches.

**Root cause.** The test required `scrollY >= scrollHeight - innerHeight`. Those two are rounded to integers and `scrollY` is not: at a fractional `devicePixelRatio` it sits on the device-pixel grid. The drawn identity set the ratio, so only some runs could fail, and only when the rounding went up. `Page.ScrollToBottom` was correct.

**Fix.** The test compares with the offset `window.scrollTo` reaches past the end, which needs no tolerance, and runs at a pinned ratio of 1 and of 1.25. It pins `window.innerHeight` to 603, where the bottom at 1.25 is 4396.8, and fails if that bottom is ever a whole number.

**Evidence.** The old criterion at 1.25 (run 49094785622): inner height 602 read 4397.6 against 4398, and 603 read 4396.8 against 4397, both equal to what `scrollTo` reaches; 600 and 601 passed, as did ratio 1. With `MaxSteps: 2` the new criterion is red at both ratios (run 49097268534), and with 20 it passes at both (run 49099981807).

**What misled.** Three attempts to force the case did not go red on the criterion. `Page.SetViewportSize` hangs at 1.25 for some heights, 601 and 603 among them (runs 49081707969 and 49088734516, #693), so those failures were timeouts, not the rounding. A 600px viewport over a 5001px page stayed green (run 49084062928): how the sizes snap to device pixels could not be predicted, only measured.

## #618: a drawn window sat partly off its screen

**Resolved by:** #618. **Found by:** the window-size test, while porting `window=`.

**Symptom.** goapi's drawn identities claimed a window at `window.screenX/Y` such as `(-8, -8)` or `(2553, 9)` on a 2560x1440 screen: a window partly off its own screen, an impossible geometry.

**Root cause.** goapi never clamped the position fpgen drew: it fits the window's size inside the screen (`applyWindow`) but had not ported `clamp_window_position` from `python/src/camoufox/fingerprints.py`, which keeps `0 <= screenX/Y <= screen - outer`. Both examples are fpgen's own `screenX/Y`, on a headless draw: `(-8, -8)` for a 1920x1032 window on 1920x1080, and `(2553, 9)` for 1294x1392 on 2560x1440. A screen cut to the monitor, or a window larger than the screen (`WithWindow`), leaves a position off the screen the same way.

**Fix.** `clampWindowPosition` in `goapi/pkg/fingerprint/generator.go`, run where Python runs it, for an identity whose screen and window the caller did not set.

**Evidence.** `TestDrawnWindowStaysOnItsScreen` fails on `main` (draws at `(-8,-8)` outside the screen) and passes with the clamp. `TestWindowSizeMatchesPythonlib` replays pythonlib's positions.

**What misled.** The conformance goldens could not see it: their fixed fingerprints draw `screenX: 0`.

## #666: `screen.width: 1920.0` drew a different identity from `1920`

**Resolved by:** #666. **Found by:** the launch conformance gate (#579), while working on #614.

**Symptom.** A caller who passed `screen.width`, `screen.height` or `navigator.hardwareConcurrency` as an integral float got other fonts, voices, media devices, WebGL values and noise seeds than the same caller passing the integer. goapi differed from Python on the `config_float_int` scenario.

**Root cause.** `identity_seed` in `python/src/camoufox/fingerprints.py` hashes `str()` of those three values, so `1920.0` hashed as `'1920.0'`. TypeScript's `identitySeed` did the same for a `PyFloat`, which `parsePyJson` makes of a JSON `1920.0`.

**Fix.** `_seed_str` (Python) and `seedStr` (TypeScript) spell an integral float as its integer. An integer spelling hashes as before, so existing identities keep their draws. goapi's `IdentitySeed` only ever sees an integer and is unchanged.

**Not covered.** `identity_salt` hashes the orjson bytes of whatever pins the identity (the `fingerprint`, the preset, or a `config` naming `navigator.userAgent`), so a float spelling inside that value still changes the salt, and with it the draws. #683 decided to keep the salt and document it, see `identity-salt-follows-number-spelling` in `ci/tribal-rules.yml`.

**Evidence.** `test_an_integral_float_seeds_as_its_integer` (pythonlib, all three keys) and `an integral float seeds as its integer` (TypeScript) fail without the helper and pass with it; both pin the seed `main` gives the integer spelling. The 15 `#666` entries leave `ci/conformance-diffs.yml`.

**What misled.** A plain JavaScript `1920.0` already prints as `1920`, so TypeScript looked unaffected.

## #678: a goapi context test failed when its launch drew an Apple Silicon Mac

**Resolved by:** #678. **Found by:** a red `Tests` run (48956380463) on a branch that does not touch the test.

**Symptom.** `TestContextsClaimTheOSTheyAskFor` failed on some runs only: its Windows context was refused.

**Root cause.** The test launched with no OS and no CPU, then asked for a Windows and a macOS context. A launch that draws an Apple Silicon Mac claims an ARM CPU, and fpgen records no ARM GPU for Windows (#663).

**Fix.** The test launches with `WithOS("windows", "linux")`, unless `CAMOUFOX_TEST_OS` pins an OS (#345), so it draws no Mac; its contexts still ask for Windows and macOS. The first fix also passed `WithCPU(x86)`, which 932ebec9 removed as redundant. `WithCPU(x86)` with no OS was tried and was not enough then: a Mac drawn among several OSes could get a screen no Intel Mac GPU fits, which failed 42 of 500 planned launches (Refs #679). The `goapi/README.md` "One browser, many identities" snippet had the unpinned launch; since the #679 fix it passes the same `WithOS("windows", "linux")`.

**Evidence.** `TestTheOSContextsLaunchTakesEveryOSItAsksFor` plans the test's launch and then both contexts. Without the pins it fails at seed 3 with `No GPU fpgen has recorded from Firefox on win sits beside a arm CPU`. With them, 500 planned launches passed for each of three host OSes and three core counts.

**What misled.** The test passed on most runs, and the run that failed it changed nothing it touches.

## #672: goapi's CPU tests failed in the Windows gate

**Resolved by:** #672. **Found by:** e2e's Windows leg.

**Symptom.** `TestPlanLaunchClaimsACPU` and `TestALaunchRecordsTheCPUItsContextsFollow` failed only there: `No GPU fpgen has recorded from Firefox on win sits beside a arm CPU`.

**Root cause.** Both claim an ARM CPU with no OS to test the draw among OSes. The Windows leg sets `CAMOUFOX_TEST_OS=windows` (#345), which `goapi/export_test.go` makes the default OS of every launch with no `WithOS`, so the draw was Windows.

**Fix.** The two tests clear the default OS (`SetDefaultOS("")`, restored by `t.Cleanup`) for their no-OS cases. Both only plan a launch, so no browser starts and the pin's purpose is unaffected.

**Evidence.** With `CAMOUFOX_TEST_OS=windows` both fail before the fix and pass after it; removing the clear turns them red again. The package also passes with the variable unset and `linux`. Under `macos`, which no CI leg sets, `TestPlanLaunchPassesUnknownConfigKeysThrough` and `TestPlanLaunchChecksConfigValueTypes` fail, as they do on `main`: they do not stub the host GPU probe.

**What misled.** The Linux gate sets no default OS, so pull request CI was green: only `e2e.yml` runs goapi on Windows.

## #663: a goapi context claimed a CPU its browser does not compute as

**Resolved by:** #663. **Found by:** reviewing #610.

**Symptom.** On an x86 launch, `NewContext(WithContextOS("macos"))` could claim an Apple Silicon Mac, and on an ARM launch a Windows context was drawn. That is not a real machine: `general.cpu_identity` is a launch pref, so the page computes canvas, audio, Opus, wasm and NaNs as the launch's CPU whatever the context claims.

**Root cause.** `planContext` (`goapi/context_identity.go`) drew the OS and GPU with no CPU, and the `Browser` kept none of the launch's. Python's `NewContext` passes `launch_cpu_arch(browser)` to `generate_context_fingerprint`.

**Fix.** The browser records the architecture its launch's `general.cpu_identity` names (`launchCPUArch`). `planContext` draws an OS that CPU runs when the context has none (`fingerprint.DrawOSForCPU`), draws the GPU beside it (`DrawWebGLBeside`), draws an Intel Mac's screen and cores for x86 on macOS, and refuses an identity that claims the other architecture (`checkContextCPU`), with Python's `cpu_mismatch` text.

**Evidence.** `TestAContextClaimsItsBrowsersCPUArchitecture` and `TestAContextRefusesAnotherCPUArchitecture` fail on `origin/main`'s `context_identity.go` (an Apple GPU on an x86 browser; no error for an ARM browser's Windows context or Intel Mac preset) and pass with the fix; making `checkContextCPU` a no-op, or drawing the GPU without the architecture, turns each red again. `ci/tests/test_goapi_cpu_vectors.py` records the OSes `draw_os_for_cpu` reaches and `claimed_cpu_arch`'s answers.

**What misled.** `OSForCPU`, the launch's helper, looked like the OS draw to reuse. It counts a software GPU (llvmpipe) as fitting an ARM CPU, so it admits Linux, where `draw_os_for_cpu` allows hardware GPUs only.

## #614: goapi dropped the config keys and values its types cannot hold

**Resolved by:** #614. **Found by:** the conformance gate (`config:also.unknown`, `config:not.a.real.property`, and `error` in `config_bad_type`).

**Symptom.** A config decoded from JSON lost every key `config.Config` has no field for, and refused a value of another type than its field (`"navigator.buildID": 5`). Python passes an unknown key and a `removed` key through to the browser, and raises `InvalidPropertyType` only for a live key of the wrong type.

**Root cause.** `Config.Extra` was tagged `json:"-"`, so decoding never filled it, and encoding/json fails a field of the wrong type at decode time. `planLaunch` never ran `validate_config`.

**Fix.** `Config.UnmarshalJSON` (`pkg/config/decode.go`) puts what a field cannot hold into `Extra`; `planLaunch` checks the caller's config against the build's `properties.json` before the identity is drawn (`pkg/config/schema.go`) and returns `ErrInvalidPropertyType`. The check runs before the draw because a drawn field would otherwise shadow a mistyped `Extra` value silently (`{"fonts": "Arial"}`).

**Evidence.** `TestPlanLaunchPassesUnknownConfigKeysThrough` and `TestPlanLaunchChecksConfigValueTypes` fail on `origin/main` (unknown keys absent from the plan; no error for a mistyped value) and pass with the fix; breaking the validation call in `planLaunch`, or the `Extra` fallback in `UnmarshalJSON`, turns each red again. `ci/tests/test_goapi_config_validation_vectors.py` records pythonlib's `validate_type`, `validate_voices` and `validate_speechd_voices` for `TestValidationMatchesPythonlib`.

**What misled.** The `config_float_int` entries looked like part of this bug. They are Python's: `identity_seed` hashes `str(config['screen.width'])`, so `1920.0` and `1920` draw different fonts; that is #666.

## #609: goapi forced the fpgen Accept-Encoding header

**Resolved by:** #609. **Part of:** #596.

**Symptom.** A goapi launch with a fingerprint advertised `gzip, deflate, br, zstd` on plain-http requests. Stock Firefox sends `gzip, deflate` there. The launch conformance gate listed `config:headers.Accept-Encoding` as a difference in 50 scenarios.

**Root cause.** `launch_options()` pops `headers.Accept-Encoding` unless the caller put it in `config` (`python/src/camoufox/utils.py`, under "Accept-Encoding: stock Firefox advertises"). `planLaunch` kept the key that `WithFingerprint` (#607) writes from fpgen's `headers`, and a forced header is sent on both http and https.

**Fix.** `planLaunch` notes whether the caller's config held the key before the identity is drawn, and clears it after the draw unless it did. No other approach was tried.

**Evidence.** `TestPlanLaunchDropsTheDrawnAcceptEncoding` (`goapi/launch_plan_test.go`) plans a launch with a fingerprint that names `accept-encoding`, then again with the caller's own value. Red on `origin/main` (`drawn Accept-Encoding "gzip, deflate, br, zstd" kept`), green with the fix; disabling the drop turns it red again. The conformance gate no longer needs the `ci/conformance-diffs.yml` entry.

**What misled.** The key is drawn, not set by the caller, so it looks like data the identity should carry. Only Python's comment (measured against a plain-http echo) shows why it must go.

## #625: the launch golden depended on the recording host's public IPv6

**Resolved by:** #625. **Part of:** #596.

**Symptom.** `ci/golden/launch_golden.py` pinned every host probe `launch_options()` makes except one. Recorded on a machine with a public IPv6 address, scenario `geoip_true_no_proxy` differed from the record CI makes: a different warning (`ipv6_elsewhere`) and a different config.

**Root cause.** `_keeps_ipv6` (`python/src/camoufox/utils.py`) calls `public_ipv6()`, which asks api6.ipify.org and v6.ident.me. The golden patched `utils.public_ip` but not `utils.public_ipv6`, so the answer came from the network. GitHub's runners have no IPv6, so CI always recorded the no-IPv6 case. The TypeScript replay did not pin `utilsDeps.publicIpv6` either, and goapi's conformance emitter answered "no IPv6" with a literal rather than the golden's `host.json`.

**Fix.** `HOST` carries `public_ipv6` (`None`, the value CI already recorded, so the goldens do not change). The golden, the TypeScript replay and goapi's conformance emitter all answer from it.

**Evidence.** `ci/tests/test_launch_golden_host_ipv6.py` records `geoip_true_no_proxy` twice, once with a network that has no IPv6 and once with one that answers `2001:db8::1`, and requires the same record. Red on `origin/main` (the second record carries `ipv6_elsewhere`), green with the pin; deleting the `utils.public_ipv6` line turns it red again.

**What misled.** My first stub answered every URL, so the run failed in fpgen's model download instead and the red and the mutation both looked right for the wrong reason; the stub answers only the two IPv6 hosts.

## #613: goapi launched with an OS or an addon Python refuses

**Resolved by:** #613. **Found by:** the conformance gate (`error`, scenarios `invalid_os_case`, `invalid_os_name`, `addons_invalid`).

**Symptom.** `WithOS("Linux")`, `WithOS("beos")` with a fingerprint given, and `WithAddons` of a directory with no `manifest.json` or of a path that is no directory planned a launch. Python raises `InvalidOS` and `InvalidAddonPath` before starting.

**Root cause.** `planLaunch` (`goapi/launch.go`) never ran `check_valid_os` or `confirm_paths`. The OS was refused only inside the fingerprint draw, which a given fingerprint or `WithNoFingerprint` skips, and which never checked case; addon paths went to the config unread.

**Fix.** `checkValidOS` runs first in `planLaunch`, as Python does it first; `confirmAddonPaths` runs after the executable path resolves, where Python confirms addons. Both errors carry their Python kind for `errors.Is` (`ErrInvalidAddonPath` is new). `voices_config_missing_field` has no Go fix: `config.Voice` cannot lack a field, so the gate treats that scenario as one goapi's types refuse.

**Evidence.** The new cases of `TestLaunchErrorsMatchPythonsExceptions` failed on the unfixed code (`fonts.conf not found ... does not match "InvalidOS"`, `"InvalidAddonPath"`) and pass after. Removing the `checkValidOS` or `confirmAddonPaths` call turns them red.

**What misled.** `WithOS("beos")` already matched `ErrInvalidOS` in an existing test, because that test drew a fingerprint; the gate's scenarios supply one, so the draw never ran.

## #624: goapi passed WAYLAND_DISPLAY to a virtual-display browser

**Resolved by:** #624. **Found by:** the conformance gate (`env:WAYLAND_DISPLAY`, scenario `virtual_display`).

**Symptom.** The conformance gate reported `env:WAYLAND_DISPLAY` differing in scenario `virtual_display`: Python's planned environment had no `WAYLAND_DISPLAY`, goapi's kept it. Python's comment gives the reason: GTK may try Wayland and ignore `DISPLAY`, breaking Xvfb. Nobody observed a browser doing so.

**Root cause.** `launchEnv` (`goapi/launch.go`) and `probeEnv` (`goapi/hostgpu.go`) appended `DISPLAY`, `GDK_BACKEND=x11` and `MOZ_ENABLE_WAYLAND=0` but never dropped `WAYLAND_DISPLAY`, from the process environment or from `WithEnv`. Python's `env.pop('WAYLAND_DISPLAY', None)` runs after it has merged the caller's `env`, so it drops both.

**Fix.** Both builders drop `WAYLAND_DISPLAY=` entries from the merged environment when a virtual display is set (`withoutWayland`).

**Evidence.** `TestPlanLaunchVirtualDisplayDropsWaylandDisplay` fails on the unfixed code (`env keeps "WAYLAND_DISPLAY=wayland-0"` and `...wayland-1` for `WithEnv`) and passes after. Removing the `withoutWayland` call in `launchEnv` turns it red again.

**What misled.** Nothing misled the investigation; the gate named the key.

## #645: a Python launch given a list of OSes and no fingerprint raised InvalidConstraints

**Resolved by:** #645. **Found by:** porting fpgen's draw to goapi (#587), whose vectors pass predicates the casefolded values fpgen hands them.

**Symptom.** `generate_fingerprint(os=['macos', 'linux'])`, and so `Camoufox(os=['macos', 'windows'])` without `fingerprint=` or `fingerprint_preset=`, raised `InvalidConstraints: The passed function (...) yielded no possible values for "os"` before the browser started.

**Root cause.** `generate_fingerprint` (`python/src/camoufox/fingerprints.py`) mapped the names to fpgen's (`'macOS'`, `'Linux'`) and passed `lambda v: v in set(resolved)`. fpgen 1.3.0's `build_evidence` reads the possible values with `casefold=True`, so the predicate saw `'macos'` and never matched. A single OS is passed as a value, which fpgen casefolds on both sides, so only lists failed.

**Fix.** The predicate compares the casefolded names. TypeScript already did; its test called the difference deliberate and no longer does.

**Evidence.** `python/tests/test_generate_os_list.py` fails before the fix (both tests raise `InvalidConstraints`) and passes after: seeded draws over `['linux', 'windows']` claim one of them, and the predicate accepts `'linux'` and `'windows'` and refuses `'macos'`.

**What misled.** The launch goldens replace `generate_fingerprint` with a fixed fingerprint (`fpgen_os_list` passes one), and the TypeScript test recorded Python's failure as a design difference rather than a bug.

## #646: goapi kept its cache in another directory than Python and TypeScript on Windows

**Resolved by:** #646. **Found by:** reading `platformdirs` and `typescript/src/paths.ts` while #587 placed fpgen's `values.dat` in the shared cache.

**Symptom.** On Windows, goapi downloaded the GeoIP database and unpacked fpgen's model into `%LOCALAPPDATA%\camoufox\Cache`, while Python and TypeScript use `%LOCALAPPDATA%\camoufox\camoufox\Cache`, so each launcher fetched its own copy. With `LOCALAPPDATA` unset, a goapi launch failed (`LOCALAPPDATA is not set`).

**Root cause.** `User` in `goapi/internal/cachedir/cachedir.go` (moved unchanged from `pkg/geoip` by #587) joined `camoufox` once. `platformdirs`' `_append_parts` joins the app author, which defaults to the app name, then the app name, then `Cache`, and `paths.ts` reimplements that, falling back to the home's `AppData\Local` when `LOCALAPPDATA` is missing or relative.

**Fix.** `User` joins `camoufox\camoufox\Cache` and takes `paths.ts`' fallback. platformdirs asks the shell for the Local AppData known folder rather than reading the variable; the two name the same folder unless the variable is overridden, the case the test suites use to isolate the cache, where goapi now agrees with TypeScript. The old directory is left in place: nothing removes a user's files on a guess.

**Evidence.** `TestUserOnWindowsIsTheOtherLaunchers` runs the Windows branch on any host through the `goos` seam; before the fix it failed for all three cases (`.../Local/camoufox/Cache`, `LOCALAPPDATA is not set`, a relative base used as is), after it passes. The existing `TestUserIsPlatformdirs` asserted the wrong Windows path and only on Windows, which CI's goapi job never runs.

**What misled.** The function's comment said it was `platformdirs.user_cache_dir("camoufox")`, and the only test of the Windows branch ran on Windows alone, so the doubled app name was never checked.

## #648: a goapi context test read a covered canvas as a missing refusal

**Resolved by:** #648. **Found by:** the Windows leg of e2e run 48035393997, run against the `v159.0-beta.35-fork.9` release.

**Symptom.** `TestAContextOfAnotherOSFailsOnAHostRenderedBrowser` failed on the hosted Windows runner with `a macos context on a windows browser rendering as its host: <nil>, want the refusal`. That reads as a launcher that gives a context of another OS on a browser rendering as its host.

**Root cause.** The test, not the launcher. The runner's WebGL reports `ANGLE (Microsoft, Microsoft Basic Render Driver ...)`, which fpgen never recorded on Windows. `planRendering` (`goapi/rendering.go`) covers the canvas of such a host, so the browser has no `contextHost`, and `contextIdentity` refuses no context. The test assumed that a browser launched on its host's OS renders as its host, and never checked that.

**Fix.** The test probes the host's GPU first, with `ProbeHostGPU`. When the probe finds a GPU that `fingerprint.RecordedGPU` rejects, the test fails with that reason, as `TestAnIdentityOnTheHostsOSClaimsTheHostsGPU` (#581) already does. A host without WebGL keeps the canvas uncovered, so the test still runs there.

**Evidence.** On the same release and the same hosted Windows runner:
- before, e2e run 48035393997: `want the refusal`;
- after, e2e run 48582288453 on `9df870b1`: `this host's GPU ... is not one fpgen recorded on windows, so the browser covers its canvas and no refusal is due`.

**What misled.** Only the #581 test stated the recorded-GPU precondition. This test shares that dependency through the rendering plan but did not state it, so the same run gave one failure that named its cause and one that read as a launcher bug.


## #587: a goapi Linux identity could claim Windows' navigator.platform and oscpu

**Resolved by:** #587. **Found by:** `TestGeneratedContextIdentitiesClaimARecordedGPUOfTheirOS`, a soak added with the fpgen draw, which read a context whose user agent said Linux and whose platform said `Win32`.

**Symptom.** A goapi identity built from an fpgen fingerprint (the default since #587, and `WithFingerprint` before it) whose user agent is Linux kept the fingerprint's `navigator.platform` `Win32` and Windows oscpu. The same fingerprint through Python reports `Linux x86_64` for both.

**Root cause.** fpgen's Linux population now and then pairs a Linux user agent with another OS's platform and oscpu. Python repairs it with `fix_navigator_arch` (`fingerprints.py`), called by `launch_options` unless the caller set either key, and by `generate_context_fingerprint`. goapi never ported it: `applyFingerprint` copies the fingerprint's platform and oscpu as they are. Until #587 goapi drew presets by default, whose platform always matches, so only a caller's fingerprint could carry the pair.

**Fix.** `Generate` in `goapi/pkg/fingerprint/generator.go` runs `fixNavigatorArch` after the source is applied, before the identity seed hashes the platform, unless the caller's config set `navigator.platform` or `navigator.oscpu`.

**Evidence.** `TestALinuxFingerprintTakesItsArchFromTheUserAgent` fails without the call (`platform "Win32" oscpu "Windows NT 10.0; Win64; x64", want the user agent's Linux x86_64`) and passes with it; a caller's platform is kept. The seeded context soak fails without it and passes with it.

**What misled.** The launch soak, 144 seeds, never drew such a row; the context soak, unseeded at first, found it on its second run. It now seeds each of its draws (`contextRand`), and without the fix it fails on every run. Neither conformance golden fingerprint carries the pair.

## #586: a goapi geoip launch claimed a 50 m position accuracy Python never sets

**Resolved by:** #586. **Found by:** the conformance gate, which listed `config:geolocation:accuracy` for `geoip_true_no_proxy` and `geoip_true_proxy`.

**Symptom.** A goapi launch with `WithGeoIP(true)` wrote `geolocation:accuracy` 50 into the config; the same launch from Python or TypeScript writes none, so the browser reports its own default accuracy.

**Root cause.** `applyGeo` in `goapi/launch.go` set `cfg.GeolocationAccuracy = config.Float64(50.0)` when the caller had not. Python's `Geolocation.as_config` (`locales.py`) adds `geolocation:accuracy` only when it holds one, and `get_geolocation` never passes one.

**Fix.** `applyGeo` leaves the accuracy to the caller. The #586 entry in `ci/conformance-diffs.yml` goes, so the gate fails if the key differs again.

**Evidence.** `TestPlanLaunchPlacesAProxyAtItsExit` asserts no accuracy after a proxied launch is placed; it failed before the fix with the accuracy set. The conformance job compares `geoip_true_no_proxy`, `geoip_true_proxy` and `proxy_geoip_default` with no accuracy entry listed.

**What misled.** Nothing: the gate named the key.

## #642: the Go e2e driver claimed every launch covered the canvas

**Resolved by:** #642. **Found by:** #586's e2e run, Tests run 47987831368.

**Symptom.** `test_web_apis_behave_like_the_reference[go]` failed at random: `canvas readback is the placeholder: getImageData differs between two reads` (and `toDataURL`, `readPixels`), while the Python legs passed.

**Root cause.** `e2e/drivers/go.py` set `GoBrowser.canvas_covered = True`, written when goapi covered every launch. Since #632 goapi leaves the canvas uncovered for an identity that claims the host's OS and a GPU fpgen recorded, as `plan_rendering` does. The journey launches without `os`; a Go launch that draws `linux` on the Linux runner, whose Mesa llvmpipe is recorded, reads the same pixels twice, which the journey scores as a missing placeholder.

**Fix.** goapi reports what the launch chose, `(*Browser).CanvasCovered()`; the e2e driver returns it from `launch` and `go.py` reads it, as the Python drivers read `browser._camoufox_canvas_covered`.

**Evidence.** `test_the_browser_reports_whether_the_launch_covered_the_canvas[False]` failed with `assert True is False` before the fix and passes after.

**What misled.** The Python legs never failed: they read coverage from the launch, so only the Go leg's constant went stale.

## #584: goapi's proxy warning went quiet on a timezone and spoke on localhost

**Resolved by:** #584. **Found by:** comparing the condition with `launch_options` while porting the leak warnings.

**Symptom.** A goapi launch with a proxy and only `Config.Timezone` set printed no warning, while the host's locale still showed through the proxy. A launch through a proxy on `localhost` warned, where Python does not; the conformance gate listed `proxy_localhost` as a difference in the warning count.

**Root cause.** `leakWarnings` stayed silent when a timezone or a locale was set. Python's `proxy_without_geoip` is an `elif` under "the config holds `geolocation:latitude` and `geolocation:longitude`", and skips a server containing `localhost`. Its `is_domain_set(config, 'geolocation')` has no trailing `:` or `.`, so it is a direct-key test that a real config never meets.

**Fix.** `launchWarnings` warns for a proxy off `localhost` unless the config holds a latitude and a longitude, which geoip writes and a caller may set.

**Evidence.** `TestProxyWarnsUnlessPositioned` covers the timezone-only and `localhost` cases; the old test asserted the opposite for the first ("Explicit timezone closes the leak even without geoip"). The conformance gate compares the warning count of `proxy_localhost`, `proxy_without_geoip`, `proxy_manual_geolocation` and `geoip_true_proxy` with no listed difference.

**What misled.** `proxy_manual_geolocation` matched on count alone: goapi printed the proxy warning, Python the manual-geolocation one, one each.

## #583: a second goapi AddInitScript dropped the context's first script

**Resolved by:** #583. **Found by:** reading Juggler's `setInitScripts` while porting `NewContext`, whose identity reaches the browser as an init script.

**Symptom.** After two `BrowserContext.AddInitScript` calls, new documents of the context ran only the second script. A context identity's script would have been dropped the moment its caller added one of their own.

**Root cause.** `Browser.setInitScripts` replaces the context's list (`TargetRegistry.js`, `BrowserContext.setInitScripts` assigns `crossProcessCookie.initScripts`). Playwright keeps every script and sends the whole list each time; goapi sent `[]InitScript{{Script: script}}`, the newest alone. `Browser.setExtraHTTPHeaders` replaces in the same way, which matters once a context has a locale: Playwright merges `Accept-Language` into every header list it sends.

**Fix.** The context keeps its scripts and sends them all; `SetExtraHTTPHeaders` adds the identity's `Accept-Language` over the caller's, as Playwright's `mergeHeaders` does.

**Evidence.** `TestAddInitScriptKeepsTheScriptsBeforeIt` fails with the old body (`the second AddInitScript sent [map[script:second()]], want [map[script:first()] map[script:second()]]`) and passes with the fix; `TestExtraHTTPHeadersKeepTheContextLocale` covers the headers.

**What misled.** The call is named for adding, and with one script, which is all goapi's own tests used, add and replace look the same.


## #582: a goapi config that contradicted its own identity reached the browser unchanged

**Resolved by:** #582. **Found by:** reading `python/src/camoufox/coherence.py` against goapi (part of #596).

**Symptom.** A goapi identity could claim a machine that never existed: a macOS preset's Intel GPU beside the host's 20 cores, which no Intel Mac with that GPU reports; an Apple Silicon Mac with a colorDepth of 24; a caller's `screen.colorDepth: 32`. All of them reached the browser as passed, and nothing was printed.

**Root cause.** Python runs every identity through `coherence.drop_incoherent_source_values` before it plans rendering and `coherence.apply` after the GPU is final (`launch_options` in `utils.py`). It also repairs a fingerprint's zoomed devicePixelRatio and an implausible screen before bounding the window. goapi had none of these: `Generate` and `planLaunch` wrote the source's values and stopped.

**Fix.** `pkg/fingerprint/coherence.go` ports the twelve rules, `validate`, `apply` and the drop. The rules run on the config as a map, as Python's do, so each one reads like its original, and only the keys they changed are written back. `planLaunch` calls them where `launch_options` does: the drop before `planRendering`, which now sees a dropped preset GPU as not named; `apply` after the claimed host GPU, for a config written `WithNoFingerprint` too, and the window-fit refusal after `apply`, as `utils.py` measures the fit. A dropped GPU is replaced by a fitting preset GPU of the same OS, because goapi does not have the fpgen model Python samples from (#587). The repairs `apply` cannot make to a caller's key print `warnings.yml`'s `caller_value_incoherent`, which goapi now embeds as `data/warnings.json`. `Options.Display` takes the identity's ratio, so the monitor bound is computed at the ratio the repair chose, as `_physical_scale` reads it.

**Evidence.**
- `TestPlanLaunchKeepsTheIdentityCoherent` failed on the base commit (`screen.colorDepth` stayed 24, the Intel GPU stayed beside 20 cores, no warning, nothing printed for a `WithNoFingerprint` config) and passes with the fix.
- `TestCoherenceRulesMatchPythonlib`, `TestScreenRepairsMatchPythonlib` and `TestZoomedRatioRepairMatchesPythonlib` replay 65 rule cases, one per entry of `coherence.py`'s GPU tables among them, five screens and six ratios that pythonlib computed (`ci/tests/test_goapi_coherence_vectors.py` regenerates them and fails on drift). Mutating the rounding (`math.Round` for Python's banker's `round`), the tie in the nearest step, a detail's quoting, the touch-point repair or the floor's available width turns them red.

**What misled.** The conformance gate (#579) listed no difference under #582, so the gap showed only against `coherence.py` itself.


## #630: a passing re-run left the Summary reading the first attempt's failure

**Resolved by:** #630. **Found by:** Tests run 47627956986, attempt 2: `Patch guards: automation` passed 28/28 (job 146031694343), and `Summary` (job 146040787843) still reported `27/28 guards passed`.

**Symptom.** After `gh run rerun --failed`, the re-run job passed and `All tests passed` stayed red. A failure that clears on a re-run needed a new commit.

**Root cause.** Every attempt uploaded its result under one name (`name: results-patch-guards-${{ matrix.leg }}` in `.github/workflows/tests.yml`), and `Summary` downloads with `actions/download-artifact@v4`, which lists the run's artifacts with `listArtifacts({latest: true})`. That keeps one artifact per name, the one with the highest id (`filterLatest` in `@actions/artifact`: `artifacts.sort((a, b) => b.id - a.id)`, first of each name). Ids do not follow creation order: attempt 1's artifact, created 09:23:31Z, has id 15980741032, and attempt 2's, created 09:42:58Z, has id 15980379473. The Summary log reads `Found 40 artifact(s)` and lists 28 to download, with only `15980741032` among the two. Attempt 2's `patch_guards_automation.attempt2.json` never reached the summary, so `load_all` had no later attempt to prefer.

**Fix.** Every `results-*` upload name ends with `-attempt${{ github.run_attempt }}`, so both attempts' artifacts download and `load_all` keeps the later attempt, as e9c0728d intended. `ci/carry.py` matches `results-build-attempt<N>` exactly: a prefix match would also take `results-build-tester-attempt<N>`.

`overwrite: true` on the uploads would also leave one artifact per name, but it deletes attempt 1's result, and with it the record of the failure the re-run replaced.

**Evidence.**
- `test_every_results_artifact_name_carries_the_attempt` and `test_a_passing_rerun_reaches_the_summary_through_the_artifact_download` failed on the base commit (`assert 'fail' == 'pass'`) and pass with the fix. The second renders the workflow's own upload name for attempts 1 and 2, keeps the highest artifact id per name as the action does, with run 47627956986's ids, and reads the result back with `load_all`.
- Artifact 15980379473 holds `patch_guards_automation.attempt2.json`: status `pass`, attempt 2.

**What misled.** The issue read the cause as both artifacts being extracted into one directory with the last one winning; the log shows the second one was never downloaded. e9c0728d rested on the same reading, and its test (`test_a_rerun_job_result_replaces_the_first_attempts`) writes both files into one directory, which CI never does, so it passed on the broken workflow. The artifact list in the Summary job's own log settled it; I read `filterLatest` from the toolkit's `main`, not from the version bundled in the pinned action.

**Known limit.** `load_all` compares attempts across the carried run's results and this run's, so a carried `sundial.attempt2.json` outranks this run's own `sundial.json`. Not changed here.


## #580: a goapi identity listed no media devices

**Resolved by:** #580. **Found by:** reading `set_media_devices_defaults` in `python/src/camoufox/fingerprints.py` against goapi (part of #596); the launch conformance gate (#579) listed all ten `config:mediaDevices:*` keys as differing in every compared scenario.

**Symptom.** `navigator.mediaDevices.enumerateDevices()` on a goapi identity lists nothing, because no `mediaDevices:` key reaches the browser. A desktop with no microphone, camera or speaker is a headless tell.

**Root cause.** `goapi/pkg/config/config.go` declares the `mediaDevices:` keys, but `Generate` never set them. Python draws them for every identity whose caller set no `mediaDevices:` key.

**Fix.** `media-devices.json` is embedded under the existing drift test. `drawMediaDevices` ports `draw_media_devices`, with the same draw order and the same `hw-N` groups. It draws from `Random(identity_seed)`, the seed the fonts and voices use, so the devices match Python's for the same identity. The OS comes from `navigator.platform`, as in Python. A caller's `mediaDevices:` key skips the draw. The config's named list fields drop an empty list, which Python writes as `[]`, so an empty list goes through `Extra`.

**Evidence.**
- `TestAnIdentityHasMediaDevices` failed on the base commit (`the identity has no media devices: enabled <nil>, speakers <nil>`) and passes with the fix.
- `TestMediaDevicesMatchPython` checks five draws, Windows, macOS and Linux, against the config pythonlib prints. One of them has no camera and so empty lists.
- The Linux conformance replay (Tests run 47638103822) matches all ten `config:mediaDevices:*` keys in 37 of the 39 compared scenarios, where they differed in all 38 that draw devices before. The other two differ in a seed input, as the fonts do: `headful_display_clamp`'s screen (#611) and `config_float_int`'s `screen.width: 1920.0` (#614).

**What misled.** Nothing: the config keys existed, so the gap only showed against Python.


## #597: a pinned goapi identity drew other fonts and voices on every launch

**Resolved by:** #597. **Found by:** reading `identity_seed` in `python/src/camoufox/fingerprints.py` against goapi (part of #596); the launch conformance gate (#579) listed `config:fonts` as differing in 36 of 39 compared scenarios.

**Symptom.** Launching the same preset or fingerprint twice gives two font lists and two voice lists. A page that keeps cookies across launches sees the device's fonts and voices change under an otherwise identical identity, which reads as a spoofed browser (daijro/camoufox#442).

**Root cause.** `Generate` in `goapi/pkg/fingerprint/generator.go` drew fonts (`randomFontSubset`) and voices (`RandomVoices`, `SpeechdGridFor`) from the launch-wide `*rand.Rand`, which is fresh per launch. Python draws them from `Random(identity_seed(config, salt))`, a pure function of the presented identity and a salt taken from whatever pinned it.

**Fix.**
- `goapi/internal/pyrandom` ports CPython's `random.Random`: the Mersenne Twister seeded as `random.seed(int)` seeds it, plus `random`, `_randbelow` and `sample`.
- `IdentitySalt` and `IdentitySeed` port `identity_salt` and `identity_seed`. The salt hashes the pinned value as orjson writes it, so a pinned identity gets the same salt as in Python.
- The font and voice draws take the seed. Two places consumed no draw where Python consumes one: an a-la-carte unit without `sizes`, in both the font and the voice draw. They now consume it.
- An identity nothing pins is salted from the launch's `Rand`, so `WithRand` still reproduces a launch.

The alternative was a Go generator seeded from the identity. It is stable per identity, but it draws other lists than Python, so the gate could never check the draws and a caller moving between launchers would change devices.

**Evidence.**
- `pinned_identity_test.go`: on the base commit `TestAPinnedIdentityKeepsItsFontsAndVoices` failed (`windows: launch 1 of the same preset drew other fonts or voices`); with the fix it passes.
- `pyrandom_test.go` and `identity_test.go` check the port against values CPython 3.12 and pythonlib print.
- The Linux conformance replay matches Python's fonts in 37 of the 39 compared scenarios and its voices in 38, where 36 font lists differed before. The rest differ in a seed input: `headful_display_clamp`'s screen (#611) and `config_float_int`'s `screen.width: 1920.0`, which Python hashes as `"1920.0"` and `config.Config` holds as an integer (#614).

**What misled.** goapi's font draw already followed Python's steps and data, so the lists looked plausible and only differed draw by draw; nothing short of comparing against Python's exact draw shows it.

**Known limit.** JSON decoding makes every number a `float64`, so a Python float such as `2.0` in a pinned value salts as the int `2` unless the caller decodes with `UseNumber`.


## #610 (core count): goapi reported a drawn core count, not the host's

**Resolved by:** #610 (the `navigator.hardwareConcurrency` part; `cpu:arch`, `cpu:manufacturer`, `general.cpu_identity` and `cpu=` came later, and `pin_cpu_cores=` in #659). **Found by:** the launch conformance gate (#579), which listed `config:navigator.hardwareConcurrency` as differing from Python in 36 of 39 compared scenarios.

**Symptom.** A goapi identity reports the core count of the preset or fingerprint it drew (12 on one seed, 2 on another) while the browser runs on all of the host's cores, so a page that times parallel workers measures a count other than the one reported.

**Root cause.** `applyPreset` in `goapi/pkg/fingerprint/generator.go` copies the preset's `hardwareConcurrency` and nothing replaces it. Python replaces it in `fix_hardware_concurrency` (`python/src/camoufox/fingerprints.py`) with the host's count snapped down into `plausibleCoreCounts`, unless the caller set a `navigator.` key.

**Fix.** `Generate` takes the host's count (`Options.HostCPUs`, which `planLaunch` fills from `runtime.NumCPU`, which honours the affinity mask as `os.sched_getaffinity` does) and writes it snapped down, unless the caller set a `navigator.` key. This ported Python's unpinned branch only. #659 ported the rest: `WithPinCPUCores` keeps the drawn count, and as Python does with the option off too, the browser is pinned to any reported count below the usable cores. A 64-core host, which reported 32 and ran on 64, now runs on 32. The conformance replay pins the host's count to the generator's recorded one through the package variable `hostCPUCount`.

**Evidence.** `cores_test.go`: before the change `TestTheCoreCountIsTheHostsSnappedDown` failed (`host 1 cores, draw 0: hardwareConcurrency = 12, want 4`); after it, it passes for hosts of 1, 3, 16, 26 and 64 cores, and a caller's `navigator.` key keeps the drawn count. The conformance replay no longer differs on the key, and its entry is removed from `ci/conformance-diffs.yml`.

**What misled.** Nothing fails: the drawn count is a real preset's, so the identity looks coherent until a page measures the cores.


## #605: goapi never set `navigator.appVersion`, so a cross-OS identity reported the host's

**Resolved by:** #605. **Found by:** reading `python/src/camoufox/fingerprints.py` `_set_app_version` against goapi (part of #596).

**Symptom.** A goapi identity whose OS differs from the host's reads the host's `navigator.appVersion` beside its own userAgent and platform (the Python docstring records a Linux preset on macOS reporting `"5.0 (Macintosh)"` beside `"Linux x86_64"`). Measured in a browser only by the CI test `TestRuntimeAppVersionFollowsUserAgent`; it was not reproduced on a local browser.

**Root cause.** `applyPreset` in `goapi/pkg/fingerprint/generator.go` sets the UA, platform and oscpu from the preset and nothing writes `Config.NavigatorAppVersion`, so the key is absent from `CAMOU_CONFIG` and Firefox falls through to the host's value.

**Fix.** `goapi/pkg/fingerprint/app_version.go` ports `_app_version_from_user_agent` and derives the value from the final UA in `Generate`, unless the caller set one. Deriving from the UA rather than the platform keeps the `X11; Ubuntu` distro token.

**Evidence.** `app_version_test.go` against a stub returning "": `TestAppVersionFromUserAgent` and `TestGenerateSetsAppVersionFromUserAgent` failed (`appVersion "", want ""` from the UA `Mozilla/5.0 (X11; Linux x86_64; rv:143.0) ...`); with the port, all three tests pass.

**What misled.** Nothing in goapi fails when the key is missing: the launch succeeds and every other identity value is coherent, so only a page reading `appVersion` beside the UA sees it.


## #576, #577, #578: geolocation delivered over a deny, read "prompt" for a context's own position, and let the launch position into a watch

**Resolved by:** #576, #577, #578. **Found by:** the "Not covered" list of #573, by reading.

**Symptom.** With a launch position (`geolocation:latitude` and `geolocation:longitude`) or a context's own (Playwright's `geolocation`):

- #578: a page whose `permissions.query` read "denied" still received the launch position, both for a context grant that omitted `geolocation` and for `permissions.default.geo=2`.
- #576: on a host whose OS denies location, a context with its own position and a grant read "prompt", while the position was delivered.
- #577: filed as the launch position beating a context's own. In the ordinary order the context wins. It did not when the page held `navigator.geolocation` before the position was set: a watch answered the context's position once and the launch position after it.

**Root cause.**

- #578: `Geolocation::RegisterRequestWithPrompt` (`geolocation-spoofing.patch`) posted `DelayedTaskType::Allow` for a launch position before anything read the permission.
- #576: `PermissionStatusSink::ComputeSystemState` asks the parent for the OS location permission, and the parent's answer knows nothing about an override. The override is `BrowsingContext::mGeolocationServiceOverride`, a plain member that Juggler sets in the content process. Delivery already skipped the OS permission for an override (#404).
- #577: `Geolocation::Init` registers the object with the service that exists then, the shared one, and setting an override moves no locator. `Allow()` serves the context's cached position, and the watch then starts a provider in the parent, whose updates reach the shared service's locators (by reading).

**Fix.** All in `geolocation-spoofing.patch`; Juggler is unchanged.

- #578: with a launch position, a request is refused when `GetPermissionForPermissionsAPI("geo")` answers deny, which is what `permissions.query` reads. Only an explicit deny refuses, so a launch with only `CAMOU_CONFIG`, where the permission is unset, keeps its position. Removing the early allow was rejected: that launch would then prompt, and nothing answers a prompt under automation. Settled in `only-a-deny-refuses-a-launch-position` (`ci/tribal-rules.yml`).
  - Consequence: Playwright writes a deny for every permission a grant leaves out, so a context granted only `["notifications"]` no longer gets a launch position.
- #576: `ComputeSystemState` answers granted for a tab whose top browsing context has a position override, and `SystemPermissionChangedOnMainThread` ignores an OS change for that tab.
- #577: `Geolocation::NotifyAllowedRequest` moves the `Geolocation` object to the service current at that moment before it appends the request.

**Evidence.** The tests are in `goapi/geolocation_browser_test.go`.

- Red, the tests alone at 0371f071:
  - Linux, Tests run 47536764065: 284 passed, 2 failed. `TestPositionSetAfterLoadWinsInWatch`: `answered ["35.68,139.69,77" "52.52,13.4,11" "52.52,13.4,11" "52.52,13.4,11" "52.52,13.4,11"], want only "35.68,139.69,77"`. `TestDenyRefusesLaunchPosition`, for both forms of deny: `position = "52.52,13.4,11", want "error 1"`.
  - Windows, e2e run 47539802628 on browser build 47484131923 (`fix/572-geo-os-permission` at f1c2a075; no browser input differs from 0371f071): 283 passed, 3 failed. The same two, and `TestContextPositionGrantedWhereOSDenies`: its control, a granted context without a position, reads "prompt", so the runner denies location, and the context with its own position reads `permissions.query = "prompt", want "granted"`.
- Green with the fix at 7ae964eb:
  - Linux, Tests run 47540790696, which built the patched browser: 290 passed, 0 failed.
  - Windows, e2e run 47563560448 on browser build 47553741930, with the tests at 20ac89af (a merge of main that changes no browser input): 295 passed, 0 failed. The control still reads "prompt" in that run, and the context with its own position passes.
  - The green runs collect more tests than the red ones because of the merges from main: four for #600 in both, and five for #571 on Windows.
- `TestContextPositionWinsOverLaunchPosition` passed before and after. It is the measurement that narrowed #577, and its control, not a reproduction.
- `TestContextPositionGrantedWhereOSDenies` also passes on Linux without the fix: Linux has no OS location permission.

**What misled the investigation.**

- #577 was filed from reading the patched `nsGeoPositionCoords` getters, which return the launch keys whenever they are set. A context's position does not pass through them: Juggler hands `setGeolocationServiceOverride` a plain JavaScript object, and the page's coordinates call that object's getters (by reading, and the control test).
- #578's early allow sits above `CheckPromptPrefs()`, but moving it below would have refused nothing: that function reads only the testing prefs (by reading).

**Not covered**, all by reading:

- A watch already running when a position is first set stays on the earlier service until another request is allowed on the same `navigator.geolocation`.
- A `PermissionStatus` the page created before a later `set_geolocation` keeps its state.
- A service or shared worker without an ancestor window reads the OS permission as before.
- The override lives in the top document's process. Juggler kept cross-site iframes in that process until #788 (`fission.webContentIsolationStrategy=0`, set in `browser/additions/juggler/components/Juggler.js`); with that pref changed, an out-of-process iframe gets neither the context's position nor its granted state. Since #788 the pref keeps Firefox's value and `content/main.js` runs for every local root, so the iframe's own process sets the override too (`TestContextPositionReachesACrossSiteIframe`, [frames-and-processes.md](frames-and-processes.md)).

## #571: a headful goapi window was not bounded by the host's monitor

**Resolved by:** #571 (part of #549). **Found by:** the spec review of #569.

**Symptom.** By reading, then by the tests below. A headful goapi launch kept a preset screen and window larger than the monitor, so `CamoufoxWindow.sys.mjs` sized the real window past its edge, and nothing refused a pinned window that could not fit (daijro/camoufox#499, #514). A window the caller pinned was also shrunk to the preset's screen: 2000x1000 became 1360x692.

**Root cause.** Python measures the host display (`get_screen_cons`, and `visible_height` on macOS), clamps to it (`clamp_screen_to_display`, `clamp_window_dimensions`, divided by `_physical_scale`), and raises `ValueError` for a window that needs more pixels than the monitor has. goapi had no display to bound by. `applyWindow` (follow_baseline_protection and the window fit) also ran when the caller had set a `screen.*` or `window.*` key, where Python skips that whole block (`_user_set_screen_window`).

**Fix.** goapi took the display from the caller and did not measure it; #611 reversed that, and `goapi-measures-the-host-display` in `ci/tribal-rules.yml` is the decision now.
- `WithDisplay(Display{Width, Height, VisibleHeight})` names the monitor in the pixels the host reports.
- On a headful launch with no virtual display, a drawn screen is clamped to the monitor and the window follows it. The outer height is held to `VisibleHeight`. Each bound is divided by `physicalScale`, which is 1 off Linux.
- `checkWindowFits` refuses a window that needs more pixels than the monitor has, or more height than it shows. It uses Python's message after goapi's `camoufox:` prefix.
- With a caller's `screen.*` or `window.*` key, nothing is resized, as in Python. The available screen and `maxTouchPoints` stay the preset's, as Python's preset path leaves them. A missing outer size is still filled from the available screen. Without it, a caller who sets only `window.devicePixelRatio` would get the browser's own 1280x1040 window, checked by nothing.

One divergence from Python. `physicalScale` takes the caller's `layout.css.devPixelsPerPx` first, for the clamp as well as for the refusal. Python's clamp calls `_physical_scale(config)` without the prefs, so on a Linux host with that pref and no ratio, Python clamps at scale 1 and then refuses a window it drew. The pref is the scale the page renders at (`utils.py`'s own comment on the zoomed-ratio repair). The ratio is read at six significant digits, as Python reads it back from its `f"{ratio:g}"` pref.

**Evidence.**
- `TestHeadfulScreenFitsTheDisplay`: 30 seeded headful draws on a 1366x768 display all fit. The control is the same seeds with no display named, and headless; those draws exceed it.
- `TestHeadfulWindowFitsTheVisibleHeight`: macOS draws stay within a 790 px visible frame. The same draws without a visible height exceed it.
- `TestPinnedWindowThatDoesNotFitFailsTheLaunch`:
  - a pinned window that is too wide, and one taller than the visible frame, fail the launch and keep their size;
  - a caller who sets only the ratio gets the preset's window, refused by an 800 px monitor;
  - the same window launches headless.
- `TestPhysicalScale` and `TestDisplayAtScaleTwo` cover the bounds and the refusal at a scale of 2.
  - Red with the tests alone, locally: `draw 0: screen 1707x960, window 1707x912 on a 1366x768 display`, `draw 0: window height 974, more than the 790 visible`, `too wide: Launch error = camoufox: start: fork/exec ...: exec format error, want "window.outerWidth 2000 at display scale 1 needs 2000 pixels, but this monitor has 1920"`, and `too wide: the pinned 2000x1000 window became 1360x692`.
  - Green with the fix: the PR's Tests run.

**What misled the investigation.** The first version of the pinned-window test checked only that the width was non-zero, so it could not see `applyWindow` shrink the window. Comparing the exact pinned size exposed it. A later review found that skipping `applyWindow` left a ratio-only caller with no window size at all.

## #600: goapi geoip without a proxy kept IPv6 that geolocates elsewhere

**Resolved by:** #600 (part of #549). **Found by:** porting the no-proxy geoip path for #564.

**Symptom.** By reading, then by the test below: since #564, goapi's `WithGeoIP(true)` with no proxy draws the identity from the host's public IPv4 address. A site that has an IPv6 address still saw the host's IPv6 address, which can geolocate elsewhere, for example behind a VPN that tunnels only IPv4.

**Root cause.** Python follows the lookup with `_keeps_ipv6` (`utils.py`). On a no-proxy IPv4 identity it sets `network:ipv4Only` unless the host's public IPv6 address (`ip.py` `public_ipv6`) geolocates to the same timezone and `locale:region`, and it warns `ipv6_elsewhere` when that address is elsewhere. goapi had no counterpart, although `config.NetworkIPv4Only` exists.

**Fix.** `keepsIPv6` ports it.
- `proxy.PublicIPv6` asks `https://api6.ipify.org` and then `https://v6.ident.me`, as `public_ipv6` does. It runs once per process with a 5 s timeout, as Python's `lru_cache` and `DIRECT_IP_TIMEOUT` make it.
- `proxy.ResolveIP` geolocates the answer through ip-api.com.
- The two addresses agree when timezone and country match. Python compares `locale:region`, which `SELECTOR.from_region` builds from the IP's country code; every entry of `territory-locales.json` has its region equal to its country.
- A no-proxy IPv4 identity runs IPv4-only otherwise, as in Python. When the host's IPv6 address is elsewhere, or ip-api.com cannot place it (`proxy.ErrUnknownLocation`, Python's `UnknownIPLocation`), goapi also prints Python's `ipv6_elsewhere` warning.
- A lookup that fails over the network fails the launch, as the IPv4 lookup does. Python's location lookup is a local database and cannot fail that way.
- The location lookup is the package variable `hostIPv6Location`. In goapi's tests it panics unless a test replaces it, so no test reaches the public hosts.

Python's `locale:region` lookup raises `UnknownTerritory` for a country without locale data. goapi compares the country codes regardless, but its IPv4 lookup has already failed the launch for such a country (#551).

**Evidence.**
- `TestKeepsIPv6` covers six cases:
  - no IPv6;
  - the same place (country codes compared without case);
  - another timezone in the same country;
  - the same timezone in another country;
  - an address ip-api.com cannot place;
  - each case's warning, read from a buffer.
- `TestGeoIPWithoutAProxyDropsIPv6ThatGeolocatesElsewhere` checks `network:ipv4Only` through `Launch` for no IPv6, IPv6 in the same place, and IPv6 elsewhere.
- `TestGeoIPFailedIPv6LookupFailsTheLaunch` checks that a failed lookup fails the launch.
- `TestGeoIPIPv6CheckOnlyWithoutAProxyAndForIPv4` is the control. Behind a proxy, for an identity drawn from an IPv6 address, and when the lookup returns no IP, no IPv6 lookup is made.
  - Red with the tests alone, locally, among them: `no IPv6: 0 IPv6 lookups, want 1`, `no IPv6: network:ipv4Only false, want true`, and the failed lookup's `Launch error = camoufox: start: ... want the IPv6 lookup's`.
  - Green with the fix: the PR's Tests run.
- `proxy.PublicIPv6` and `proxy.ResolveIP` reach fixed public endpoints, so no test calls them.

**What misled the investigation.** Nothing. The behaviour was left out of #564 on purpose, to keep that PR to one condition.

## #564: goapi geoip without a proxy did nothing

**Resolved by:** #564 (part of #549). **Found by:** the spec review of #551's PR.

**Symptom.** By reading, then by the test below: `WithGeoIP(true)` without `WithProxy` left the host's timezone, no position, no WebRTC IP and no drawn locale. No warning was printed either, because `leakWarnings` warns only when a proxy is set. Python's `geoip=True` with no proxy takes all of them from the host's own public IP.

**Root cause.** `launch` resolved geo only under `lc.geoIPEnabled && lc.proxy != nil`. `proxy.Resolve` already handled a nil proxy with a direct client, so nothing else was in the way.

**Fix.** The gate is `lc.geoIPEnabled` alone. With no proxy, `proxy.Resolve` queries ip-api.com over the host's own connection, where `utils.py` calls `public_ip()` (a different service; goapi's proxy path already used ip-api.com). A lookup that fails now fails the launch, as Python raises `InvalidIP`. The lookup is a package variable, `geoLookup`, so the test replaces it and needs no network.

Not ported: Python's `_keeps_ipv6`, which on this path sets `network:ipv4Only` unless the host's public IPv6 address geolocates where the IPv4 identity does (#600).

**Evidence.**
- `TestGeoIPWithoutAProxyUsesTheHostsConnection` launches a build that cannot start, with a replaced lookup. It checks that geoip with no proxy makes one lookup with no proxy and fills the timezone, WebRTC IPv4, locale region and latitude from it. With geoip off, the control makes no lookup.
  - Red with the tests alone, locally: `geoip on, no proxy: 0 lookups, want 1`.
  - Green with the fix: the PR's Tests run.

**What misled the investigation.** Nothing; the gate was one condition. The only test that set `WithGeoIP(true)` also set a proxy (`geo_locale_browser_test.go`), so the no-proxy path had never run.

## #570: goapi drew presets from the pre-v150 bundle

**Resolved by:** #570 (part of #549). **Found by:** porting the devicePixelRatio pref for #552 (#569).

**Symptom.** By reading, then by the tests below: for this fork's Firefox 159, goapi drew every identity from `fingerprint-presets.json` (113 presets), while the Python launcher draws from `fingerprint-presets-v150.json` (285: 58 macOS, 168 Windows, 59 Linux). None of the original bundle's presets is in the v150 one as recorded, and 13 of its macOS, 48 Windows and 10 Linux presets match no v150 preset even by GPU, screen size and core count. A headless goapi launch also kept a screen recorded on a scaled display, such as a macOS preset's 1512x982 at a ratio of 2, which headless Firefox reports at a ratio of 1: a size no device ships at 1x.

**Root cause.** `goapi/pkg/fingerprint/data.go` embedded only the original bundle; #185 picked it to stop goapi drawing presets pythonlib had removed, and nothing compared it with `_select_presets_file` (`PRESETS_V150_MIN_FF = 149`). `resample_screen_for_dpr1` had no goapi counterpart, and needs the v150 bundle, the only one with screens recorded at a ratio of 1.

**Fix.** goapi embeds both bundles and picks one by the launched build's version, as `_select_presets_file` does; the version comes from the build since #574. A headless launch whose caller set no `screen.*` or `window.*` key (utils.py's `_user_set_screen_window`, named fields and `Extra` alike) swaps a preset screen recorded at a ratio more than 0.02 from 1 for one the same bundle and OS record at 1, before the available screen and the window are derived from it. The swap draws from its own stream, split off whether or not it is used, so a seeded identity draws the same fonts and voices headless and headful, as Python's separately seeded `Random` does. A drift test keeps the v150 copy byte-identical to pythonlib's, and the preset coherence test covers both bundles.

Not ported: `_webgl_samplable`, which drops a preset whose GPU fpgen never recorded. goapi has no fpgen; all 21 OS and GPU pairs the v150 bundle names (17 renderers) are recorded (`python/tests/test_shipped_data.py` asserts it for both bundles), so it drops none today (#553 measured this). Python's portrait and tiny-screen repair (`screen_is_implausible`) has no counterpart either; neither bundle has such a screen.

**Evidence.**
- `TestPresetsComeFromTheBundleForTheBuildsVersion` launches fake builds at Firefox 159, 149 and 148 and checks every draw against the bundle pythonlib picks. `TestHeadlessDrawsAScreenRecordedAtRatioOne` checks that headless draws on all three OSes have a screen recorded at 1, with the available screen following it. `TestRatioOneSwapLeavesHeadfulAndCallerScreens` checks that headful draws keep their preset's screen, at least one of them scaled, and that a caller's screen size, window width, available width or `Extra` screen key keeps the drawn screen over 20 seeded headless draws each.
  - Red with the tests alone, locally: `Firefox 159.0, windows draw 0: Win32|ANGLE (Intel, Intel(R) HD Graphics Direct3D11 vs_5_0 ps_5_0), or similar|1707x1067|24 is not a preset of fingerprint-presets-v150.json`, `windows headless draw 1: screen 1696x954 was not recorded at a devicePixelRatio of 1`, and `headful draw 0: MacIntel|Apple M1, or similar|1512x982|14 is not a v150 macOS preset with its own screen`.
  - The caller controls go red when the fix checks only the screen size, as its first version did: `window only, headless draw 0: screen 1024x768 was swapped`.
  - Green with the fix: the PR's Tests run.

**What misled the investigation.** #552's plan read the presets' `devicePixelRatio` as a value to claim; Python only uses it to decide the headless swap (#569's entry). The issue's "15 / 60 / 37 screens recorded at 1" counts presets at exactly 1; within Python's 0.02 tolerance Windows has 61 (one is at 1.01695). The swap draws among those presets, so a size several of them share is drawn more often; they hold 12, 20 and 10 distinct sizes.

## #574: goapi claimed the preset's recorded Firefox version

**Resolved by:** #574 (part of #549). **Found by:** reading goapi's preset path for #570, which needs the browser's version to choose the preset bundle.

**Symptom.** A goapi launch without `WithFirefoxVersion` claimed the Firefox version its preset was recorded on: `Firefox/148.0` for 72 of the 113 embedded presets, and as low as `Firefox/119.0`. The browser was 159. The config value reaches both `navigator.userAgent` (`navigator-spoofing.patch`) and the HTTP `User-Agent` header (`network-patches.patch`), so a page saw an older Firefox than the engine it could feature-test.

**Root cause.** `fingerprint.Generate` patches the version into the preset's user agent only when `Options.FirefoxVersion` is set, and `launch` filled that only from `WithFirefoxVersion`. Python reads the version of the build it launches (`utils.py` `resolve_verstr`, from `application.ini` beside the executable or in a macOS bundle's `Contents/Resources`), and so does the TypeScript launcher.

**Fix.** `buildFirefoxVersion` reads `Version=` from the launched build's `application.ini` with the same lookup, and the launch fails when the file is missing or names no version, as Python raises. `WithFirefoxVersion` still overrides it, and prints Python's `ff_version` leak warning. The executable path is now resolved before the identity is drawn, since the version comes from it.

**Evidence.**
- `TestIdentityClaimsTheBuildsFirefoxVersion` launches fake builds (an empty executable beside an `application.ini`, and a macOS app bundle) and checks the drawn user agent. `TestBuildWithoutAVersionFailsTheLaunch` covers a build with no `application.ini` and one without a `Version` line. `TestFirefoxVersionOptionOverridesTheBuild` is the control.
  - Red with the tests alone, locally: `userAgent "... rv:139.0) Gecko/20100101 Firefox/139.0", want Firefox/159.0 and rv:159.0`, and `Launch error = camoufox: start: fork/exec ...: exec format error, want one naming application.ini`.
- `TestUserAgentClaimsTheBrowsersFirefoxVersion` launches the real browser with default options and compares `navigator.userAgent` against `Browser.getInfo`'s version (`"Firefox/" + AppConstants.MOZ_APP_VERSION_DISPLAY`, which the config cannot reach).
  - Red, with the tests alone, in the goapi gate (Tests run 47495559181): `navigator.userAgent "... rv:148.0) Gecko/20100101 Firefox/148.0", want Firefox/159.0 (getInfo version "Firefox/159.0-beta.35")`.
  - Green with the fix: the PR's next Tests run.

**What misled the investigation.** Nothing in goapi's own tests launched with default options and read the version: the one test that drew a user agent passed `FirefoxVersion: "134"`. #570 described only the preset bundle, but its fix depends on this one, because the v150 bundle's user agents say `Firefox/150` and would still be wrong on 159.

## #572: a config position reached no page on a host that denies location

**Resolved by:** #573. **Found by:** the goapi gate on the hosted Windows e2e leg.

**Symptom.** On a hosted Windows runner, a browser launched with `geolocation:latitude` and `geolocation:longitude` answered `permissions.query({name: "geolocation"})` with "prompt", where Linux answered "granted", and the page's `getCurrentPosition` never got the position.

**Root cause.** `geolocation-spoofing.patch` allowed the request in `RegisterRequestWithPrompt`, and Firefox also reads the OS location permission around it. All of those reads go through `Geolocation::GetLocationOSPermission`, which answered from the platform. On Windows that is the location consent, which is `Deny` machine-wide on the runner, and Linux always answers `NoPrompt`. With any other answer (`FIREFOX_159_0_RELEASE`):
- `PermissionStatus::State()` reports the OS state ("prompt") instead of the browser's "granted";
- an allowed request goes to `ReallowWithSystemPermissionOrCancel`, which asks the user for the system's permission and delivers nothing until the OS grants it.

**Fix.** `GetLocationOSPermission` answers `NoPrompt` when the config sets both coordinates, through the predicate (`CamouHasConfigPosition`) that already allowed the request. The query, the content-process and parent-process requests and the system-permission observer all read that function. Without a config position the browser behaves as stock.

Rejected: launcher prefs. `dom.permissions.testing.enabled` makes the query read "granted" and delivers nothing. `geo.prompt.open_system_prefs=false` delivers, but it turns only `GeckoWillPromptUser` into `NoPrompt`, so a host that answers `SystemWillPromptUser` would stay broken. Either one would also have to be set by all three launchers.

**Evidence.**
- Red: e2e runs 47290664476 and 47298198390 (the query read "prompt").
- Diagnostic run 47471952759, on main's Windows build with the runner's location consent `Deny`: with a config position the query read "prompt" and no position arrived. With `dom.permissions.testing.enabled` the query read "granted" and still no position arrived. With `geo.prompt.open_system_prefs=false` the query read "granted" and the position arrived after 39 ms.
- `TestConfigPrefsReachThePageAndTheServer` now also loads a page whose own script calls `getCurrentPosition`, and expects "52.52,13.4". Linux always answers `NoPrompt`, so only a host that does not can fail on this bug.
- Red, that test against the same unfixed build (run 47473760249): `permissions.query({name: "geolocation"}) = "prompt", want "granted"` and `the page wrote no answer to getCurrentPosition: camoufox: WaitFor: timed out after 20s`. Of the compiled inputs, that build and the fix differ only in `geolocation-spoofing.patch`.
- Green: that test on a Windows build of the fix (run 47484131923), in the full Windows e2e leg (run 47494134224, job 145593338873): `--- PASS: TestConfigPrefsReachThePageAndTheServer (2.87s)`, and `[goapi_browser] 271 passed, 0 failed, 0 skipped`. The job ran on the same runner image as run 47473760249 (windows-2025-vs2026 20261129.326.1), whose registry dump read location consent `Deny`; the green job does not dump the registry. On Linux, Tests run 47474385475 (job 145561511069) passes it too.
- By reading, not measured: hosts that answer `SystemWillPromptUser`, and macOS with location denied.

**What misled the investigation.** #552's entry for the geolocation pref says the browser delivered the position while the query read "prompt". That was by reading, and on a host that denies location nothing was delivered. In the diagnostic runs without a delivered position, the page's own 15 s timer did not fire either; why is not established.

## #552: a devicePixelRatio set through goapi reached the getter but not the rendering scale

**Resolved by:** #552 (part of #549). **Found by:** #552's per-pref comparison of `utils.py` with goapi.

**Symptom.** A goapi launch with `window.devicePixelRatio` in its config reported that ratio from `devicePixelRatio`, while the page rendered at the host's scale. `matchMedia('(resolution)')` and the CSS geometry followed the host, so a page could read two ratios. Measured headless on Linux: with a ratio of 2, `devicePixelRatio` was 2 and `(resolution: 2dppx)` did not match.

**Root cause.** `utils.py` (around line 2201) sets `layout.css.devPixelsPerPx` from `window.devicePixelRatio`, keeping a caller's value (daijro/camoufox#933). `launchPrefs` did not.

**Fix.** `setDisplayScale` sets the pref when the config has a non-zero ratio, keeping a caller's pref. The value is a string formatted as Python's `f"{ratio:g}"` (six significant digits), because camoufox.cfg applies no fractional number.

Not ported: Python's headful fit. It divides the display clamps by the rendering scale (`_physical_scale`) and raises when a pinned window at that scale would not fit the monitor. Both need the host display's size, which goapi does not probe, so a headful goapi window at a large ratio can run past the monitor's edge with no error (#571).

**Evidence.**
- `TestDisplayScaleFollowsTheClaimedRatio` covers ratios 2.5, 1 and 1.0909…, no ratio, and a caller's pref.
- `TestClaimedPixelRatioIsTheRenderingScale` launches headless with a ratio of 2 and reads `[devicePixelRatio, matchMedia('(resolution: 2dppx)').matches]`. Headless on Linux renders at 1 (the red run below), so there the media query is the half the pref decides. On a host whose headless scale is already 2, the test would pass without the fix.
  - Red, with the tests alone, in the goapi gate (Tests run 47287952531): `[devicePixelRatio, (resolution: 2dppx)] = [2 false], want [2 true]`, and the unit test's `layout.css.devPixelsPerPx <nil>, want "2.5"`.
  - Green with the fix: the PR's next Tests run.

**What misled the investigation.** #552's plan said to map the presets' `screen.devicePixelRatio` into `window.devicePixelRatio`. Python never does that. At launch, a preset's ratio only decides, in a headless launch, whether `resample_screen_for_dpr1` swaps the screen for one recorded at a ratio of 1, and it draws that screen from the v150 bundle. goapi embeds the pre-v150 bundle, which has no such screen, so the resample would change nothing there (#570). Python's other use of it, `device_scale_factor` for a `NewContext` drawn from a preset (`fingerprints.py`, `generate_context_fingerprint`), had no goapi counterpart then: goapi's `NewContext` took no identity until #583.

## #552: goapi left the scrollbars and the wheel to the host

**Resolved by:** #552 (part of #549). **Found by:** #552's per-pref comparison of `utils.py` with goapi.

**Symptom.** By reading, not measured through goapi before the fix:
- A goapi browser drew whatever scrollbars its host and headless mode chose, not its identity's:
  - On a Linux host, headless reports classic ones (`utils.py`'s note), so a Windows 11, macOS or Linux identity showed a gutter where stock shows none.
  - On a macOS host, headless draws overlay ones, so a Windows 10 identity showed none where stock Windows 10 shows 17 px. This was measured; see Evidence.
- The wheel doubled its lines on a macOS identity running on another host, where stock macOS Firefox never does.

Since #566, every goapi Windows identity on another host also got Windows 10's scrollbar style (4), because the style follows an overlay pref nothing set. It showed as classic scrollbars where the host drew classic ones.

**Root cause.** `utils.py` sets two prefs on every launch, keeping a caller's value:
- `ui.useOverlayScrollbars`: 1, or 0 for a Windows font draw without a `windows11MarkerFonts` family;
- `mousewheel.system_scroll_override.enabled`: true except on macOS.

`launchPrefs` set neither.

**Fix.** `setLookAndFeel` sets both before `setWindowsIdentity` reads the overlay pref. `fingerprint.PresentsWindows11` reads the markers from the drift-tested `launcher-constants.json`, with Python's rule: a marker in the list, or an empty list. `setDefault` is now the one set-if-unset helper of the setters #552 added.

**Evidence.**
- `TestLookAndFeelFollowsTheClaimedOS` covers a Windows 11 draw, a Windows 10 draw, an empty list, macOS, Linux and a caller's values. Before the fix it only failed to build.
- `TestLaunchPrefsPairTheScrollbarsWithTheFontDraw` checks the pairing through `launchPrefs`: style 5 for a Windows 11 list, 4 for a Windows 10 one, none on a Windows host. Swapping the two setters' order fails it (`fonts [Arial Segoe UI Variable]: scrollbar style 4, want 5`).
- `TestWindowsScrollbarsFollowTheFontDraw` launches two Windows identities whose font lists differ only in `Segoe UI Variable`. It expects a 0 px gutter for the Windows 11 list and 17 px for the Windows 10 one.
  - Without the pref, the host decides both arms alike, so one arm fails on each host.
  - Measured on a macOS host, with an installed 158.0.1-beta.34 build, during review: with the `setLookAndFeel` call removed, the Windows 10 arm failed (`scrollbar gutter 0 px, want 17`) and the Windows 11 arm passed. With the call, both passed.
  - On a Linux host the Windows 11 arm is the one that fails without the fix: read from `utils.py`'s note, not measured.
  - The test runs in the goapi gate.

**What misled the investigation.** Nothing.

## #552: a goapi Windows identity on another host computed, typed and scrolled as its host

**Resolved by:** #552 (part of #549). **Found by:** #552's per-pref comparison of `utils.py` with goapi.

**Symptom.** By reading, not measured through goapi: a goapi launch with a Windows identity on a Linux or macOS host had:
- the host libm's `Math.sin/cos/tan/pow`, about 1% of inputs off in the last bit;
- the host's behaviour defaults, such as Linux's middle-click paste;
- on a Linux host, also GTK's keyboard bindings and AltGr, and the GTK theme's 12 px scrollbars;
- on a macOS host, also the host's editor caret.

Each is a measured tell in `docs/HOST-PARITY.md`.

**Root cause.** The browser fixes each of these only when told to:
- `javascript.options.use_ucrt_math` for the Math;
- `input:windowsKeyboard` for the keyboard;
- `windowsBehaviourPrefs` in `launcher-constants.json` for the defaults;
- `widget.non-native-theme.scrollbar.style` for the scrollbars.

`utils.py` sets all four for a Windows identity on another host, keeping a caller's value. goapi set none of them.

**Fix.**
- `setWindowsKeyboard` sets the config key before `CAMOU_CONFIG` is built.
- `setWindowsIdentity` sets the prefs in `launchPrefs`. It reads the behaviour prefs from goapi's drift-tested copy of `launcher-constants.json` (`fingerprint.WindowsBehaviourPrefs`). The scrollbar style follows `ui.useOverlayScrollbars`, as in Python. goapi did not set that pref until #552's next PR (the look-and-feel entry above), so until then an identity got style 4 unless the caller set it.

**Evidence.**
- `TestWindowsIdentityOnAnotherHost` and `TestWindowsScrollbarFollowsOverlay` cover the two setters. Before the fix they only failed to build. They cover:
  - Windows on Linux and on macOS: every pref and the keyboard are set;
  - a Windows host, and the other identities: nothing is set;
  - a caller's pref, scrollbar style or `input:windowsKeyboard=false`: kept;
  - each overlay value: maps to its style.
- Two mutations go red:
  - setting each pref even when the caller set it fails the first test (`general.autoScroll = true, want caller`);
  - removing the call from `launchPrefs` fails `TestLaunchPrefsCarryTheWindowsIdentity` (`use_ucrt_math = <nil> on a macos host, want true`).
- `TestWindowsIdentityComputesMathAsWindows` launches a Windows identity and runs the `windows-crt-math` guard's probe. It expects cold `Math.sin/cos/tan` bit for bit as the guard's stock-Windows reference has them. That they differ without the pref is shown by the guard's control arm, through the Python launcher, not through goapi. The test runs in the goapi gate on every host. No test reaches `setWindowsKeyboard` through `Launch`: the keyboard's effect is read only through key events, which this PR does not drive.

**What misled the investigation.** Nothing.

## #552: under goapi, a spoofed position still prompted, and DNT/GPC from the config reached neither getter nor header

**Resolved by:** #552 (part of #549). **Found by:** #552's per-pref comparison of `utils.py` with goapi.

**Symptom.** By reading, not measured:
- A goapi launch with a spoofed position (from `WithGeoIP`, or from `geolocation:latitude` and `:longitude` in the config) still answered `permissions.query({name: "geolocation"})` with "prompt", while the browser delivered the position. A page can test that pair (daijro/camoufox#769).
- `navigator.doNotTrack` and `navigator.globalPrivacyControl` set in the config left the getters and the DNT and Sec-GPC headers at stock Firefox's values.

**Root cause.** All of these read prefs. `utils.py` sets `permissions.default.geo` to 1 when both coordinates are set (keeping a caller's value). It sets `privacy.donottrackheader.enabled` and `privacy.globalprivacycontrol.enabled` from the config keys, over a caller's pref, and off when the keys are unset (daijro/camoufox#760). `launchPrefs` in `goapi/launch.go` set none of the three.

**Fix.** `setGeoPermission` and `setPrivacySignals` write them the way `utils.py` does, beside `setSearchRegion`.

**Evidence.**
- `TestPrivacySignalPrefsFollowTheConfig` and `TestGeoPermissionFollowsASpoofedPosition` cover each setter's precedence. Before the fix they only failed to build. The behavioural red is a mutation: letting a caller's DNT pref win fails the first test (`caller pref loses: got DNT true`).
- `TestLaunchPrefsCarryTheConfigPrefs` covers the wiring. With the two calls removed from `launchPrefs` it fails (`geo <nil>, DNT false, GPC <nil>; want 1, true, true`).
- `TestConfigPrefsReachThePageAndTheServer` launches the browser with a position, DNT 1 and GPC true. It expects "granted" from `permissions.query`, both getters set, and both headers at the server. The GPC getter answers from the config key itself (`navigator-spoofing.patch`), so only `Sec-GPC` proves that pref. The test runs in the goapi gate. It was not run against a browser without the fix: the answers without the prefs ("prompt", "unspecified", no headers) come from reading Firefox's defaults, not from a run.

**What misled the investigation.** Nothing.

## #551: goapi's geoip set no locale

**Resolved by:** #551 (part of #549). **Found by:** comparing `applyGeo` with the Python launcher's geoip path.

**Symptom.** By reading, not measured: a goapi browser behind a German proxy with `WithGeoIP(true)` kept the identity's locale (en-US by default) while its timezone, position and WebRTC IP said Germany. A page can read that mix.

**Root cause.** `applyGeo` in `goapi/launch.go` set the timezone, geolocation and WebRTC IP, and no locale, although `proxy.GeoInfo` carries `CountryISO`. The Python launcher draws one for the country with `locales.SELECTOR.from_region`: a language weighted by its share of the territory's population in `territoryInfo.xml`, normalized against the `language-tags` registry.

**Fix.** `python/scripts/goapi-territory-locales.py` writes, for each territory, the locales `from_region` can draw there and their probabilities, computed with `SELECTOR` and `normalize_locale` themselves. goapi embeds the output (`goapi/pkg/fingerprint/data/territory-locales.json`), and `fingerprint.TerritoryLocale` draws from it the way `numpy.random.choice` does. `applyGeo` writes the drawn language, script and region as one unit, and only when the caller set no locale field: no `locale:*` key, no `navigator.language` and no `Accept-Language` header, which the browser answers from first. Python's per-key `setdefault` can pair a caller's region with a drawn language (#557). It upper-cases the country, as `get_geolocation` does. The generator and `from_region` share `SELECTOR.territory_locale`, so the table cannot build a locale differently from the draw. A country with no data fails the launch with its name, as `from_region` does: Kosovo (#562), whose languages do not normalize, and codes with no languages.

Tried and dropped: a byte copy of `territoryInfo.xml` with a Go port of `from_region`. Whether a drawn locale is valid depends on the `language-tags` registry, which is a pip package, not a file in this repo. Kosovo fails only through it. A port would need that registry too, or a second table derived from it.

**Evidence.**
- `TestTerritoryLocaleDrawsEachEntryOverItsShare` draws at the midpoint of each entry's share in five territories and gets that entry.
- `TestTerritoryLocaleRefusesWhatFromRegionCannotDraw`: XK, ZZ, an empty code and a lowercase one fail, naming the code.
- `TestGeoIPDrawsTheLocaleFromTheCountry`, `TestGeoIPKeepsTheCallersLocale`, `TestGeoIPRefusesACountryWithNoLocale` and `TestGeoIPReadsTheCountryInAnyCase` cover `applyGeo`. The `navigator.language` case and the lower-case country were added after review and failed first (`no locale data for country "XK"`, `no locale data for country "de"`).
- None of them built before the fix.
- With the fix, drawing the first entry regardless of `r` fails the first test (`FR r=0.7147…: got fr-Latn-FR, want en-Latn-FR`). Drawing whenever `locale:language` alone is unset fails the second (the region-only caller hits `no locale data for country "XK"`).
- `ci/tests/test_goapi_territory_locales.py` regenerates the table and fails when the committed copy differs, naming the command to refresh it.
- `TestGeoIPLocaleReachesThePageAndTheServer` launches the browser behind a local proxy that answers the ip-api lookup with Korea (Germany until #686; `ko-KR` is that country's one locale). It expects that locale in `navigator.language` and at the head of `Accept-Language`; without the fix the browser reports en-US. It runs in the goapi gate, which has a browser.

**What misled the investigation.** The first plan copied `territoryInfo.xml` byte for byte, as goapi copies its other data. Kosovo showed that the XML alone does not decide which locales Python can draw.

## #559: goapi set its launch prefs only after the browser had started

**Resolved by:** #559 (part of #549). **Found by:** reading for #551, which led to `startup-prefs.py`.

**Symptom.** By reading, not measured: goapi sent every launch pref (`intl.locale.requested`, `browser.search.region`, the font and WebGPU prefs) only through Juggler's `Browser.enable`. That runs once the browser is up. `startup-prefs.py` records what this costs: on Windows `intl.locale.requested` lost the race against the parent's pre-created string bundles, and fr-FR validation messages stayed English in 3 of 4 launches. Mirror-once prefs were ignored outright. That includes the WebGPU blocklist pref that `webgpu-follows-the-claimed-device` in `ci/tribal-rules.yml` requires to go through `CAMOU_PREFS`.

**Root cause.** The Python and TypeScript launchers also pass the prefs as `CAMOU_PREFS_1..N`, which `browser/settings/camoufox.cfg` applies at startup (`utils.get_pref_env_vars`). `launch` in `goapi/launch.go` built its prefs map only after `startBrowser`, and `launchEnv` never set `CAMOU_PREFS`.

**Fix.** `launchEnv` builds the prefs (`launchPrefs`) and returns them with the environment, so `Browser.enable` sends the same map that `CAMOU_PREFS` carries. `config.PrefsEnvVars` writes ASCII-only JSON, split at the `CAMOU_CONFIG` chunk sizes (both now from `chunkEnv`), and nothing when there are no prefs. The loader quits the browser on a value it cannot set, and goapi discards the browser's stderr by default. So `PrefsEnvVars` refuses anything but a string, an integer or a boolean, and names the pref. Before, `Browser.enable` named such a pref in its own error.

**Evidence.**
- `TestLaunchEnvCarriesTheLaunchPrefs` reads the joined `CAMOU_PREFS` from the environment `launchEnv` builds and expects the prefs it returns, the caller's and the identity's locale among them.
- `TestPrefsEnvVarsChunkASCIIJSON` splits a Windows payload into chunks of at most 2047 ASCII bytes that join back into the same prefs.
- `TestPrefsEnvVarsRefuseWhatCamoufoxCfgCannotApply` failed before the type check: `0.5`, `nil` and a map went through.
- With the fix, dropping the `CAMOU_PREFS` entries from the environment fails the first test (`CAMOU_PREFS is not JSON`). Writing raw UTF-8 fails the second (`CAMOU_PREFS_1 holds non-ASCII 'ë'`).
- The goapi gate launches the real browser with the new environment, on Linux in `tests.yml` and on Windows in `e2e.yml`. That proves the loader accepts every pref goapi sets. It does not prove that a pref takes effect earlier than before: that is `startup-prefs.py`'s half, against the same loader.

**What misled the investigation.** `launchEnv`'s comment said Firefox prefs are not environment variables and go through `Browser.enable`. That was true of goapi, but not of the launchers it ports.

## #454: goapi's first NewPage waited for seconds on Windows, and sometimes past its 30 s deadline

**Resolved by:** #548 (`-silent`, the first window) and #567 (`--disable-startupcache`, the stall itself; follow-up below). **Found by:** the hosted Windows e2e goapi gate.

**Symptom.** `camoufox: newPage: context deadline exceeded` from the goapi gate on the Windows leg, now and then. The first `NewPage` of a browser took 1.3 to 2 s there where Linux took 125 ms, and some runs held one that took far longer: the longest `Browser.newPage` of a run was 22.5 s (run 46935135345), 15.6 s (47003994779), 16.7 s (47010605427), 34.5 s (47039559734, profiled), 11.4 s (47047033167, profiled), and 27.2 s in the run that failed.

**Root cause.** `Launch` started Firefox without `-silent`, so the browser opened a startup window. Playwright adds `-silent` to a non-persistent launch (`defaultArgs` in `firefox.ts`, read at v1.55.0, v1.58.0, v1.60.0 and v1.62.0), and goapi had never considered it. Every goapi browser had a page target before its first `NewPage` (58 of 58 in run 47064778585), and the first `NewPage` window then waited, in its `browser.xhtml` startup between `MozBeforeInitialXULLayout` and `DOMContentLoaded`: 1.4 to 1.9 s at the median, with the parent main thread blocked the whole time and the parent doing about 7% of the interval's CPU. The profiles of two stalled runs (47039559734 and 47047033167) show that main thread inside `StartupCache::HasEntry` for 96 to 100% of every first window over a second, and, in the five longest, a background I/O thread inside `NtWriteFile` for 91 to 100% of that wait, ending within 35 ms of the main thread resuming. That the holder is the startup cache's initial write is read from `startupcache/StartupCache.cpp` at `FIREFOX_159_0_RELEASE` (the write holds the table lock `HasEntry` takes), not observed.

**Cause by removal.** Run 47064778585 ran the gate twice in one job on one runner: arm A with a warm, read-only startup cache file whose size, mtime and sha256 were the same after the gate, arm B without. The first window took a median of 0.043 s in A (max 0.082 s, 0 of 65 over 500 ms) and 1.421 s in B (max 2.774 s, 49 of 65 over 500 ms). That shows the 1.5 s first-window cost is the initial write. The 8 to 34 s stalls are tied to the same wait only by the two profiles above: run 47064778585 did not reproduce one (B's worst `newPage` was 2.9 s).

**Fix.** `Launch` adds `-silent`, so no window opens until `NewPage`, unless the caller's `WithArgs` already holds it. It applies to a `WithUserDataDir` launch too: Playwright keeps `about:blank` for a persistent launch only because its persistent context uses the startup page, and nothing in goapi does. The visible change is that `DefaultContext().Pages()` is empty until a page is opened. Run 47080102373 tried it first, in the same job as the old launch: the first window took a median of 0.056 s (max 0.121 s) with `-silent` against 1.893 s (max 3.648 s) without, 0 of 58 against 53 of 58 over 500 ms, and all 231 tests passed. Not done, by the repository's rules: raising the 30 s deadline, retrying the call, skipping a test. A browser patch (normal I/O priority for the initial write) is not needed to remove the first-window wait; it would only matter if the write moves to a later window (see below).

**Evidence.** `TestLaunchOpensNoWindowBeforeNewPage` counts the page targets the browser attached once the first `NewPage` has returned, in every context, with no clock. Windows leg, browser build 46785051386: red on `launch.go` as `main` has it (run 47090928756, head f45e66ff), 242 passed and 1 failed of 243, with `the browser attached 2 page targets after one NewPage, want 1`; green with the fix (run 47093422442, head 0d5bbda1), 243 passed, 0 failed. The `[goapi-trace]` lines the gate prints: `Browser.newPage` median 2.07 s, p95 2.57 s, max 11.33 s over the 68 calls of the red run, and median 0.87 s, p95 1.04 s, max 2.76 s over the 68 calls of the green one; `launch` median 2.24 s against 0.46 s. A launch now pays the first window's ordinary work (about 0.4 s to open it and 0.2 s for its delayed startup) in `NewPage` instead of in `Launch`. Both runs were cancelled after the gate step, once its log could be read.

**Not shown.** Whether the initial write now lands on a later window, which would make the fix move the cost instead of removing it: only 3 browsers in the suite open a second page, and the suite's browsers are short-lived. The 8 to 34 s stalls were not seen gone, only the cost that the profiles tie them to. The Linux and macOS legs were not read. The green run's longest `newPage` was 2.76 s; it was not traced. The follow-up below answers the first of these.

**What misled the investigation.** The 1.6 s first `NewPage` was read as normal until the Linux control took 125 ms. A control stock Firefox run of the same shape was no control: stock opens a startup window too (`getTree` showed one top-level context in every launch), so its first BiDi window was a second window and could not differ between arms; runs 47074822344 and 47075895001 are partial and prove nothing. Run 47057258195's warm-cache arm was void: the browser rewrote the cache file during the gate (4852538 to 4033612 bytes), so its "0 of 58 first windows over 500 ms" was not evidence, and run 47064778585 made the file read-only and checked its hash. Profiled runs, which slow the browser, are labelled as such wherever their timings appear.

**Follow-up (#561): the write moved, so the build drops the cache.** `-silent` did not remove the stall. It now fell in the first input of a browser. `TestHumanizeBrowser` typed `"helllo world"` for `"hello world"` on the Windows leg (run 47216095176, job 144645972911, browser build 47143616601). In run 47234819473, 150 fresh browsers of that build typed the same string with the same humanizer plan: each had exactly one key call over 400 ms (median 1.8 s, max 24.7 s), while the driver's sends before it were on time. One of the 150 turned a held key into a repeat and typed `"helloo world"`. The `"helllo"` string itself was not reproduced and is not explained.

Cause by removal, run 47262820310, same build, 30 launches per arm, alternating. With a warm, read-only `MOZ_STARTUP_CACHE` file, 0 of 30 browsers had a key call over 400 ms (longest 222 ms). Without it, 29 of 30 did (median 1.7 s, max 4.9 s), and in all 29 the profile's `startupCache.8.little` reached its final size between 27 ms before and 6 ms after the blocked call returned.

The browser is now built with `--disable-startupcache` (`no-startup-cache` in `ci/tribal-rules.yml`, asserted by `test_tribal_rules.py`). `StartupCache::GetSingleton` then returns null in the parent, as it already does in content processes. The cost: a persistent profile rebuilds at each launch what the cache held. Not measured: startup time against stock. The stall was measured on Windows only; the option applies to every target.

Red to green, Windows. Red, without the option, one typing per browser: 29 of 30 browsers stalled in run 47262820310's arm above, and 150 of 150 in run 47234819473. Green, with it (build run 47270095750, head `57bfe198`), run 47290659365: 30 fresh browsers typed the string four times each, all 30 held exactly that, none had a key call over 400 ms (longest 113.1 ms), and none had a `startupCache.<n>.little` file in its profile. `scriptCache.bin` was written during the typing in all 30. The patch guards passed on that build (run 47290669611). Its full e2e run (47290664476) had one goapi failure, `TestConfigPrefsReachThePageAndTheServer`, which the same tests also hit on the old build 47143616601 (run 47298198390), so this change does not cause it.

What misled: this entry left open whether `-silent` removed the write or moved it. Its gate measured first windows, which had become fast, so the moved stall showed only when a typing test failed.

## #550: goapi never set `intl.locale.requested`

**Resolved by:** #550 (part of #549). **Found by:** #538's fix, which saw that goapi set neither this pref nor `browser.search.region`.

**Symptom.** By reading, not measured: under a goapi identity with a non-English locale, the browser's own strings (`input.validationMessage`, XML parse errors) stay English, or follow the host's locale, while `Intl` formats in the identity's language. The Python launcher's comment names that mix as one no real Firefox produces.

**Root cause.** `utils.py` always sets `intl.locale.requested`: the identity's language, script and region joined with `-`, or `en-US` when there is no `locale:language`. `Launch` in `goapi/launch.go` builds its prefs map without that pref, and nothing else writes it.

**Fix.** `setRequestedLocale` writes the same value after the caller's prefs are merged, beside `setSearchRegion`, and keeps a value the caller set.

**Evidence.** `TestRequestedLocaleFollowsTheIdentityUnlessTheCallerSetIt` covers fr-FR, zh-Hant-TW, a language alone, no locale, and a region with no language, plus the caller's value. It did not build before the fix (`undefined: setRequestedLocale`), and it passes with it.

**What misled the investigation.** Nothing.

## #538: goapi never set `browser.search.region`

**Resolved by:** #538. **Found by:** the upstream sync to daijro/camoufox `41ca0e4f` (#540).

**Symptom.** Since the sync, the Python and TypeScript launchers set `browser.search.region` from the identity's `locale:region` (daijro/camoufox#1066). goapi launches the browser itself and set nothing, so a goapi browser with a German identity got the region-less search engine list, which lacks Ecosia and Startpage, and the DoH rollout, which decides by region, never decided.

**Root cause.** Stock Firefox learns its home region from a network lookup that the launch turns off, and writes it to `browser.search.region`. `Launch` in `goapi/launch.go` builds its prefs map without that pref, and nothing else writes it.

**Fix.** `setSearchRegion` writes `cfg.LocaleRegion` into the prefs after the caller's prefs are merged. It keeps a pref the caller set and writes nothing when the identity has no region, as `utils.py` does with `setdefault`.

**Evidence.** `TestSearchRegionFollowsTheIdentityUnlessTheCallerSetIt` did not build before the fix (`undefined: setSearchRegion`) and passes with it.

**What misled the investigation.** Nothing. goapi does not set `intl.locale.requested` either, but that pref is outside this issue.

## #545: a humanize setting of the wrong type passed the check before launch

**Resolved by:** #545. **Found by:** the review of #541.

**Symptom.** `humanize={'settings': {'typing': {'wpm': 'fast'}}}` raised `TypeError` after the browser had launched, and `NewBrowser` leaked that browser. In TypeScript the same input ran with `wpm` NaN and every timing was wrong, with no error. In Python, `{'settings': 0}`, `''` and `[]` launched with myuri's defaults and no error.

**Root cause.** `humanize.normalize()` called myuri's `resolve_settings` / `resolveSettings`, which refuse unknown keys and nothing else: `resolve_settings({'typing': 5})` returns without error. The values are first used in `profile_from_seed(seed, ...)` (`_humanize_playwright.py`, `_Setup.__init__`) and `generateProfile` (`_humanize_playwright.ts`, `Setup`), which `attach()` runs after launch. Python also read `humanize.get('settings') or {}`, so any falsy value counted as "no settings"; TypeScript's `?? {}` did not.

**Fix.** `normalize()` compares each given value's type with myuri's resolved defaults (`_check_types`, `checkTypes`) and raises `ValueError` naming the setting. Python reads the setting as `{}` only when it is `None`. Building the profile in `normalize()` was tried first: Python raises a bare `TypeError` that names no setting, and TypeScript returns NaN without throwing, so a type walk is the smaller correct check.

**Evidence.** Four cases in `test_malformed_settings_are_refused` (`0`, `''`, `[]`, `typing.wpm = 'fast'`) and one in `launch.test.ts` failed before the fix (`4 failed, 15 passed`; `expected [Function] to throw an error`), and pass with it.

**What misled the investigation.** Python's failure came late, from inside `profile_from_seed`, so it looked like a launch problem. TypeScript never failed, so only reading the NaN timings showed it.

## #541: a timeout in `ci._util.run` could not end a command on Windows

**Resolved by:** #541, the 41ca0e4f upstream sync. **Found by:** a review of #541 before merge, not in a run.

**Symptom.** None seen yet. On Windows, a command past its `timeout` would have kept running until the job's own limit, and an interrupt would have raised `AttributeError` in place of the real exception.

**Root cause.** The sync took upstream's `run()`, which starts each command in its own session and ends it with `os.killpg(proc.pid, signal.SIGKILL)` in `_end_group`. Windows has no process groups and no `os.killpg`. The fork's Windows e2e leg runs the observer, the goapi gate and the patch guards through `run(..., timeout=...)`.

**Fix.** On Windows, `_end_group` runs `taskkill /T /F /PID <pid>`, which ends the command and its children. The same review found that `test_run_build.py`'s `_gone()` read `/proc`, which macOS lacks. It took the missing file as "exited", so the child-reaping test passed there without checking anything. It now asks psutil.

**Evidence.** `test_a_timeout_on_windows_ends_the_command_with_its_children` sets `os.name` to `nt` and removes `os.killpg`. It failed with `AttributeError: module 'os' has no attribute 'killpg'`, and passes with the fix. On macOS, `_gone()` now returns False for a live `sleep 5` within 0.5 s and True once it is killed; before the fix it returned True for both.

**What misled the investigation.** The Windows e2e legs passed after the sync. No command on them reached its timeout, so that path never ran.

## #541: goapi took a myuri setting named in the wrong case

**Resolved by:** #541, which ports goapi to myuri 5.1.0. **Found by:** a review of #541 before merge.

**Symptom.** `ResolveSettings(map[string]any{"typing": map[string]any{"WPM": 70}})` returned no error and set the typing speed. The Python and TypeScript launchers refuse the same key with `unknown setting 'typing.WPM'`, so one config behaved differently in goapi.

**Root cause.** `ResolveSettings` decodes the override into `Settings` with `encoding/json`'s `DisallowUnknownFields`. That still matches a key to a field's json name without regard to case.

**Fix.** Before decoding, `checkKeys` compares every key of the override, at every depth, against `Settings`' json names exactly, and refuses one that differs.

**Evidence.** Two cases were added to `TestResolveSettingsRefusesWhatMyuriDoesNot`: `typing.WPM`, and `Mouse` as a group. Both failed with `err = <nil>`, and pass with the fix. `go vet ./...` and `go test ./...` pass.

**What misled the investigation.** `DisallowUnknownFields` reads as a strict decoder, and the port's tests covered unknown keys, not keys that differ only in case.

## #509: a driven move into a same-process iframe was "unseen" in 2-4% of #480's diagnostic launches

**Resolved by:** the PR that refs #509, documentation only: there is no product bug, and no browser or guard change. **Found by:** #480's diagnostic loops (runs 44244194739, 44259511908 and 44269823155), Linux headless.

**Symptom.** In those loops a driven `mouse.move` into a cross-site iframe was acked by the renderer, but the top page got no `postMessage` report of it within 1 s: 384 of 400, 201 of 206 and 285 of 293 launches saw it.

**Root cause.** The diagnostics' own geometry. Their page puts `#open` at `left:600px; width:200px`, so it is 800 px wide, the iframe at `left:320px; top:360px; width:200px`, and the move at a fixed client point, `IN_FRAME = (420, 420)`. In a launch whose drawn window is narrower than 800 px, Playwright's click on `#open` scrolls the page sideways to bring the button into view. The iframe then sits left of where the move goes, and the move lands on the top document.

Measured on main `d7511268` plus a diagnostic branch that changed no browser file (only `tests.yml`, `ci/run_patch_guards.py` and the diagnostic guard `iframe-move-diag.py`), with two documents each logging every `mousemove` and its target:

| Run | Head | Bare arm (no click first) | Picker arm (click `#open`, then move) |
|---|---|---|---|
| 46785602122, job 143137404532 | `7cbd3e88` | 200 of 200 seen | 197 seen, 3 on the top document |
| 46788564043, job 143147539173 | `fcb0b92f` | 200 of 200 seen | 195 seen, 5 on the top document |

- In all 8 misses the frame saw no `mousemove`, and the top document got one at exactly (420, 420) with target `HTML`. The renderer delivered the move to the point it was given. A report lost or late: 0 of 800 launches.
- Run 46785602122 read the iframe's rect back in its 3 misses: `[196, 360, 200, 120]` each, 124 px left of where it was placed, so x = 420 is right of its edge at 396.
- Run 46788564043 logged the view in every launch. All 5 misses had `innerWidth` 676 (the window drawn 676x1070), `scrollX` 124 and `scrollWidth` 800. The 195 picker launches that saw the move all had `innerWidth` of 958 or more and `scrollX` 0. Scrolled and `innerWidth < 800` coincided in every picker launch.
- The control: 3 bare launches in the same run had the same 676 px window. With no click they did not scroll, and their move was seen.
- #480's three diagnostics (`37a7527c`, `d6558953`, `ccfeb1d2`) all use that page, the same iframe offset and the same `IN_FRAME`, and all click first. Their 2-4% fits the share of 676 px draws: 8 of the 400 launches of run 46788564043 (2%) drew that window. Those diagnostics were not re-run.

**Fix.** None. Main has no fixed point inside a frame to correct. A guard that moves into a frame must read the frame's rect when it sends the move (`getBoundingClientRect()`), and read the frame's own `mousemove`, not a `postMessage`.

**What misled the investigation.**

- "Acked, so delivered." The ack means the renderer got a move; the diagnostics never recorded which element it hit.
- `postMessage` timing looked like the suspect, since it was the only report. It lost nothing in 800 launches.
- The rate looked like a race (2-4%, the same with and without #480's fix). It was a fixed, rare window width.

## #429: a driven move waited for a repaint on Windows and macOS, so no moves coalesced

**Fixed by:** the PR that refs #429. **Found by:** #429, from the `driven-move-coalescing` guard, which `_PACED_AT_A_TICK` kept off Windows and macOS (the paragraph on that guard under #419's entry above).

**Symptom.** `page.mouse.move(x, y, steps=N)` reached the page one move per refresh tick on Windows and macOS: the page's `pointerrawupdate` events were a tick apart (16.0 ms against a 15.6 ms tick, 17.0 against 16.7 on hosted runners) and every `pointermove` carried one coalesced move. On Linux the same call gave moves 8 ms apart and 1 to 3 coalesced moves per `pointermove`, as a 125 Hz mouse does.

**Root cause.** `_dispatchMouseEvent` in `PageHandler.js` ran `windowUtils.flushApzRepaints()` and waited for `apz-repaints-flushed` before every event, moves included (upstream's Playwright, `92b1b160` / microsoft/playwright#29623, whose comment, "Make sure compositor is flushed after scrolling", is the only reason it gives). On Windows and macOS that topic fires at the parent's next paint: 13.6 to 14.0 ms a move on Windows and 12.8 to 14.4 ms on macOS (e2e runs 46563199365 and 46563193738), so the next move, which cannot start before this command returns, could not be sent sooner than a tick. Nothing was ever queued behind another move. On Linux the same wait ends in 0.1 ms (run 46562787103), so the 8 ms spacing of `_sendMove` was the pace.

**Fix.** A move that scrolled nothing no longer calls `flushApzRepaints()`. The browser rect is measured before and after `scrollRectIntoViewIfNeeded`; a move whose rect did not change skips the call, and a press, release or wheel still flushes, as does a move that scrolled. The rect measured for the dispatch is still taken after the last await (the fresh-rect rule in `docs/input-dispatch.md`). `docs/input-dispatch.md` records the numbers and what the wait was for.

Measured and ruled out as the pace: the parent's 8 ms timer (5 to 7 ms asked) and the queue ack (1 to 2 ms). Not done: skipping the flush for every event; a press right after a scroll must see the scrolled position, and nothing here covers that case.

**Evidence.** Red: `driven-move-coalescing` on the unfixed Windows and macOS builds fails with `SETUP-INVALID: the sweep did not outrun the refresh tick` (gap 16.0 ms against a 15.6 ms tick, run 46564754821; 17.0 against 16.7, run 46564750661; both at `383c18f9`, which only removed `_PACED_AT_A_TICK`). Green, on the fix builds (46564825438 Linux, 46564830049 Windows, 46564833964 macOS, all at `6a58c3f2`): the guard passes on Linux (e2e run 46608460104) and Windows (46608482709) at the head of this branch and on macOS at `f459bc40` (46594516971, the same target and no viewport read), and the pacing probe measures the send gap and the page's coalescing, per fresh launch:

| | APZ wait | send gap | `pointermove` for 63 moves | coalesced per `pointermove` |
|---|---|---|---|---|
| Linux unfixed | 0.1 ms | 8.1 to 8.4 ms | 30 to 32 | 1 to 3, median 2 |
| Windows unfixed | 13.6 to 14.0 ms | 15.9 to 16.1 ms | 62 to 63 | 1 to 2, median 1 |
| macOS unfixed | 12.8 to 14.4 ms | 16.6 to 16.8 ms | 60 to 63 | 1 to 2, median 1 |
| Linux fix (launch 0) | 0 | 8.2 ms | 31 | 1 to 3, median 2 |
| Windows fix (launch 0) | 0 | 8.5 ms | 27 | 1 to 4, median 2 |
| macOS fix (launches 3 to 7) | 0 | 8.2 to 8.9 ms | 26 to 39 | median 2 |

`input-ack-backstop`, `near-edge-mouse-deadlock`, `driven-wheel-notches`, `popup-covered-click`, `driven-input-timestamp-grid` and `humanize` pass on all three fix builds. The guard's first macOS run also failed on a second line, after `move(700, 500)`, with or without the fix: that point was below the 466 px viewport of a 640 px window, so Juggler parked the move off content. The guard now reads the viewport and reports `SETUP-INVALID` when a target is outside it.

No case was found where a stale APZ offset breaks without the flush for a move. The scroll checks (a wheel, then a click, on all three OSes) show the same behaviour on Windows and macOS as on Linux, where the wait took 0.1 ms; that is parity, not a proof of safety. The wheel-then-click finding in them is #534.

**What misled.** The paced timer and the queue ack looked like the holders of the pace: the timer asked for 5 to 7 ms and the ack took 1 to 2 ms. The Linux flush looked refused or skipped, and returns true after 0.1 ms. The first scroll checks showed a miss in the arm that kept the wait, from a press and release landing mid-scroll, and not from a stale offset.

## #515: humanize.py's refresh-tick arm counted tick jitter as gaps under one frame

**Fixed by:** the PR that refs #515. **Found by:** two red macOS probe runs of the patch guards (e2e runs 44876051546 and 44899378810), then 12 fresh launches per build on a hosted macOS arm64 runner (e2e runs 46597722700 and 46597727655).

**Symptom.** The refresh-tick arm of `humanize.py` failed on a hosted macOS arm64 runner with 11 to 21% of the gaps between myuri's `mousemove` events under one frame (at most 10%), while 93 to 97% of the moves were at a tick. It passed on Linux and Windows, and in a third macOS run.

**Root cause.** The guard, not the browser. The arm counts a move as at its tick when it lands within `TICK_MS` (2.5 ms) either side of a `requestAnimationFrame` callback, so two moves one frame apart can be 2 * `TICK_MS` closer than a frame. It counted a gap as under one frame when it was shorter than `SHORT_FRAME * frame`, 0.85 of a frame (14.2 ms at 16.7 ms), so every pair of adjacent-tick moves that landed 12 to 14 ms apart was counted as short. On the 12 fresh macOS launches per build, 41 of the 50 short gaps on the pacing-fix build (#429) and 24 of the 30 on the unfixed build were 12 to 14 ms, with adjacent ticks of normal spacing. Only 9 of 657 and 6 of 728 gaps were under a frame minus 5 ms, and two moves in one tick (the real double delivery the rule is for) were 3 in each build. Whether a launch crossed 10% varied from launch to launch with that jitter, which is why the red was intermittent.

**Fix.** A gap is under one frame when it is shorter than `frame - 2 * TICK_MS`, the cutoff the arm's own tolerance implies; the frame still comes from each launch's own ticks (10.6 ms at the 15.6 ms a hosted Windows runner reports, 11.7 ms at 16.7 ms). `MAX_SHORT` (10%), `AT_TICK` and `MIN_ONE_FRAME` are unchanged.

**Evidence.** Per launch, 12 fresh launches on each build, short gaps under the new rule against the 10% limit (frame read from the launch's own ticks, so the cutoff is 10.6 ms where a hosted Windows runner reports 15.6 ms, 12.0 ms on Linux's 17.0 ms, and 11.7 ms at 16.7 ms): Windows unfixed build (e2e run 46603806208) 0 to 2%, Windows fix build (46603828405) 0%, Linux fix build (46603891750) 0 to 4%, Linux unfixed `main` build (46616490815) 0 to 2%; no launch was over 10%. macOS arm64 comes from the classifier probe, not the same one (the cutoff probe's macOS legs were dispatched six times on the unfixed build, last as 46631269134, and seven times on the fix build, last as 46631294618, and each was cancelled with no step run for want of a runner): runs 46597722700 (pacing-fix build) and 46597727655 (unfixed build) count the gaps under a frame minus 5 ms at most 3 of 59 in a launch on the fix build (5%) and 2 of 58 on the unfixed one (3%), where the old rule put 2 of 12 launches over 10% on the fix build and 1 of 12 on the unfixed one.

Not a loosening: a control in the same page, 100 `mousemove` events from a page `setInterval` of 8 ms (a generator's own clock, no coalescing), fails the arm in 12 of 12 launches on Windows, Linux and the Linux unfixed build: 100% of its gaps are short under the old and the new cutoff (about 8 ms, 2.6 to 4 ms under the cutoff), at tick 19 to 36% (75% needed) and one frame 0% (20% needed). The control is generated by the page, not delivered by Juggler: it proves the cutoff still catches a generator's clock, not that Juggler can produce one. It was not run on macOS.

**What misled.** The issue offered two readings of the 11 to 21%: two moves landing in one tick, or ticks closer than 0.85 of a frame. Each happens, 3 times in 657 gaps for the first, but the per-gap classification put most short gaps elsewhere, between adjacent ticks of normal spacing with moves a few milliseconds off them. A run of the arm on the #429 build looked like a regression (4 of 8 launches red against 0 of 8 on the unfixed build, e2e runs 46594702006 and 46594753393); the next 12 per build showed the counted gaps were jitter that every tick carrying a move exposes more often.


## #453: a Windows identity on arm64 made a negative NaN for Infinity % 2

**Fixed by:** the PR that refs #453. **Found by:** a scratch NaN probe on the macOS arm64 build of PR #445 (build run 43456661774), after the CPU emulation of upstream #1034 was synced.

**Symptom.** With `os="windows"` on Apple silicon, `Infinity % 2` stored in a `Float64Array` read the high bits `fff8` interpreted and hot. Before #1034, and under an `os="macos"` control, it read `7ff8`.

**Root cause.** #1034 wraps the result of `NumberMod` (`js/src/util/PortableMath.h`) in `jit::X86NaN`, which gives a NaN made from non-NaN operands the sign an invalid x86 SSE operation gives, negative. `NumberMod` gets its NaN from `fmod`, though, and Windows Firefox's `fmod` is the CRT's, whose NaN is positive. Stock 159.0 read `7ff8` interpreted, hot and as a literal (e2e run 41640652457), and so did 158.0.1 in three launches (e2e run 41649632064) and the native x86 Windows Camoufox build in the same job. Every `%` reaches `NumberMod`: the interpreter, the portable baseline interpreter, constant folding in the frontend and in MIR, and the JITs' calls.

**Fix.** `windows-crt-math.patch` makes `NumberMod` return the positive NaN when `fmod` made a NaN from non-NaN operands and `javascript.options.use_ucrt_math` is on, which the launcher sets for a Windows identity on another host. A NaN operand still propagates as it was.

A Windows identity on a Linux x86 host read the same negative NaN without any emulation, from glibc's `fmod`.

**Evidence.** The `windows-crt-math` guard now reads `Infinity % 2` cold and hot in the page's own script. Before the fix it fails on Linux x86 (Tests run 45574357349: `read ['fff80000', 'fff80000']: 0/2 match`) and against the macOS arm64 build of main, build run 44886770321 (`read ['fff80000', '7ff80000']: 1/2 match`). With the fix it passes on Linux x86 (Tests run 45577518614) and, run locally on an arm64 Mac, against the macOS arm64 build of the fix, build run 45577534661 (`read ['7ff80000', '7ff80000']: 2/2 match`, with the `use_ucrt_math` control still differing). On that build #381's page reads `Infinity % 2` as `7ff8` interpreted, hot and as a literal both ways, in three launches out of three.

**What misled.** #453 also listed `Math.sqrt(-1)` after the loop. Its scratch probe reads `7ff8` there in 2 of 3 launches, but stock 158.0.1 read `7ff8` in 1 of 3 too, and with #381's page main's build 44886770321 read `fff8` in all three, as stock 159.0 does, where the fixed build 45577534661 read `7ff8` in 2 of 3. A hot read that varies between launches is not a mismatch unless stock never shows it. The `Infinity % 2` row had been in #381's stock logs all along, reading `7ff8`, but was never compared after #1034.


## #461, again: driven-wheel-notches also assumed a whole-pixel line

**Fixed by:** the PR that refs #461. **Found by:** a local run of the patch guards on an arm64 Mac (macOS 15.7.4), macOS build 44055830400. Why that page's line was a half pixel was not measured; a device pixel ratio of 2 would give one.

**Symptom.** `driven-wheel-notches.py` (the Linux identity) failed every arm: `an arrow key scrolled the scroller 58.5 px: three lines of 8 to 40 px were expected`, and each notch delivered `MozMousePixelScroll 60` where the guard expected 58.5.

**Root cause.** The guard, not the browser. The page's line was 19.5 px, three lines of 58.5. Stock Gecko computes a notch's `MozMousePixelScroll` from the line rounded to whole pixels (`EventStateManager.cpp`, `FIREFOX_159_0_RELEASE`: `CSSIntSize::FromAppUnitsRounded(aEvent->mScrollAmount)`, then `RoundDown(mDeltaY * scrollAmountInCSSPixels.height)`), so three lines of 20 give 60, and it scrolls the exact height. The guard required `step % 3 == 0` and an event of exactly the arrow key's 58.5 px. #465 had fixed the same assumption in `driven-wheel-notches-macos.py` only.

**Fix.** `notch_failures` takes #465's rule: three lines in half pixels for the arrow key, `MozMousePixelScroll` of three times the rounded line per notch, and a scroll of the exact six lines.

**Evidence.** Four new tests in `ci/tests/test_wheel_guard_line_height.py` feed `notch_failures` a 19.5 px line with events of 20. With the old rule put back in that function the 19.5 px test fails (`1 failed, 8 passed`); with the fix all pass (`9 passed`). The controls give the same verdict on both rules: a whole 20 px line passes, and events that do not round the line, or a scroll other than six lines, fail. A hosted runner draws at a device pixel ratio of 1, so CI runs the whole-pixel case only.

**What misled.** #465's fix named the macOS guard alone, and the Linux guard's integral lines on Xvfb and Windows never exercised its rule.

## #500, again: a deleted branch's caches stayed until evicted

**Symptom.** On 24 November the repository's caches held about 10 GB, the size limit. `fix/513-bare-launch-fonts` still held 5.9 GB (its browser cache, both build legs' ccache and the 3.9 GB Windows mozbuild state) a day after its pull request merged and its branch was deleted. `main`'s macOS arm64 ccache and mozbuild entries, saved by build 44886770321 on 21 November, were gone, and so was `main`'s Windows mozbuild entry saved by build 45092855974 on 23 November, while that run's Windows ccache, restored later that day, was still live.

**Root cause.** A dispatched build or a push run saves its caches under `refs/heads/<branch>`, which no other ref can restore. `cleanup-pr-caches.yml` deleted only `refs/pull/N/merge`, the scope of a pull request's own runs, so a branch's caches stayed after the branch was deleted, holding space until GitHub evicted the oldest-accessed entries at the limit. `main`'s missing entries fit that eviction, but it was not observed (the cache API lists live entries only), and `fix/513`'s own saves on 23 November came while its branch was still alive, so whether a deleted branch's caches are what took `main`'s is not shown. This fix removes space that only an eviction would otherwise free.

**Fix.** `cleanup-pr-caches.yml` also runs on the `delete` event of a branch and deletes the caches under `refs/heads/<branch>`, with the same recipe. The branch name reaches the script through `env`, and a `refs/heads/` prefix is stripped, since GitHub's payload docs call `ref` only "the git ref resource". A branch deleted by a workflow's `GITHUB_TOKEN` starts no run, so its caches still stay; a person's delete, from the web or `git push --delete`, does.

**Evidence.** `test_closing_a_pull_request_or_deleting_a_branch_deletes_the_caches_it_saved` fails on `main`'s workflow (the triggers lack `delete`) and passes with the change; it runs the step's script against a fake `gh` for a pull request, a branch name and a full branch ref. A `delete` event runs only the default branch's copy of a workflow, so the trigger is shown after the merge, in #500.

**What misled.** #500's first fix bounded each ref to one entry per leg, which looked like it bounded the total; it bounds a live ref, not a deleted one.

## #514: a headful macOS window taller than the visible frame was shrunk and moved

**Symptom.** On a hosted macOS runner with a 1024x768 monitor, a headful window asked for 723 px at y 45 landed 674 px tall at y 31, so the page read a shrunk `outerHeight` next to the identity's `innerHeight`. A 671 px window stayed at y 45.

**Root cause.** The launcher bounded a headful window by the full monitor only: `get_screen_cons()` returns `display.largest_display()`, `clamp_window_dimensions()` caps a drawn outer height at the identity's `screen.availHeight`, and the refusal check compares a pinned window with the monitor. On macOS `NSScreen.visibleFrame` is `[0, 63, 1024, 674]` (31 px menu bar, 63 px Dock), and macOS shrinks any window taller than that and moves it to the frame's top. A window over the Dock is left where it was placed as long as its height fits. Windows and X11 leave a window over the taskbar alone.

**Fix.** `display.visible_height()` (TypeScript `visibleHeight()`, through `osascript`) reads the visible frame's height on macOS. A drawn headful window is capped at it (`clamp_window_dimensions(config, max_outer_height)`), and a pinned one taller than it is refused with the visible height in the message. `popup-window-size.py` fits its identity to it.

**Evidence.**
- *Measured.* e2e 45303798377 (macOS build 45130189970): visible frame `[0, 63, 1024, 674]` on the 1024x768 monitor; windows of 709 to 723 px asked for at y 45 landed at y 31, 674 or 679 px tall, and a 683 px one stayed at y 45. On a Windows host (e2e 45302918957) every height stayed at y 45.
- *Red.* `popup-window-size.py` on macOS: `the headful main window is at [123, 31], not the identity's position [123, 45]` (e2e 44907014576, 44899378810, 45174033418). `test_display.py::TestVisibleHeight` and the two #514 tests in `test_display_scale.py` fail before the fix with `module 'camoufox.display' has no attribute 'visible_height'`.
- *Green.* `popup-window-size.py` passes on the same macOS build with this fix's guard (e2e 45306820206). The unit tests pass, as do the TypeScript twins (`display.test.ts`, `launch.test.ts`, `fingerprints.test.ts`): Tests 45308777851.

**What misled.** The monitor bound already existed and was correct for Windows, so the bound looked complete; only the macOS menu bar and Dock make the usable height smaller than the monitor.

## #513: a bare launch on Windows and macOS rendered the other OSes' bundled fonts

**Symptom.** `bare-launch-host-fonts` launches the binary with no `CAMOU_CONFIG` and compares it with a launch whose bundle is off (`gfx.bundled-fonts.activate=0`). On a hosted Windows runner the bare launch rendered 507 bundled families the host does not have (e2e 44868304511), and on a hosted macOS runner 365 (e2e 44876051546). Upstream wrote the guard for Linux and never runs it on the other two.

**Root cause.** Both bundle gates in `font-hijacker.patch` asked whether the launch claims the host's OS by comparing `MaskConfig::GetSpoofedOS()` with it. With no `navigator.platform` in the config, as in a bare launch, `GetSpoofedOS()` returns `SpoofedOS::None`, so the gates took the launch for another OS's identity:
- on Windows, `gfxDWriteFontList` set `mStockFilesOnly` from `GetSpoofedOS() == SpoofedOS::Windows`, so `BundledFontFileEnumerator` registered every set in `fonts/`, not only `twemojimozilla.ttf`;
- on macOS, `CoreTextFontList::ShouldActivateBundledFonts` skipped the bundle only for `GetSpoofedOS() == SpoofedOS::MacOS`.

**Fix.** `MaskConfig::ClaimsHostOS(aHost)` is true for a launch that names the host's OS or names none, and both gates use it. A bare launch now gets what stock Firefox gets: on Windows TwemojiMozilla only, on macOS no bundled font, since stock Firefox bundles TwemojiMozilla on Windows and Linux only (`browser/fonts/moz.build`). The guard expects exactly that. The launchers always set `navigator.platform`, so a launch through them is unchanged.

The guard itself compared two launches that could differ by timing. Without a font list, a legacy family name (name ID 1, such as `Segoe UI Semilight` or `Avenir Next Demi Bold`) resolves only once the font loader has run, so either launch could render it and the other not. Both launches now set `gfx.font_loader.delay=0`, which reads those names at startup.

**Evidence.**
- *Red.* e2e 45103445539, Windows host, before this fix: 506 bundled families rendered that the host does not have, and 10 host families did not render.
- *Green.* Builds of this PR (macOS 45130189970, Windows 45130185642), the guard run 8 times on each (`diag/513-font-timing`):
  - Windows, e2e 45189729663: 8 of 8 passed, 123 families in the bare launch and 122 in the reference every time (the one more is Twemoji Mozilla). The guard without the timing fix passed 4 of 8 in the same job, with 1 to 4 families in either direction (`Franklin Gothic Medium`, `Segoe UI Light`).
  - The guard without the timing fix on macOS, after the product fix (e2e 45174033418): 304 families against 300, the four extra being `Avenir Next` faces of the host. The macOS package ships only the Windows and Linux sets.

**What misled.** Each red run also listed host families that did not render in the bare launch (7 to 49, such as `Segoe UI Semilight` and `Hiragino Kaku Gothic Pro W3`). They looked like a second bug, and after the product fix like a side effect of the bundle. They were the legacy-name timing above: on macOS after the fix, with the bundle off in both launches, four host faces still rendered in one launch only. The guard printed every difference as "bundled families", so host faces read as bundle faces.

## #518: a page busy after a keydown read one repeat of a held key

**Symptom.** On a hosted Windows runner, `driven-key-repeat` under a Windows identity read one repeat of `a` held 1100 ms, where 19 are expected (e2e 44986993365, #517's entry).

**Root cause.** Two things, of which this entry fixes the first.
- `PageHandler._repeatKey` scheduled repeat k+1 only after repeat k's dispatch had returned, and a keyup cleared `_heldKey`. When the page stayed busy from before the first repeat until after the release, the first repeat waited for the page, the keyup came in meanwhile, and no repeat followed. An OS queues the repeats it makes while a page is busy, and the page reads them all before the release. This does not depend on the host: in e2e 45001396498 (Windows host, build `5f20b55a`, `diag/518-key-repeat`), a Linux identity read 21 repeats of a key held on an idle page and 1 of a key held on a page busy for 1500 ms after its keydown.
- On every launch with a fresh profile, a hosted Windows runner stalls the parent's main thread once for 1.2 to 3.9 s, about 1 s after the first page loads. The guard holds `a` during it. Playwright's own Firefox 153 stalls the same way (e2e 45003687733), so this is the runner's, not Camoufox's. The same stall was #519's, whose entry is below. With this fix, on build 45092855974, the `a` arm still read 1 repeat in 8 of 8 launches (e2e 45110749068). Timing parent-only round trips through the hold found one trip of 1.7 to 2.3 s in every launch, starting 88 to 283 ms into the hold. After 5 s idle, the same hold read 20 repeats on the Windows grid, 4 of 4 (e2e 45112710982). The parent cannot date a release that arrives after a stall, so Juggler does not make up the repeats. The guard now waits until the parent's round trips stay quick for 2 s, and `docs/input-dispatch.md` records the limit.
- With this fix, the Linux identity's `f` read 21 repeats in 8 of 8 launches on a Windows host (e2e 45111458360), and 22 once (e2e 45103445539), where the guard allowed 17 to 21. Juggler counts a hold from the keydown's return to the keyup's arrival, a hop each way longer than the client's wait. The guard's upper bound is now the repeats in the time from sending the press to sending the release.

**Fix.** `_repeatKey` sends each repeat when its timer fires, without waiting for the page to read the last one. Content reads them in order, then the keyup. A failed dispatch still clears the held key.

**Evidence.** `driven-key-repeat.py` has a new arm: `f` held 1100 ms on a page whose keydown handler is busy for 1500 ms.
- *Red.* Build `5f20b55a` on a hosted macOS runner (e2e 45002035445): `f` repeated 1 time under the Windows identity, where the OS makes 19, and 1 time under the Linux identity, where it makes 20.
- *Green.* The Linux Tests run of this PR, with the fixed Juggler overlaid on main's browser.

**What misled.** The guard printed `first repeat after 500.0 ms` while the repeat came over a second late. That number is the repeat's stamp, which #510 made the time the OS would have made it, so it is right however late the repeat lands. The parent stall then hid the Juggler defect: on a Windows host every hold landed in it, so the defect looked Windows-only. A diagnostic first blamed `initFOG`, the startup idle task the profiler sampled during the stall. Removing it left the stall in place.

**Since the 41ca0e4f upstream sync.** This entry's fix was wrong about stock Firefox, and is reverted. An OS does queue the repeats it makes while a page is busy, but Firefox drops every queued repeat keydown stamped before the last repeat was handled (`BrowserChild::SkipRepeatedKeyEvent` and `UpdateRepeatedKeyEventEndTime`, `dom/ipc/BrowserChild.cpp:2416` and `:2441` at `FIREFOX_159_0_RELEASE`). So a page busy past the release reads one repeat, which is what this entry called red. Juggler dispatches through `nsITextInputProcessor` in the content process, so that skip never runs on its repeats; the fork read 19 to 21. Upstream measured the skip on stock 159.0 (daijro/camoufox#1122): a keydown handler busy for 100 ms got one repeat every 120 ms, with the X server repeating every 40. Juggler now waits for each repeat and sends the next one the OS would make after it. `driven-key-repeat.py`'s `f` arm expects one repeat, and a new `g` arm, busy 100 ms on every keydown, expects gaps of whole intervals, at least two. The count of 1 is derived from the source, not measured on stock Firefox. What misled: the entry reasoned from what the OS does and never compared stock Firefox on a busy page.

## #519: driven-click-count failed when the parent stalled between two presses

**Symptom.**
- On a hosted Windows runner, under the Windows identity, the fifth of eight quick presses in place counted 1, where 3 is expected (e2e 44986993365).
- On Linux, under the Linux identity, the count started again at the sixth press: `[1, 2, 3, 1, 2, 1, 2, 3, 1, 1]` (Tests run 45009355612).

**Root cause.** The guard expected the counts of presses made 60 ms apart. But the parent stalls once in every launch, soon after the first page loads.
- In Tests run 45028910395 the guard printed the gaps between the presses' `timeStamp`s over 30 Linux-host launches. Every launch had one gap of 226 to 350 ms between presses 5 and 7; the others were 62 to 152 ms. A GTK press counts up only within 400 ms of the last one, so a slightly longer stall is enough.
- On a Windows host the stall lasts 1.2 to 3.9 s (e2e 45001396498, where the fifth press came 1672 ms after the fourth). Playwright's own Firefox stalls there too (#518).

Juggler is the OS for a driven press, and the press really reached it late. So a count of 1 is what the OS gives, and the page's `timeStamp` shows the gap. Only the guard was wrong.

There was a second gap, in Juggler. `_countPress` took `Date.now()` before `sendEvents` awaited `apz-repaints-flushed`, and the press was stamped after that wait. A long wait would have given the page a count that disagreed with its `timeStamp` gap. No run caught that happening.

**Fix.**
- The guard works out each expected count from the OS's rule, applied to the `timeStamp` gaps the page saw. It fails when no press came soon enough after the last to count up, because a browser that reports 1 for every press would then pass.
- `sendEvents` counts a mousedown after the wait, synchronously before the dispatch stamps it.
- What remains: under a Windows identity the stamp is floored to the 15.625 ms tick, and the count is not. A gap within one tick of 500 ms can still read differently in the two.

**Evidence.**
- *Red.* The old guard failed on Linux in Tests run 45009355612, on the reading above. The new guard's self-check holds that reading: with presses 5 and 6 more than 400 ms apart, the GTK count is `[1, 2, 3, 1, 2, 1, 2, 3, 1, 1]`.
- *Green.* This PR's Linux Tests run, and the guard on a Windows host (below).
- A browser that reports 1 for every press still fails: with the gaps of Tests run 45028910395, the rule gives counts of 2 and 3.

**What misled.** The #518 diagnostics saw the stall only on Windows hosts, where it lasts seconds, and called it Windows-only. On Linux it is a quarter of a second, too short to break most launches, and it showed only when the guard printed its gaps.

## #517: five patch guards measured none of their identities on Windows and macOS hosts

**Symptom.** A review of #511 found that `driven-click-count`, `driven-input-timestamp-grid`, `driven-key-repeat`, `driven-move-device-pixels` and `driven-right-click-order` were reported not applicable on `win32` and `darwin`. Each guard draws a macOS identity next to a Windows one, and three of them draw a Linux one too. So the Windows identity was never measured on a Windows host, where the #510 key-repeat race was found.

**Root cause.** No hosted Windows (1366x768) or macOS (1280x720) display fits a macOS identity (fpgen raises `RestrictiveConstraints`). #511 handled that by listing the whole guard in `NOT_ON` (`_DRAWS_MACOS` in `ci/run_patch_guards.py`), so the identities that a host can draw were dropped with the one it cannot.

**Fix.** The runner names the identity a host cannot draw in `CAMOUFOX_GUARD_SKIP_OS` (`DRAWS_MACOS`, `skipped_identity`), and logs it with the reason. Each guard draws the rest through `helpers.drawable`. `driven-wheel-notches-macos` draws only a macOS identity, so it stays in `NOT_ON`.

**Evidence.**
- *Red to green.* `test_a_guard_that_draws_a_macos_identity_runs_its_other_identities_off_linux` failed against the old runner, because it recorded `driven-key-repeat` as not applicable. It passes with the fix, as does `test_a_guard_draws_every_identity_but_the_one_the_runner_leaves_out`.
- *Hosts.* Build `5f20b55a` was run with this runner.
  - macOS (e2e 44986996047): all five guards ran and passed under their Windows and Linux identities. The parity group went from 29/32 to 33/37 guards run and passed.
  - Windows (e2e 44986993365): the parity group went from 30/31 to 33/36 guards run and passed. `driven-input-timestamp-grid`, `driven-move-device-pixels` and `driven-right-click-order` passed. The newly measured Windows identity failed two of them:
    - `driven-key-repeat`: `a` held 1100 ms repeated once, where 19 repeats are expected (#518).
    - `driven-click-count`: the fifth quick press counted 1, where 3 is expected (#519).
  - Both guards passed under the Linux identity on that host. They also pass under every identity in the Linux Tests run.

**What misled.** Whether a Windows or Linux identity fits these displays had never been measured. The fix assumed it does; both runs show it does.

## #510: a quick key press typed its character twice when the page was slow to handle the keydown

**Fixed by:** the PR that refs #510. **Found by:** `test_sign_in_and_shop[pkg-plain]` and `[pw-plain]` on Windows after the 4c909d69 sync (e2e run 44868302020): the form stayed on `/login`.

**Symptom.**
- A diagnostic probe on the same build typed `s33cret` for `s3cret` in 1 of 24 sign-ins: `diag/510-signin`, run 44874365221. That one was the first launch of the run.
- On the main build, the same probe went 24 of 24 (run 44874367719).
- On Linux, `driven-key-repeat` once counted 22 repeats of a key held 1100 ms, where 17 to 21 pass (Tests run 44873598829).

**Root cause.** Key repeat came in with upstream's #1000. `PageHandler._holdKey` started the repeat timer when the keydown command arrived. `Page.dispatchKeyEvent` then awaited the dispatch. A client sends the keyup only after the keydown returns. When the page took longer than the OS's 500 ms delay to handle the keydown, the first repeat fired before the keyup could arrive. Main has no key repeat, so it never did this.

**Fix.** `_holdKey` still marks the key held when the command comes, so a release that overtakes the press stops it. `_repeatKey` starts the delay once the keydown has been dispatched. A failed dispatch clears the held key, as the failed repeat did before.

That alone made the timing worse. The first repeat landed a return hop after the delay, plus whatever the timer lost on a loaded runner. `driven-key-repeat` read 547 ms on a Windows identity (Tests run 44878823241), against 500 ± 17. Each repeat is now stamped when the OS would have made it: its key's keydown plus the delay and the intervals. Juggler passes the offset to `ChromeUtils.camouStampKeyRepeat`. `MaskConfig::KeyTimeStamp` keeps the keydown's time per physical key and puts the sum on the Windows tick grid (`input-timestamp-tick.patch`). The timer's lateness then delays a repeat without moving its stamp, as an OS's queue does. An OS's queue also delivers in stamp order, so a repeat whose time would come after now, or before a key event already stamped, is stamped when it is dispatched, and a key's keydown time is dropped at its keyup. A review found the unbounded first version could stamp in the future: the map is per content process, so another page's press of the same key moved the time a held key's repeats count from.

Rejected: widening the guard's 17 ms. Unfixed code had already read 563 ms (Tests run 44873598829), so the arm measured the runner's load, not the browser.

**Evidence.** `driven-key-repeat.py` has a new arm: `d` pressed once on a page whose keydown handler is busy for 700 ms. Measured on a macOS arm64 host with the build of `8d987e33`, its `omni.ja` as shipped and then with the fixed `PageHandler.js`, 4 runs per identity:

| | `d` keydowns | first repeat (macOS identity) | repeats of `a` (Linux identity) |
|---|---|---|---|
| as shipped | 2, in 12 of 12 | 497.4 to 500.2 ms | 21, 21, 21, 22 |
| fixed | 1, in 12 of 12 | 502.4 to 504.6 ms | 21, 21, 21, 21 |

Those runs predate the stamping: one of them read 524 ms on a busy desktop.

The stamped build is build.yml run 44885334358, head `74b73ad0`. It was measured on the same host, with every core spinning, against the shipped `8d987e33` build. That was 2 runs per identity, and 3 more for the stamped build at rest. Its readings were the same loaded and at rest:

| | first repeat | gaps | `d` keydowns |
|---|---|---|---|
| `8d987e33`, loaded | macOS 558.96 and 500.6 ms; Linux 500.12 and 499.7 ms | macOS 26.58 to 84.76 ms; Linux 28.36 to 31.88 ms | 2 |
| `74b73ad0` | 500.0 ms, every identity | Windows 31 and 32 ms (the tick grid, 31.25 on average); macOS 83.32 and 83.34 ms; Linux 30.0 ms | 1 |

Tests run 44885320910 on `74b73ad0` passed every check, `driven-key-repeat` included.

At rest, the unstamped timing passed the guard too, so nothing would have caught the stamping if it broke. The guard now has an `e` arm: `e` held 1100 ms on a page whose keydown handler is busy for 700 ms. It was run on the same host with the `74b73ad0` build, once with its `omni.ja` as shipped and once with the `camouStampKeyRepeat` call removed from `PageAgent.js`. Each run covered all three identities:

| `e` first repeat after its keydown | Windows | macOS | Linux | guard |
|---|---|---|---|---|
| call removed | 1203.0 ms | 1201.4 ms | 1201.4 ms | FAIL, exit 1 |
| as shipped | 500.0 ms | 500.0 ms | 500.0 ms | PASS, exit 0 |

On the build with the bound (build.yml run 44924800257, `5f20b55a`), the guard passed twice on the same host, at 500.0 ms for `a` and `e` under every identity.

No arm checks the bound itself. None has a second page press a held key, or holds a key through a drag or a navigation. The bound is checked by reading `KeyTimeStamp`, not by a guard: whatever such a case does, a repeat is stamped between the last key stamp and now.

A keydown's keypress does not reach `KeyTimeStamp`. `TextInputProcessor` dispatches it through `MaybeDispatchKeypressEvents`, without `PrepareKeyboardEventToDispatch`, so it neither drops the keydown's time nor moves the last stamp.

**What misled.** The sign-in journey draws its identity's OS, so the failure looked tied to the drawn OS. It is not: every OS has a 500 ms delay. The diag's one failure was the first launch of the run.

**Inferred, not shown.** The journey's own failures are attributed to this fix by inference. The plain legs failed 3 of 4 in the first two Windows runs (44868302020, 44873395322). On the same unfixed binary they then passed 8 of 8 in four diag runs. The only doubled character on record is the probe's `s33cret`.


## #510: `test_sign_in_and_shop[go-humanize]` read the menu closed after a hover

**Fixed by:** the PR that refs #510. **Found by:** `diag/510-signin` run 44877489341 (Windows): `failed: hover opened the menu`.

**Root cause.** The sign-in click leaves the pointer on `#go`, at `y` 8 to 30. On `/shop`, `#menu` spans `y` 8 to 42, so the pointer is already over it. myuri's click chooses the pointer's own point when it is inside the box (`point`, `attempt == 0`). Its `move` then returns without sending anything (`placed && cursor == end`). The Python and Go ports both do this. The `mouseenter` comes instead from Gecko, which sends one to a new page under a resting pointer. It can arrive after `goto` returns, and the journey checked the menu at once.

**Fix.** The journey waits up to 5 s for the menu before it checks.

**Evidence.**
- The diag runs printed the two boxes and whether the menu was open before the hover. They were 44882605471 and 44882608054, and every humanized leg was open before the hover. Their extra round trips had given Gecko time.
- On a macOS host, after a raw move onto a top nav and a `goto`, Gecko's `mouseenter` came 0 to 7 ms after the page's script ran, in 6 of 6 tries.

**What misled.** That macOS measurement first read as ruling the race out. It went through Playwright's `goto`, which waits for `load`, so it showed the premise of the race rather than its absence.


## #510: six patch guards were red after the 4c909d69 upstream sync, one on every host and five off Linux

**Fixed by:** the PR that refs #510. **Found by:** `Patch guards: automation` in Tests run 44862813445 (Linux), and `e2e.yml` `probe=patch_guard.py` run 44868304511 (Windows, build 44862862532).

**Symptom.** `closed-page-released.py` failed on Linux and Windows with `ImportError: cannot import name 'own_address' from 'helpers'`. On Windows, `driven-click-count`, `driven-input-timestamp-grid`, `driven-key-repeat`, `driven-move-device-pixels` and `driven-right-click-order` failed with `fpgen.exceptions.RestrictiveConstraints: Cannot generate fingerprint: screen=(...)`.

**Root cause.**
- *The import.* The 2853a767 sync deleted upstream's STUN block from `helpers.py`, `own_address` included (`5b6e5313`). That sync moved its one caller to `default_route_ipv4`. Upstream's #1110 then added `closed-page-released.py`, which imports `own_address`. Both functions return the source address of a UDP socket connected to a public address.
- *The five guards.* Each one launches a macOS identity sized to the host's display. Hosted Windows (1366x768) and macOS (1280x720) displays fit no recorded macOS screen, as `driven-wheel-notches-macos` already records. Upstream's runner reads `/proc`, so upstream runs these guards on Linux only.

**Fix.** `closed-page-released.py` takes `default_route_ipv4`. The five guards are not applicable on `darwin` and `win32`, with the same reason as `driven-wheel-notches-macos` (`_DRAWS_MACOS` in `ci/run_patch_guards.py`). They still run on Linux, which draws every identity, all three OSes included. Since #517, only the macOS identity is left out on those hosts, and the guards run their other identities there.

**Evidence.**
- *Red to green.* `test_every_name_a_guard_imports_from_helpers_exists` failed against the merged guard with `{'closed-page-released.py: own_address'}`. It passes with the fix.
- *Linux.* With the import error, the Linux automation group passed 26 of 27.

**What misled.** Nothing checked that a guard's imports from `helpers` resolve, so the failure waited for a binary. The darwin half rests on the 1280x720 fact recorded for `driven-wheel-notches-macos`, not on a macOS run of these five guards.

The guard that remains red on Windows, `bare-launch-host-fonts`, is a product finding, not a guard bug: #513.

On the `74b73ad0` Windows build (e2e run 44899374299), `bare-launch-host-fonts` failed with a traceback instead: `UnicodeEncodeError: 'charmap' codec can't encode characters`, at its `print(f"FAIL: ...")`. A Windows runner's stdout is cp1252. A family such as `Heiti-간체` crashed the guard and lost its second FAIL line. `ci.run_patch_guards.guard_env` now runs every guard with `PYTHONIOENCODING=ascii:backslashreplace`. Escapes decode in any locale, whereas UTF-8 output could break the runner's own cp1252 decode. `test_a_guard_prints_a_non_ascii_font_name_on_a_cp1252_console` failed with that error without the setting, and passes with it.

With the import fixed, `closed-page-released` still read the closed page alive after its 1 s GC window. That happened on Linux in Tests run 44873598829 and in e2e run 44876047156. It passed in Tests run 44878823241.

On the same Linux build, `diag/510-signin` ran the guard 16 times: in process, as fresh subprocesses after `addons-install-once`, and inside the full group sequence. That is runs 44879124653, 44882603030, 44883152099 and 44883154410. Every time the page freed within 0.2 s.

The guard now collects for up to 10 s and prints how long it took. The leak it guards keeps a page for as long as its connections stay open, and they stay open past the deadline. A red therefore still means a retained page. Why the two reds kept the page past 1 s is not known.


## #480: a driven move right after `showPicker()` was dropped after the 5 s ack deadline

**Fixed by:** the PR that refs #480. **Found by:** a diagnostic copy of `popup-covered-click.py` on #471 (never merged), runs 43895299280 and 43906858431, Linux headless.

**Symptom.** `[juggler] WARN mousemove at (150, 90) was not delivered to the renderer after 5000ms; dropping it`, on the first move after a click that opened the date picker, in 24 of 220 headless launches. Every drop took 5.01 to 5.02 s, and the page never saw the move.

**Root cause.** `MouseDispatch._popupAt` (main `9821f053`, `input/MouseDispatch.js:229`) predicted where the parent would route an event from each popup's `getOuterScreenRect()`, and skipped a popup with a 0 width or height (`:238-239`). That rect is the popup's widget. The parent hit-tests the popup's layout rect. For about 50 ms after `showPicker()`, `DateTimePickerPanel` is already `open` while its widget rect is still empty. The parent hands a move inside the picker to the picker, so the renderer never gets it. `_popupAt` returned null, and `sendAcked` waited out `kAckDeadlineMs` for a `mousequeued` that could not come. `_popupAt` flushed layout only when a popup was `showing` (`:233`), and in this window the panel is already `open`.

**Fix.** `sendAcked` no longer predicts. `_sendRouted` reads the node the parent dispatched the event to, during the dispatch itself. `jugglerSendMouseEvent` runs the parent's DOM dispatch synchronously, and one capture listener per chrome window, in the system group, records the event's `originalTarget`. Each target leads to one outcome:

- the browser: wait for the renderer's ack, as before;
- any other node: return `{takenBy}` at once;
- no node: wait for the ack, as for the browser. While the chrome document suppresses event handling, the parent drops a move and delays a press or a release until it resumes (`PresShell::EventHandler::MaybeDiscardOrDelayMouseEvent`), and a delayed one can still reach the renderer.

Rejected:

- reading the rects with a flush on `open` as well. That still predicts the parent's hit test from a second source of truth.
- a longer deadline, a retry, or a special case at the call site. Each only moves the 5 s.

**Evidence.**

- *Red to green.* `browser/tests/juggler/routing.test.mjs` failed 3 of 6 against main's `MouseDispatch.js`, among them `a move the parent gave the open picker returns at once, though its widget rect is still empty`. With the fix, the Juggler Node suite passes 37 of 37. `check-input-dispatch.py` passes.
- *Diag 2: the cause, per drop.* Run 44232057350 (head `dc5fe038`, job 134564531593) instrumented the dispatch. 13 of 99 launches dropped the first move, and all 13 read the same way. The parent dispatched the move to a `th` in `chrome://global/content/datetimepicker.xhtml`, and `_popupAt` returned null. The move took 5.01 s and the page never saw it. An unflushed read just before the send had the panel `open` at `[0,0,0,0]` (10 drops), `[66,32,0,0]` (2) or `[0,18,0,0]` (1). Each drop's move went out 48 to 51 ms after the click's mouseup.
- *No before/after A/B on the browser.* Diag 5, run 44269823155 (head `ccfeb1d2`, job 134685984695), ran the old and new `MouseDispatch` on one binary. The validity rule, set before the run, was at least 30 sends in the trigger state per arm. It got 9 (old) and 10 (new), so the run is invalid and is not evidence. Its raw counts were:
  - those trigger sends: old 9 of 9 dropped, new 0 of 10;
  - moves no popup covered: acked and seen in 147 of 147 old launches and 146 of 146 new ones.

**What misled the investigation.**

- The panel was `open` at 0x0, not `showing`. The issue's open question, and main's flush, both pointed at `showing`.
- Diags 3 and 4 found nothing: 0 trigger sends in 400 and 206 launches (runs 44244194739, 44259511908). Their changed setup sent the first move about 35 ms later, a median 90 ms after the mouseup. By then the 0x0 state, which lasts about 50 ms, was over.
- The local macOS build never shows that state. Its picker opened with its real rect, so only Linux CI could reproduce the drop.

## #506: `cpu={'manufacturer': 'amd'}` with `pin_cpu_cores=True` was refused on a random 1-50% of launches

**Fixed by:** the PR that refs #506. **Found by:** a seeded loop of launches written while checking the #498 message, which advised `pin_cpu_cores=True`.

**Symptom.** On a host with 10 logical cores, `launch_options(cpu={'manufacturer': 'amd'}, pin_cpu_cores=True)` raised `ValueError: ... hardwareConcurrency 10, which only an Intel CPU reports` on about 40% of launches (Linux 82 of 200, Windows 96 of 200) and succeeded on the rest. Measured from 2000 fpgen draws per OS, by host cores (Linux / Windows): 10 cores 40% / 50%, 14 cores 20% / 30%, 22 cores 4.5% / 9%, 28 cores 3.6% / 5.3%, 32 and above 1% / 2%; hosts of 8, 12 and 16 cores were not affected. The message said "or draw again", which was the only way out.

**Root cause.** The core count is drawn before the CPU is known to it, and a pinned launch keeps the draw. `utils.py` calls `generate_fingerprint(...)` without `cpu` (only an Intel Mac passes `machine=`), applies `cpu=` afterwards, then `fix_hardware_concurrency(config, can_pin=...)`. With pinning on it kept `min(drawn, host)` snapped down into `PLAUSIBLE_CORE_COUNTS`, so a draw of 12, 16, 22, 24 or 32 on a 10-core host became 10, and `coherence.cpu_conflict` then refused an AMD CPU beside `INTEL_ONLY_CORE_COUNTS`. fpgen itself never drew 10 or 18 in 4000 draws: the counts came from the snap to the host.

**Fix.** `coherence.cores_fit_cpu` (`coresFitCpu`) is the one question `cpu_conflict` already asked, now shared: does this x86 vendor report this count. `fix_hardware_concurrency` (`fixHardwareConcurrency`) snaps the pinned draw down only into counts that fit the claimed CPU, so an AMD claim on a 10-core host is pinned to 8. The unpinned path is unchanged: the count is the host's, and #498's refusal stays. The "or draw again" clause is gone from the message.

**Evidence.** Red on main: `test_a_pinned_draw_for_an_amd_cpu_skips_the_intel_only_counts[10|14|22|28]` and `test_an_amd_launch_with_pinning_on_is_never_refused_for_its_draw[10|14]` (Python), and the same eight in `amd-igpu-cores.test.ts`. Green after. The controls pass on both sides: an Intel cpu or none still keeps an Intel-only count.

**What misled the investigation.** The #498 refusal was read as a property of the host. With pinning on it is a property of the draw, and a host of 16 cores never shows it.

## #500: the macOS build took 237 of its 240 minutes with no ccache, and a build cut off at the limit saves none

**Fixed by:** the PR that refs #500. **Found by:** `build.yml` run 44055830400, the macOS arm64 build of `main` for v159.0-beta.35-fork.4.

**Symptom.** The Build step took 237.1 minutes against a `timeout-minutes` of 240 (the comment above it said the slowest was 188). ccache hit 1 of 4109 cacheable calls, `Cache not found for input keys` for the mozbuild and ccache caches including both restore-key prefixes, and the Windows leg of the same dispatch was cold too (3 of 4461). A warm macOS build (run 43859463756, branch `fix/451...`, restoring `main`'s entries) took 86 minutes: its compile phase, 41 minutes by mach's own clock, against 126 to 198 minutes cold.

**Root cause.** Two things in `build.yml`, with the repository's size limit behind them.

- `actions/cache` saves in its post-job step, and only when the job succeeded. A cold macOS build is 163 to 237 minutes against the 240-minute step limit, so one that is cut off saves nothing and the next build is cold again.
- Every run saves entries under keys ending in `github.run_id` (a key is never overwritten), and the repository's cache holds 10 GB, where `mozbuild-windows-x86_64` alone is 3.7 GB per run. GitHub evicts the oldest-accessed entries first, which took `main`'s ccache and mozbuild entries of 14 November (last restored on the 16th) before the 17th. The cache API lists live entries only, so the eviction was not observed; a manual delete cannot be excluded. `main` reads only `main`'s caches, so the fresh macOS ccache the sync's build had saved under its own branch was no help to it. `cleanup-pr-caches.yml` already named this at the size limit.

**Fix.** Each cache is restored by `actions/cache/restore@v6` and saved by `actions/cache/save@v6` in a step after Build, with the key the restore computed. The ccache save runs `always()` unless the Build step never ran, and the mozbuild save only when the job passes. A new `prune-caches` job, the only one with `actions: write` and with no checkout, deletes the older `ccache-` and `mozbuild-` entries of its leg on its ref, only those whose run id is lower than its own and only once an entry of its own run exists, so two overlapping runs (`build.yml` has no `concurrency:` group) cannot delete each other's newer entry. Not done: raising the timeout, which would hide the cold start and cost four hours a cold build.

**Evidence.** Seven new tests in `ci/tests/test_ci.py` failed on `main`'s `build.yml` (`7 failed`) and pass with the change; one runs the prune script against a fake `gh`. Two Windows builds dispatched in a row from the branch at `26b29241`: run 44194617745 restored `main`'s entries, hit about 99% (cumulative 4418 of 8922 over the restored counters of 3 of 4461) and saved `ccache-windows-x86_64-...-44194617745` and the mozbuild one; run 44203567013 restored exactly those (`Cache restored from key: ...-44194617745`), hit about 99% (cumulative 8833 of 13383; this run 4415 of 4461 by subtraction), and its `prune-caches` job deleted caches 10694812530 and 10694838823, the first run's two entries. After it, the branch holds one `ccache-` and one `mozbuild-` entry, both from run 44203567013. Tests on the PR: run 44194697552, success.

**What misled the investigation.** The 188 minutes in the Build step's comment was the slowest build seen so far, not a bound: cold builds took 163, 174 and 237 minutes for the same 4109 or 4110 compile misses, the slowest on a newer runner image (one sample, so image and runner variance are not separated). And a build on a branch restores `main`'s entries through the default-branch fallback, so a branch build can run warm while `main`'s own build is cold.

## #498: `cpu={'manufacturer': 'amd'}` was refused on a 10-core host with no word about where the 10 came from

**Fixed by:** the PR that refs #498. **Found by:** a local run of `cpu-vendor-estimates.py` on a 10-core Apple Silicon Mac, against the macOS arm64 package of main `b074a8ce` (build run 44055830400).

**Symptom.** `ValueError: cpu={'manufacturer': 'amd'}: CPU amd x86 with hardwareConcurrency 10, which only an Intel CPU reports`, raised from `render()` before a browser started. The guard read it as a red.

**Root cause.** Two rules that are each right meet on a host whose core count is Intel-only. `fix_hardware_concurrency` (`fingerprints.py`) sets `navigator.hardwareConcurrency` to the host's count, because a page that times parallel workers measures the real one; a drawn count survives only when `pin_cpu_cores` pins the browser (Linux and Windows, off by default). `coherence.cpu_conflict` refuses an x86 vendor other than Intel beside 10, 14, 18, 22 or 28 (#446). So on macOS, and on Linux and Windows without pinning, AMD is undrawable on such a host. The refusal was correct and its message gave no sign that the count was the host's, and macOS has no supported way out.

**Fix.** The refusal stays: drawing an AMD-compatible count below the host's would put `navigator.hardwareConcurrency` out of line with the parallelism a page measures (the drift `fix_hardware_concurrency` removes). `core_count_note` (both launchers) adds where the count came from and what changes it: the caller's own config, `pin_cpu_cores` (named where it can work), or a host that cannot pin. The guard asks the launcher's own rule (`core_count_refusal`) before each vendor's launch and reports an undrawable vendor as not applicable with that reason. Rejected: drawing the next lower table entry (8 on a 10-core host), for the reason above.

**Evidence.** Red: three Python tests (`test_a_refusal_*` in `test_amd_igpu_cores.py`), four TypeScript tests (`amd-igpu-cores.test.ts`, run against main's source) and two guard tests (`ci/tests/test_ci.py`, `cpu_vendor_guard`) failed on the old message and on `render` being called for AMD at 10 cores. Green after.

**What misled the investigation.** The guard passed on the hosted macOS runner, whose core count AMD reports, so it read as a flake of a loaded Mac rather than a host property.

## #497: the host GPU probe failed a launch at 30 s on a loaded Windows runner

**Fixed by:** the PR that refs #497. **Found by:** e2e run 44089875316, job 134062178121 (Windows, build 44055836267, main `b074a8ce`), a never-merged probe for #370 that launched Camoufox repeatedly.

**Symptom.** `TimeoutError: Host GPU probe timed out after 30 s while launching C:\...\camoufox.exe. The browser did not answer the WebGL probe; check that the display accepts X connections.` The launch failed before the browser under test started, on a host with no X display.

**Root cause.** Two things, one a cause and one an exposure.

- *The bound.* `HOST_GPU_PROBE_TIMEOUT_S = 30.0` bounds the whole probe child: interpreter start, the Playwright driver, `firefox.launch`, `new_page`, the WebGL read and the close. Measured on a hosted Windows runner (e2e run 44210677827, job 134490574929, the same build, a never-merged timing probe that times those phases in a child like `_read_host_gpu`): alone, a median 12.6 s and at most 19.1 s over 8 probes, of which `new_page` is 8.1 s (the WebGL read itself is 0.03 s); four at once, a median 35.9 s and at most 80.3 s, 31 of 32 over 30 s; beside 8 busy processes, a median 38.7 s and at most 48.2 s, 8 of 8 over 30 s. No probe failed. So 30 s fails a healthy probe whenever the host is busy.
- *The cache key.* `host_gpu` keyed `_host_gpu`'s `lru_cache` on the whole environment except `CAMOU_*` and `FONTCONFIG_FILE`. The failing job gave each launch its own `MOZ_LOG_FILE`, so every launch ran its own probe: the failed one was the fifth. With a stable key it would have run one.

**Fix.** `HOST_GPU_PROBE_TIMEOUT_S` and the TypeScript `HOST_GPU_PROBE_TIMEOUT_MS` are 120 s, 1.5 times the slowest healthy probe measured, and a browser that never answers still fails with its own message (rule `host-gpu-probe-timeout`). `MOZ_LOG*` joins the variables the key ignores, in both launchers. The message names an X display only on Linux. Rejected: an allow-list of the variables that choose a device (`DISPLAY`, Mesa and NVIDIA selectors). The launcher writes `DISPLAY`, `GDK_BACKEND`, `WAYLAND_DISPLAY` and `MOZ_ENABLE_WAYLAND` itself, but the drivers' own selectors cannot be listed from this repo, and a miss would claim a stale GPU silently; a missed name in the ignore list costs one more probe.

**Not explained.** Why the probe that failed ran past 30 s on a runner whose other launches took about 15 s. The measurement shows load can do it; it does not show load did. This fix removes the exposure, not that cause. One hosted Windows runner type was measured; Linux and macOS were not.

**Evidence.** Red: `test_a_per_launch_log_file_does_not_run_another_probe` and the Windows and macOS cases of `test_a_timed_out_probe_names_a_display_only_where_there_is_one` (Python), their TypeScript twins, and `test_the_host_gpu_probe_outlasts_a_loaded_runner` / the bound assertions in `host-rendering.test.ts` failed on main's source. Green after.

**What misled the investigation.** The probe measured wall time per child from the parent while collecting children in order, so a child that had already finished read as late as the one collected before it (up to 18 s extra in one batch). The phase marks come from the child's own clock; the table above sums those.

## #493: preflight passed `--output-sync` to the Make 3.81 that macOS ships

**Fixed by:** the PR that refs #493. **Found by:** `ci/tests/test_preflight.py` on a macOS host.

**Symptom.** `test_an_object_from_an_earlier_run_is_compiled_again` raised `SystemExit: 1` on macOS and passed on Linux CI. `make -C browser preflight` stopped at the same line.

**Root cause.** `compile_objects` ran `make ... --output-sync=target`. `/usr/bin/make` on macOS is GNU Make 3.81, and `--output-sync` first appeared in 4.0, so it fails with `unrecognized option` before reading the makefile. `install-deps.sh` relied on the Command Line Tools for `make`, so a host set up as documented had 3.81. Linux runners have Make 4 or newer, which hid it.

**Fix.** `gnu_make()` picks the first of `gmake` and `make` that is GNU Make 4.0 or newer, and exits with the versions it found and the `install-deps.sh` fix when none is. `install-deps.sh` installs Homebrew's `make`, which provides `gmake`, so no shell profile or PATH change is needed. No fallback drops `--output-sync`.

**Evidence.** The three new unit tests stub `--version` output (3.81, 4.3, 4.4.1) and failed on import before `gnu_make` existed. With only `/usr/bin/make` on PATH, the real preflight test exits with `error: preflight needs GNU Make 4.0 or newer for --output-sync, but make is GNU Make 3.81. ...`; with Homebrew's `gmake` on PATH it passes.

**What misled the investigation.** Putting Homebrew's `gnubin` first on PATH made the test pass, which pointed at a test-environment fix; the shipped `make -C browser preflight` has the same flaw.

## #370, #494: a spoofed voice's `end` reported the nominal duration, and the guard bounded the runner

**Fixed by:** the PR that refs #370 and #494. **Found by:** the Windows e2e step "Spoofed voices reach the page (#313)": `end` 6166 ms after `start` (run 41272143411, job 124749161790), then 4142 ms on main's build (run 44071385094, job 133998632618), against a 4000 ms ceiling.

**Symptom.** `spoofed-voice-speaks.py` failed now and then on Windows only: `FAIL: end came 4142ms after start, expected about 2000ms (... the page's event loop lagged up to 2ms)`.

**Root cause.** Two things, one in the guard and one in the product.
- The guard's 1500-4000 ms window had no reference. A spoofed voice's `end` comes from a 2 s delayed runnable on the parent's main thread, in `voice-spoofing.patch`'s `SpeakImpl` branch for a voice with no service. Every engine's `end`, SAPI's included, leaves through `SpeechTaskParent::DispatchEndImpl`'s `SendOnEnd` on that same thread, so a busy parent delays stock's `end` too. Measured with `MOZ_LOG=SpeechSynthesis:5,timestamp,sync` on main's Windows build, the parent ran that runnable 56 ms to 14.5 s late on the first utterance after each launch, and 0-3 ms late on the later ones (run 44084344153, job 134043585700; #496). The page's own lag never showed it, because the probe can only watch the content process.
- The product: the runnable passed the nominal `elapsed`, 2.0 s, to `DispatchEnd` however late it ran. SAPI passes `TimeStamp::Now() - mStartingTime` (`SapiService.cpp:52-53, 135`). So under a parent stall, a page that compared `event.elapsedTime` with its own clock saw 2.0 s against about 4.1 s, where stock would report about 4.1 s (#494).

**Fix.**
- `SpeakImpl` stamps the start before `Init` and `DispatchStart`, as `SapiCallback` does in its constructor. The runnable reports `(TimeStamp::Now() - start).ToSeconds()`. The delay stays nominal.
- The guard keeps the 1500 ms floor, the old same-tick tell. It drops the ceiling and checks that `elapsedTime` matches the page's span within the page's lag plus `HOPS_MS` (100). It waits `WAIT_MS` (33 s) for `end`, and a wait that expires is its own failure line.
- Both constants come from measurements on main's build, cited in the docstring:
  - `HOPS_MS` is twice the largest span-to-parent-interval difference measured: 49 ms over 143 utterances in two Windows runs and a local macOS run.
  - `WAIT_MS` is twice the longest parent interval, 16.5 s.
- The patch was hand-edited. On pristine Firefox 159.0 files, it is byte-identical to the regenerated diff, and GNU patch's `--dry-run` applies it cleanly.

**Evidence.**
- Red, on the fork.3 macOS build (whose voice patches equal main's), locally. A negative control stalled the parent with one Juggler `setCookies` of 120000 cookies, sent 1 s after `speak()`. The stall covered the deadline in one run, and the new check failed: span 3025 ms, `elapsedTime` 2000 ms, page lag 1 ms. The old ceiling would have passed that run. A stall that missed the deadline left `end` at 2000 ms and passed. Idle runs pass on the old build too: with no stall, the two agree.
- Green: Tests on the PR, where the Linux guard runs a Windows identity through the spoofed branch, and a Windows e2e on a build of the branch. Both are in the PR.

**What misled the investigation.** The guard printed the page's event-loop lag as if it covered the whole path. A lag of 2 ms read as "the page was fine, so the browser was slow for no reason". The stalled side was the parent's main thread, which the page cannot see. Stock Firefox could not serve as the reference on the hosted Windows runner: its SAPI voices returned `error` on every utterance there (#496).

## #430: `popup-window-size` asked a hosted Windows or macOS monitor for a 1366 px window

**Fixed by:** the PR that refs #430. **Found by:** Windows patch-guard probe run 42888796068 (job 130084161444) and macOS probe run 42923629488 (job 130204462226).

**Symptom.** The guard failed before the browser started: `ValueError: window.outerWidth 1366 at display scale 1 needs 1366 pixels, but this monitor has 1024` (Windows), `... has 1280` (macOS). Every probe on those hosts ended red on it.

**Root cause.** The guard pinned one identity for every host: a 1920x1080 screen and a 1366x728 window. Its headful arm opens that window, and the launcher refuses one the monitor cannot hold (`utils.py`, the `needs ... pixels, but this monitor has` check). The check is on the pinned `config`, which the launcher keeps as given: a `Screen(max_width=, max_height=)` bound shapes a generated identity and does not shrink a caller's keys, so the option the issue names cannot rescue a pinned config.

**Fix.** The guard sizes its identity from the monitor, read as the launcher reads it (`get_screen_cons`, which `launch_options` uses for its own bound). The screen is the monitor's, at most 1920x1080, and the window is 1366x728 or the largest that leaves room for the claimed position (123, 45), so the launcher does not clamp it. Its subject does not depend on 1366: the popup asks for 400x300, the main window must answer with the identity's own, larger size, and an iframe with its own. Not marked not applicable. The guard exits `SETUP-INVALID` when the monitor leaves a content area no larger than the popup's request, because then a popup that took the identity's size would read as the size it asked for.

**Evidence.** `launch_options(headless=False, config=...)` with the monitor's size mocked, old pinned config against the new identity: at 1024x768 and 1280x720 the old config raises the error above and the new identity is accepted (901x723 and 1157x675 windows) with every pinned key reaching the browser unchanged; at 1400x900 and above both are accepted. The guard's own result on a Windows build is in the PR.

**What misled the investigation.** The issue lists `Screen(max_width=1024, max_height=768)` as the fix; it does not apply to a pinned identity. The guard passed on Linux, whose Xvfb is 1400 px wide and holds the window, so the failure looked platform-specific rather than monitor-size-specific.

## #489: the native suite wrote to the developer's real camoufox cache

**Fixed by:** the PR that refs #489. **Found by:** two files in a developer's `~/Library/Caches/camoufox/fontconfig` after a local run of `browser/tests/native` (2026-11-16).

**Symptom.** `fonts-<hash>.conf` files appeared in the real cache, one per run.

**Root cause.** `browser/tests/native/conftest.py` set no cache location, and `test_build_tester_fontconfig.py` redirected only `XDG_CACHE_HOME`, per test. `pkgman.INSTALL_DIR` is `Path(user_cache_dir("camoufox"))` evaluated once, on the first import of `camoufox` (`pkgman.py:64`), and `utils._generate_fontconfig` writes under it. In a directory run another test module has imported `camoufox` by then, so the monkeypatch changed nothing. Alone, the test wrote nothing, which is why it looked safe.

**Fix.** The #280 isolation moved out of `python/tests/conftest.py` into `python/tests/cache_root.py`, which both suites now use (the native one loads it by file path): a temp root for `HOME`, `USERPROFILE`, `LOCALAPPDATA` and `XDG_CACHE_HOME` before `camoufox` is imported, a session-start check that aborts the run when a cache constant is outside the root, and removal of the root at the end. `test_cache_isolation.py` joins the `rules` subset of `ci/run_native.py`. Not copied from the Python suite: the per-test emptying of the root, which the native tests do not need.

**Evidence.** All with a scratch `HOME`, counting files under `$HOME/Library/Caches/camoufox`:
- Red: `test_cache_isolation.py` before the fix, 5 failed. The directory run from `browser/tests/native`, 1 file written.
- Green: 7 passed. The same directory run, 0 files (the same 3 failures and 51 errors as before, which need a browser and Linux).
- `python3 -m ci.run_pythonlib` after moving the Python suite onto the shared module: 952 passed, 0 failed.
- Importing `camoufox` before the conftest, so a cache path escapes: the run aborts with `ERROR: cache paths outside the test root ...`, exit 4, before any test.

**What misled the investigation.** The test passed alone and wrote nothing. The failure needs another module to have imported `camoufox` first. The first version of this fix put `python/tests` first on `sys.path`, so `from conftest import fd_count, settle` in two native tests found the Python suite's conftest (Tests run 43993220442, job 133755483170: `ImportError: cannot import name 'fd_count' from 'conftest'`). Those imports sit inside test bodies that need a browser, so a local run without one never reached them. The native conftest now loads `cache_root.py` by file path under the name `camoufox_cache_root`, so `python/tests` is never on `sys.path` and nothing depends on the order of two modules both named `conftest`; `isolate()` runs once per process (a second import of the native conftest must not move the cache again), and `test_the_tests_still_import_this_suites_conftest_without_isolating_again` pins it. It was red with `python/tests` first on the path (the first version) and passes without it.

## #491: the `e2e` and `smoke` jobs downloaded the fpgen model during a test

**Fixed by:** the PR that refs #491. **Found by:** Tests run 43988340287 (PR #474, head 92730f20), job 133733057176: `test_open_a_page[pkg]` failed in `drv.launch()` with `HTTPError: 502 ... model-2/2026/model-release.zip`.

**Symptom.** One journey red on a GitHub 502, 124 others green.

**Root cause.** The `e2e` job of `tests.yml` installs the package (`pip install -e 'python[geoip]'`) and never ran `./.github/actions/fpgen-model`. b8db9556 replaced the pin step nine jobs already had with the action, and this job was not one of them, so it had none to replace. Without the model in place, `fpgen_model.ensure_fpgen_model` installs the pinned one on first use (checked against the sha256), uncached and inside the test that launches first. `smoke.yml`'s `smoke` job had the same gap. The README said every job gets the action; nothing checked it.

**Fix.** Both jobs run the action after installing the package (`smoke` gets an install step of its own before it, because its guards each install in their own step). `ci/tests/test_ci.py::test_every_job_that_installs_the_package_installs_the_pinned_fpgen_model` reads every workflow, finds the jobs whose steps `pip install` the repo's `python` package, and fails for one that neither uses the action nor runs `pin-fpgen-model.py`. The one exemption is `release.yml`'s `build-browser`, which imports only the font helpers.

**Evidence.** Red on the unchanged workflows: `jobs that install the package without ./.github/actions/fpgen-model: ['smoke.yml:smoke', 'tests.yml:e2e']`. Green after: `python3 -m pytest ci/tests`, 387 passed, 1 skipped. The Tests run of the PR shows the `e2e` job restoring the archive from the cache. The `smoke` job is dispatch-only and was not run.

**What misled the investigation.** The 502 trace names `ensure_fpgen_model`, which looks like the pin working; it was the fallback working. Only the job's steps showed the action missing.

## #467: `HumanDelay` clamped its draws, leaving a spike on each bound

**Fixed by:** the PR that refs #467. **Found by:** reading `hoverDwell` while fixing #460.

**Symptom.** About 1 of 10 `hoverDwell` draws was exactly 240.0 ms, and every delay with a bound had the same atom.

**Root cause.** `normalDelay` and `logNormalDelay` ended in `Math.min(max, Math.max(min, x))`, which moves every draw beyond a bound onto the bound. The mass on each bound is the untruncated distribution's tail beyond it; from the callers' figures: `keyHold` 0.28% at 50 ms, `keyInterval` 7.8% at 80, `modifierLead` 4.3% at 35, `modifierTrail` 4.2% at 20, `clickHold` 6.3% at 50, `clickGap` 7.9% at 70 and 6.2% at 180, `hoverDwell` 7.1% at 60 and 9.6% at 240 (16.7% on a bound). In 20000 seeded draws per caller the red test counted 55, 1505, 853, 826, 1253, 2792 and 3325 draws on a bound.

**Fix.** A draw outside `[min, max]` is drawn again (`withinBounds`), at most 100 times and then an error. The distribution is truncated: a hard cutoff at each bound, no mass on it.

| Caller | Bounds (ms) | Accepts | Mean draws | P(100 misses) | Cited figure, truncated |
|---|---|---|---|---|---|
| `keyHold` | 50 | 99.72% | 1.003 | 1e-256 | mean 116.25 -> 116.45 |
| `keyInterval` | 80 | 92.24% | 1.084 | 9e-112 | mean 238.66 -> 256.23 |
| `modifierLead` | 35 | 95.72% | 1.045 | 2e-137 | mean 62.5 -> 64.02 |
| `modifierTrail` | 20 | 95.83% | 1.044 | 1e-138 | mean 42.5 -> 43.71 |
| `clickHold` | 50 | 93.68% | 1.067 | 1e-120 | median 95 -> 98.2 |
| `clickGap` | 70 to 180 | 85.92% | 1.164 | 7e-86 | median 110 -> 110.8 |
| `hoverDwell` | 60 to 240 | 83.29% | 1.201 | 2e-78 | median 125 -> 123.1 |

The cap sits far under the worst caller. A source that never lands inside its bounds raises, and does not loop on.

**Why a cutoff is acceptable.** The support limit already existed: no draw was ever beyond a bound, so a page could see "never over 240 ms" before and can now. What goes is the atom, which shows as a repeated exact value (subject to the timer precision under "Not measured"). None of the bounds comes from data: Dhakal et al. (CHI 2018) gives a mean and SD for key holds and intervals; the modifier floors are the minimums of the uniform draws they replaced; the click and dwell bounds are the code's (the 250 ms ceiling's origin is in #460). So there is no recorded figure to move a bound to, and none was changed. A person's dwell has no upper bound; whether `hoverDwell` should lose its ceiling is a product question, not decided here.

**Cost.** Truncating moves a cited mean up where the floor cuts the lower tail. `keyInterval` moves from the cited 238.66 ms to 256.23 ms (+17.6 ms, 7.4%; the clamp gave about 242.6). The others move by 0.2 to 1.5 ms (means) or 0.8 to 3.2 ms (medians); `hoverDwell`'s median moves down 1.9 ms. No parameter was re-solved to restore a cited mean: that would be a new figure without data behind it.

**Red-to-green.** `browser/tests/juggler/delay.test.mjs`: for each caller's figures, 20000 seeded draws must have none on a bound and all inside it (10 of 14 tests failed on the clamp), and a source that never lands inside the bounds must raise. The two older tests that asserted `min(xs) === 50` and `max(xs) === 180` pinned the spike; they now assert no draw on a bound. `click-pacing.test.mjs` (#460's bound on `hoverDwell`) drove constant extreme draws, which can no longer be returned; it now supplies a draw just outside each bound (270 ms, 40 ms) followed by a median draw, and still asserts the wait is within 60 to 240 ms. With the ceiling raised to 300 it fails (`dwell 270 ms`), with the floor lowered to 0 it fails (`dwell 40 ms`).

**Not measured.** Whether a page can resolve a spike at its timer precision. Firefox 159's defaults are `privacy.reduceTimerPrecision` true at 1000 microseconds with jitter, and nothing in this repo overrides them, so a spike at 240.0 ms would be resolvable to about a millisecond; that is a reading of the defaults, not a measurement in Camoufox.

**What misled the investigation.** The earlier arithmetic counted only the 240 ms ceiling (9.6%) and not the floor (7.1%) of `hoverDwell`, and the clamp had kept every cited median exactly, which made it look harmless; a truncation does not.

**Since the 4c909d69 upstream sync.** Upstream removed the click hold, double-click gap and hover dwell, and `logNormalDelay` with them (daijro/camoufox#1000). The redraw stays on `normalDelay`, whose key and modifier callers remain; `keyInterval` would put 7.8% of its draws on its 80 ms floor under a clamp. `delay.test.mjs` keeps the per-caller check for those callers.

## #472: a humanized edge exit came 19-28 ms after the last mousemove, not one sample after it

**Symptom.** `humanize-mouse-trajectory.py`'s edge-exit arms, default prefs included, now and then flagged an exit placed as stock places it (last move on the edge or 2 px inside, exit 1-3 px past) but 21-53 ms after the last mousemove. That is over the guard's one-frame bound. Hosted macOS job 132694087736 (fork.3): `[[(1686, 0), (1686, -3), 24], [(53, 0), (53, -3), 24]]`.

**Root cause.**
- `MouseDispatch.sendTrajectoryAcked` sent the exit (`leaveContent`) only after `send()` had the renderer's ack for the move before it. That ack is fired by `BrowserChild::RecvRealMouseMoveEvent` (`input-coalescing-parity.patch`) on the content main thread.
- Both events are stamped when the parent dispatches them, so the gap the page reads included however long that thread took to take the IPC message.
- With `dump()` lines in the crossing branch (fork.3 macOS build, arm64 Mac, four runs), every flagged exit left from a step lying on the edge itself: `_crossing` returned `ms 0` and `last null`, and the step's ack took 22-28 ms. Over all 70 crossings the ack took 7 ms or less in 63 and 19-28 ms in 7.
- Stock on X11 times both events from the X server's motion and leave events, one pointer sample apart, and never waits on the content process between them.
- Which work holds the content main thread in the slow cases was not measured.

**Fix.**
- The exit goes out as soon as the page's last move is dispatched, and that move's ack is awaited after it. `send()` records the pixel at dispatch.
- Only that last move is unacked when the exit goes. `RealMouseMoveEvent` is `[Compress]` (`PBrowser.ipdl`), so a move still queued when the next arrives is replaced and its ack never comes. A step before an interpolated `last` point is therefore still acked first.
- The exit (`RealMouseEnterExitWidgetEvent`, the same input priority) cannot overtake the move: `BrowserChild::RecvRealMouseButtonEvent` flushes coalesced moves before it.
- The step returns the last move's ack, and `Pacer.play` awaits each step, so nothing more is dispatched until that ack resolves. An unacked move still costs the 5 s deadline, now after the exit.

Rejected: dropping the ack, which is the deadlock bound (`docs/input-dispatch.md`), and widening the guard's one-frame bound.

**Evidence.** `browser/tests/juggler/edge-exit.test.mjs` drives `sendTrajectoryAcked` with acks the test releases. It covers an edge step, and a crossing with an interpolated `last` point. Before the fix both fail: the exit is not dispatched until the ack is released. After it both pass, and they also pin that nothing follows the exit until that ack resolves.

**What misled.** The issue first blamed `send()` skipping `_crossing`'s `last` point. The instrumented runs showed it was never skipped, in 39 crossings where it could have been.

**Since the 4c909d69 upstream sync.** Upstream removed humanization from the browser (daijro/camoufox#1000), and with it the code this entry fixed (`sendTrajectoryAcked`, `_crossing`, `leaveContent`). `edge-exit.test.mjs` went with it.

## #469: `popup-covered-click` took the date picker's rect before it had its real one

**Fixed by:** the PR that refs #469. **Found by:** Tests run 43947261469 (PR #474, head 702f6c85), job 133590159488, the display arm: `FAIL: :0: the picker [0, 0, 1, 1] covers none of the page [0, 85, 1280, 683]`.

**Symptom.** One red on main's code, on the Xvfb arm the pre-#483 diagnostics had not measured. The headless arm had passed in the same run.

**Root cause.** #483 made the guard wait until the picker was `open` with a non-zero width and height. `MouseDispatch._popupAt` skips a popup only when a side is 0, and that is not enough to tell the picker has its real rect. Measured with a recorder on a draft diagnostic PR (#484, never merged), run 43956846664 (job 133617160042, head 476040e0), both arms in parallel, 141 launches each, polling the panel from the click until its rect stopped changing for a second:

- Display arm, 1 of 141: state `open` with the rect `[0, 0, 0.8, 0.8]` for 13 ms (t=13 to 26 ms, 4 reads about 1.7 ms apart), then `[0, 107.2, 273.6, 302.4]` from t=26 ms for the remaining second. The page's content rect was `[0, 84.8, 1024, 723.2]` in every read. The red above is the same with `[0, 0, 1, 1]`.
- Headless arm: 0 of 141 had a non-final rect at the first `open` read. That does not show it cannot happen there.
- Time to the final rect: headless median 25 ms, p95 47, max 67; display median 32 ms, p95 57, max 79. After the first read that covers a point of the page, the rect never changed again in any of the 282 launches.
- The old check accepted the transient 1 of 141 times on display, 0 of 141 headless. A rect at the origin cannot cover a point of the page, whose content starts below the browser chrome (y 84.8 to 85), so "covers a point of the page" refuses it. Two consecutive agreeing reads would not have: the transient held 4 of them.

A reading, not a finding: the X11 popup window exists before it is sized and placed. Not measured: a launch where the transient covers a point of the page, which cannot happen while the content starts below y 84.

**Fix.** `open_point` returns the point the picker covers only when its state is `open` and its rect covers a point of the page; `wait_open` polls for it inside its 10 s deadline and returns the last read, which the failure prints. The point is rounded to whole pixels (a fractional rect gave `88.39999999999999`, which the page's `clientY` comparison could never match, so a move the page did see would have read as covered). The guard's per-arm checks are one function, `check`, so a loop can count them. No sleep-and-hope, no retry of the probe, no widened tolerance.

**Red-to-green.** `ci/tests/test_popup_covered_click.py`: the `[0, 0, 1, 1]` read from job 133590159488, the `[0, 0, 0.8, 0.8]` read from job 133617160042, a `[0, 0, 0, 0]` read, a `showing` read and no read all give no point (6 failed before the fix, none after); an open real rect gives its point.

**Evidence on the fix.** A loop of the guard's own `probe` and `check` on both arms, on a draft diagnostic PR (#485, never merged), two runs of the same guard code: Tests run 43965887255 (job 133648534379, head 538dc375) and run 43974154518 (job 133676708463, head c919854d). Headless 97 + 136 = 233 launches, Xvfb display 96 + 135 = 231, **0 failure lines on either arm**. The guard file is byte-identical to the one in this PR. That is 0 of 231 on the arm that went red, against the 1 of 141 the unfixed readiness check accepted; at 231 launches a true rate of 1 in 141 would have shown zero about 20% of the time, so this lowers the rate and does not prove it gone.

**What misled the investigation.** "What `_popupAt` tests" read as a readiness condition for the guard, and one green launch of the #483 head read as evidence of both arms. The first sequence diagnostic (run 43954923610) measured nothing: it replaced the guard file, and the guard's own unit tests, which import it, failed in Static checks.

## #460: `driven-dblclick-gap` read a first press 255 ms after the pointer arrived, against a 250 ms ceiling the dwell's own clamp sits next to

**Fixed by:** the PR that refs #460. **Found by:** the Windows patch-guard probe, e2e run 43674869097 (Windows build run 43538462122, job 132692726313): `locator.dblclick: first press 255 ms after the pointer reached the button, want 50-250`.

**Symptom.** One red in a run that passed 31 of 33 guards; the same guard passed in fork.3's Windows probe and in main's e2e journeys.

**Root cause.** `hoverDwell()` is `logNormalDelay(125, 0.5, 60, 240)`, and `logNormalDelay` clamps. P(draw above 240) = P(z > ln(240/125)/0.5 = 1.30), about 9.6%, so about one dwell in ten is exactly 240 ms. The parent counts that wait exactly from the move's arrival (`PageHandler._arrivedAt`); the guard reads the page's `mouseover` to first `mousedown` timestamps, which add the timer's lateness and the press's delivery lag (0 to 2 ms warm, diag-75; 70 to 210 ms on a cold or loaded parent, #419). 240 plus a lag over 10 ms is above 250. The browser never drew above 240: its contract held. The ceiling was the defect: 250 came from one XTest-on-Xvfb reading of stock Firefox (`driven-click-hold.py`, `PageHandler.js`), a tool's timing and not a person's bound, and the guard cannot separate the draw from the lag in a page-side reading.

**Fix.** The guard keeps the 50 ms floor, the 60-200 ms release-to-press gap, the 450 ms press-to-press bound and the one-`dblclick` check, and drops the ceiling. The #419 regression the ceiling caught (a dwell counted from the queue ack, up to 225 ms long) is pinned deterministically instead: `browser/tests/juggler/click-pacing.test.mjs` runs `PageHandler._clickPacing` on a virtual clock with a median draw and a move whose queue ack came 10 ms before the page had it, and expects 125 ms from `_arrivedAt`. A second test drives the draw to both extremes (`Math.random` near 0 and near 1) and asserts the wait stays within 60 and 240 ms, so a change to `hoverDwell`'s bounds goes red; it bounds the wait and does not pin the clamp's point mass (#467). With the ceiling raised to 300 it fails (`dwell 300 ms`), and with the floor lowered to 0 it fails (`dwell 3.04 ms`).

**Not done.** Not a widened ceiling, a retry or a lower `hoverDwell` max (200 would put more mass at the clamp). The clamp's own point mass, a fingerprint, is #467.

**Red-to-green.** With `_clickPacing` counting from `_movedAt` (the pre-#419 code) the new test fails (`actual: 115, expected: 125`); on the current code it passes (`node --test browser/tests/juggler/click-pacing.test.mjs`, 3 of 3). One green guard run proves little against timing; the unit test is the contract evidence.

**What misled.** The guard's 250 read as a stock-derived limit on the product, and the #419 note ("if the tail ever shows without uBO, the ceiling's design is the next question") pointed at the timer, not at the 10 ms between the clamp and the ceiling.

**Since the 4c909d69 upstream sync.** Upstream removed humanization from the browser (daijro/camoufox#1000), and with it the code this entry fixed (the hover dwell and double-click gap). `driven-dblclick-gap.py` and `click-pacing.test.mjs` went with it.

## #451: at 105% text scale a move to the content's edge row stalled 5 s and reached the page as a mouseout

**Symptom.** The `ui.textScaleFactor: 105` arm of `humanize-mouse-trajectory.py`, added by the upstream sync (df9ca115), failed on Windows (job 132037002566) and on macOS (job 132330070472). Every flagged exit was at `y = 0`, 12-67 ms after the last mousemove. The default-prefs arm passed, and so did Linux.

**Root cause.** Not the trajectory and not the platform's exit. The flagged "exits" were Juggler's own mousemoves back into the page, which the widget hit-tested as chrome:
- `MouseDispatch._measured` snapped points onto whole CSS pixels inside the browser (`Math.ceil(boundingBox.top)`). `jugglerSendMouseEvent` rounds a CSS point to app units and then to a device pixel (`nsContentUtils::ToWidgetPoint`), and the widget hit-tests that pixel.
- Text at 105% is applied as full zoom (`browser.display.os-zoom-behavior` 1, `LookAndFeel::SystemZoomSettings`), so at an identity ratio of 1 the chrome has 57 app units per device pixel. Measured on a macOS host: content top 84.95 CSS, which is device 89.42; relative `y = 0` snapped to CSS 85, device 89.47, row 89, still chrome.
- The parent sent the page an exit at that point, which reads as a mouseout at `y = 0`. No ack came, so `sendAcked` waited its 5 s deadline. Juggler logged `mousemove at (1824, 0) was not delivered to the renderer after 5000ms`, and each re-entry `mouseover` came about 5 s after its "exit".
- A plain `page.mouse.move(x, 0)` did the same: 5.0 s and a mouseout, under each of the windows, macos and linux identities when the drawn ratio was 1. The bottom row failed the same way when the content's bottom fell on a device-pixel boundary (815.1 CSS, 48906 app units, device 858.0).
- `leaveContent` floored in CSS pixels. Past a far edge it could floor back onto the content's last column.

Why the arm passed on Linux and at the default prefs: the chrome's scale is the identity's `devicePixelRatio` times the text scale. At a whole scale, whole CSS pixels are whole device pixels. A drawn ratio of 1.5 gives 38 app units at 105%: top 84.633 is device 133.63, and the snap to CSS 85 is device 134.21, row 134, inside. Whether the snap lands inside is an accident of the content top's fraction and the scale, as #751 was of the top alone.

**Fix.** `MouseDispatch._devicePixelsIn` snaps in device pixels, from the chrome's app units per device pixel (`toTopLevelWidgetRect(0, 0, 1, 1)`). The snap applies to the viewport bounds, to `_isShown`'s clip, and to `leaveContent`, which now goes at least one device pixel past the snapped edge. At a whole scale the bounds are unchanged.

**Evidence.** `mouse-boundary-sweep.py` gained a non-humanized arm at text 105% with the ratio pinned to 1, per spoofed OS. Measured on an arm64 Mac with the `v159.0-beta.35-fork.3` macOS build, whose browser inputs are main's, and the same build with only `MouseDispatch.js` replaced in `omni.ja`:
- Before, in two runs: 20 coordinates each time, all reading `dispatched, but the page saw no mousemove`. The first run failed all three arms. The second failed the windows and macos arms (`y = 0` and `h - 1`) and passed a linux draw at 1344x633, whose geometry was not logged.
- After: every arm passed, 9 of 9. An earlier version of the sweep, which also had humanized 105% arms, passed 12 of 12.
- Without the ratio pin, 2 of 3 non-humanized arms failed in each of two runs, 15 coordinates each. In the run that logged the scale, the failing draws were at 57 app units and the passing one, a linux draw at ratio 1.5, at 38.
- The humanized 105% arms passed on both builds, so the shipped arm is non-humanized: a humanized move's own points reach the page before its destination, and the sweep counts any mousemove.
- `humanize-mouse-trajectory.py`: the 105% arm's `y = 0` exits appeared in 4 of 4 runs before, and in none of 2 completed runs after. Its remaining failures, on both builds and at the default prefs too, are exits placed correctly but more than a frame after the last mousemove. That is #472, a separate mechanism.

**What misled.** The guard printed each flagged mouseout beside the last mousemove before it, so a failed re-entry read as an exit placed a pixel short and a frame late. The probe's `over` timestamps, 5 s after each "exit", and Juggler's own `WARN` lines showed the 5 s waits. `mouse-boundary-sweep.py` exists for this class, but it swept only the default prefs. Its humanized arms count any mousemove, so they could not see a dropped destination.

**Since the 4c909d69 upstream sync.** `_isShown` and `leaveContent` went with upstream's removal of the in-browser trajectory (daijro/camoufox#1000). The device-pixel snap in `MouseDispatch._measured` stays, since every `Page.dispatchMouseEvent` still converts through it, and so does the 105% arm of `mouse-boundary-sweep.py`.

## #469: `popup-covered-click` moved to a point the date picker did not cover, and read a dropped move as a covered one

**Fixed by:** the PR that refs #469. **Found by:** the Linux Tests runs 43848662716 (job 133238009854) and 43861605376, both the headless arm of "Patch guards: stock parity": `FAIL: headless: the picker did not open over #t: ['picker', 'mousedown', 'mouseup', 'click', 'mousedown', 'mouseup', 'click']`.

**Symptom.** 2 reds in about 9 parity jobs (7 green on main). The page logged `picker`, the guard then waited its 30 s deadline for a move to stop reaching the page, and the two clicks landed on the page.

**Root cause.** The picker did open: in three reds the panel's state was `open`. The guard assumed it covers `#t`, a fixed point of the page (client (150..170, 90)), and that is false when the panel is shifted. Diagnostic runs on a draft PR (#471, never merged), Linux headless, read the panel's screen rect and the window's inner screen origin through Marionette for every launch. In run 43906858431 (108 launches, job 133441633590): 107 greens had the panel's x equal to the window's x and its anchored right edge at or before 1366; the red (launch 25) had a window 1262x1384 at screen (1298, 44), the panel at x 1092..1366, 206 px left of the window, so the move point (screen x 1448..1468) was outside it. Firefox 159's headless screen is 1366x768 by default (`widget/headless/HeadlessScreenHelper.cpp`), and the red's panel ends exactly at 1366: it looks clamped to the real screen while the window sits at the identity's position. That is a reading of the numbers; #481 holds it. The two earlier reds (run 43895299280, launches 28 and 35) show the same panel rect and window size.

The same guard read a move Juggler never delivered as one a popup took: its `wait_covered` stopped when the page did not see a move. In the two diagnostic runs 11 of 112 and 13 of 108 launches had the first move at (150, 90) dropped after the 5 s ack deadline (`mousemove ... was not delivered to the renderer after 5000ms; dropping it`), so about one launch in ten passed without testing anything. The product side of that is #480; it does not follow window size.

**Fix.** The guard waits until the picker is open and sized (`picker_ready`, what `MouseDispatch._popupAt` tests), reads its screen rect and the page's content rect from the browser (Marionette, the shared `helpers.Marionette`), and moves and clicks at a point inside both (`covered_point`, the weekday-names row of the picker, where a click selects nothing; a day cell closes the picker and the second click then reaches the page). A move that waits out the ack deadline fails as its own line (`move_verdict`), and the page's listeners are on the document so a click anywhere is seen. Nothing was retried, no timeout changed, and no window size is pinned.

**Red-to-green.** `ci/tests/test_popup_covered_click.py` fed the red launch's numbers to the guard's decisions: it failed first (the functions did not exist; 4 of 5 failed, and the one that passed shows the old point (150, 90) is outside the red's panel), and passes. A later red-first case, an open panel with a zero-sized rect (launch 69 of the next run), failed then passed. Negative control: aiming the same flow at a point the panel does not cover fails with `the move ... reached the page` and `the page got clicks`. The fixed guard, Linux headless, 198 launches (Tests run 43919371754, job 133486152985): 196 covered with no page event and both clicks under 2 s, 0 dropped moves, 1 `TargetClosedError` at `Page.goto` (the browser closed during navigation, not understood), and 1 zero-sized panel read, which is what the last test fixes.

**What misled the investigation.** `showPicker()` returning and `picker` in the page log read as "the picker opened over #t"; the panel's rect is chrome UI the page cannot see. Three diagnostic runs measured nothing because Marionette was connected before the first page, and a fourth because `page.close()` discards the window Marionette is attached to. A local macOS read of "focus false, no panel" (a window behind the terminal) and an earlier local build (Firefox 156) pointed at a focus refusal that the CI reds do not show (focus and `canOpenModalPicker` were true in all 112 launches of a headless run).

## #446: an AMD iGPU identity could draw a core count only Intel CPUs report

**Found by:** the coherence tests on a 10-core macOS arm64 host, the upstream sync (#444, #445). `test_generated_identities[windows]`, `[linux]` and `test_every_bundled_preset[windows]`, `[linux]` failed with `Violation(rule='cpu-matches-hardware', detail='CPU amd x86 with hardwareConcurrency 10, which only an Intel CPU reports')`. Upstream at `df9ca115` fails the same way. Tests on `ubuntu-24.04` stayed green.

**Root cause.** Two paths made the pair, and neither asked whether the GPU's CPU vendor can report the count:
- The synthetic draw. `webgl.sample_webgl_for_screen` filtered GPUs with `gpu_fits_machine`, which modelled Intel Macs only (`target_os != 'mac' or ...`), and `gpu_fits_cpu`, which returns True while no `cpu:arch` or `cpu:manufacturer` is set. The GPU is drawn before `set_cpu_default`, so an AMD iGPU (`Radeon HD 3200 Graphics`) passed beside 10, 14, 18, 22 or 28 cores. Seeds 0 to 299 on a 1920x1080 screen at 10 cores drew it 24 times on Windows and 35 on Linux.
- A preset. `fix_hardware_concurrency` replaces the preset's cores with the host's after the preset's GPU is kept, and `drop_incoherent_source_values` only dropped a GPU for `gpu-matches-os` and `intel-mac-hardware`. All 27 AMD iGPU presets of `fingerprint-presets-v150.json` (18 Windows, 9 Linux) carry 2 to 16 cores, so the pair came from a 10-core host and no preset is a data bug: 0 of the 113 and 0 of the 285 stored presets pair an AMD iGPU with an Intel-only count, and `clean-fingerprint-data.py` drops none.

**Why CI was green.** The pythonlib job runs on `ubuntu-24.04` with 4 cores, which no draw makes an Intel-only count, and a Linux identity claims the host's llvmpipe, which fits any CPU.

**The data.** fpgen's recorded core counts behind each iGPU (`model-2/2026`): Radeon HD 3200 reports 2, 6, 8, 12, 16 on Windows and 2, 8, 12, 16 on Linux, never 10, 14, 18, 22 or 28. Intel iGPUs reach 14 and 28 on Windows and 22 on Linux.

**Fix.** `coherence._gpu_cores_misfit` says no machine whose GPU implies one CPU vendor reports a count only the other vendor ships. `gpu_fits_machine` (the sampler's filter), `_check_cpu` (so `validate` sees the pair before any `cpu:*` key is set, which is what `clean-fingerprint-data.py` reads) and `drop_incoherent_source_values` (so a preset's GPU is redrawn, as an Intel Mac IGP is) all use it. The same in TypeScript. A GPU or core count the caller set (`webgl_config`, `navigator.hardwareConcurrency`) is still kept and reported.

**Evidence.** Red then green: `python/tests/test_amd_igpu_cores.py` (12 of 14 failed before the fix) and `typescript/tests/amd-igpu-cores.test.ts` (10 of 12). Each test pins the cores and the GPU draw's seeds, so none reads the host: a runner with 4 cores fails them as a 10-core Mac does. The sampler arms still draw the Radeon at 12 cores, so the filter is no over-reach.

**What misled.** The issue named presets as a possible carrier. The stored presets are clean; the host's core count made the pair. And `_repair_cpu`'s comment ("stays reported") described a pair a launch could not avoid, when the draw could have.

## #458: a NewContext claiming another CPU architecture rendered its launch's CPU

**Found by:** measuring #456 on an arm64 Mac (M1 Pro) with the `v159.0-beta.35-fork.3` macOS release. Each pairing below gave the same result in 3 of 3 rounds:
- an `os="macos"` launch (`general.cpu_identity` 3) gave a `NewContext(os="windows")` (`Win32`, `Win64; x64`, ANGLE AMD/NVIDIA/Intel) and a `NewContext(os="linux")` arm64 Web Audio, `fpjs_sum` 35.74996626004577;
- an `os="windows"` launch gave a `NewContext(os="macos")` (`Apple M1`) x86-64 audio, 35.749972093850374.

**Root cause.** `general.cpu_identity` is a launch pref (`utils.cpu_identity_pref`), so every context computes canvas, audio, Opus, wasm and NaNs as the launch's CPU. `NewContext` drew its identity without regard to it: a context config carries no `cpu:arch`, and nothing compared the GPU's implied CPU with the launch's. Only a `canvas_noise=True` browser reaches this, since `NewContext` refuses another OS otherwise.

**Fix.**
- `NewBrowser` records the launch's `general.cpu_identity` (`attach_cpu_identity`). `launch_cpu_arch` reads it back: 3 is arm, 1 or 2 is x86, and 0 or no record means unconstrained.
- `generate_context_fingerprint(cpu_arch=)` draws the GPU through `sample_webgl_for_screen(cpu=)`. With no `os`, it draws the OS among those with a recorded GPU for the CPU (`webgl.draw_os_for_cpu`, fpgen's own OS weights). It passes #463's Intel Mac conditions for an x86 Mac. It raises `ValueError` when no recorded GPU fits, or when a preset or `webgl_config` claims the other architecture.
- The same in Python and TypeScript.
- `typescript/tests/e2e.test.ts` gave the Windows launch's context the Apple M1 macOS preset, the very pairing this refuses (its first Tests run, 43702099697, failed there). Its contexts now take the Linux and Windows presets.

Tried and dropped:
- Raising whenever the drawn context's arch differs. It is draw-dependent: a Windows launch with a macOS context would raise about 98% of the time, because macOS draws are 196 of 200 ARM.
- The sampler alone. An x86 macOS context then raised 48 of 100, because of the Apple-silicon panel draw (#463, fixed first), and a context with no `os` raised 9 of 100 on x86 and 82 of 100 on ARM. Hence the OS draw.

**Evidence.** Red then green: `python/tests/test_context_cpu_arch.py` and `typescript/tests/context-cpu-arch.test.ts`. Before the fix, 6 Python and 4 TS cases failed with `DID NOT RAISE ValueError` and `assert 'arm' == 'x86'`. After it, 14 of 14 pass in both, 3 runs each. Without the OS draw, the ARM no-`os` case fails again with `No GPU fpgen has recorded from Firefox on win sits beside a arm CPU`. Measured with `generate_context_fingerprint`, 100 draws each:
- arm + macos: 100 Apple M1;
- arm + windows or linux: 100 `ValueError`;
- x86 + macos: 100 Intel Mac;
- no `os`: x86 drew Windows 67, Linux 18, macOS 15; arm drew macOS 100. No errors.

**What misled.** `audio-matches-stock` keyed its expected values on the host (#456), which hid that the same guard never put a context of one architecture on a launch of the other.


## #456: audio-matches-stock expected the host's audio, not the claimed CPU's

**Fixed by:** PR #459. **Found by:** e2e run 43556377935, macOS arm64 leg (job 132330070472), on build 43538465225 (`main` at 30bef255).

**Symptom.** `audio-matches-stock.py` failed all four arms on macOS arm64: `FAIL: default context: {'fpjs_sum': 35.749972093850374, ...} (stock arm64: {'fpjs_sum': 35.74996626004577, ...})`. It passed in fork.2, before the #445 sync.

**Root cause.** The guard keyed `EXPECTED` on the host, `ARCH.get(platform.machine().lower())`. Its launch is `os="linux"`, which always claims an x86 CPU (`general.cpu_identity` 1 or 2), and since #445 `cpu-vendor-estimates.patch` makes an aarch64 build compute as the claimed x86 CPU. So the browser rendered x86-64 audio, as it should, against arm64 expectations. Linux CI hid it, because the host's arch is the claimed one there.

**Fix.** The guard keys `EXPECTED` on each launch's `cpu:arch`, read from the `CAMOU_CONFIG` of the options it builds (`x86` selects `x86_64`, `arm` selects `arm64`). Every context of a launch uses the launch's value, because `general.cpu_identity` is a launch pref. A launch that claims no `cpu:arch` fails. It still goes red: a pref the browser ignores, or emulation turned off, renders arm64 audio against `EXPECTED["x86_64"]` on an arm64 host, and the reverse on an x86 host with an arm claim.

**Evidence.** Red then green: `ci/tests/test_audio_guard_arch.py`. Run against the old selection (`ARCH.get(platform.machine().lower())`), it failed 4 of 8 cases, every host whose arch differs from the claim (`assert 'arm64' == 'x86_64'`). It passes 10 of 10 on the new guard. The arm64 measurement is in the PR.

**What misled.** The observed `fpjs_sum` was exactly `EXPECTED["x86_64"]`, which read like the wrong table was loaded rather than a correct render.

**Not covered.** A `canvas_noise=True` `NewContext` whose CPU architecture differs from its launch's renders the launch's audio: #458.


## #461: the macOS wheel guard assumed a whole-pixel line height

**Fixed by:** the PR that refs #461. **Found by:** Tests run 43681967153 (head 67ae1665, PR #459), `Patch guards: stock parity`, job 132718067021.

**Symptom.** `driven-wheel-notches-macos` failed every arm in one launch: `an arrow key scrolled the scroller 49.5 px`, events of `wheelDeltaY -51` and `MozMousePixelScroll 17` against an expected `-48.0` and `16.0`, and `scrolled 1039.5 px, expected 1008.0`. It had passed on the previous head, with nothing it runs changed.

**Root cause.** The page's line read 16.5 px. `mac_failures` took `line = step // 3`, which floors 49.5 to 16, and required `step % 3 == 0`. Gecko rounds the line to whole pixels for the wheel, `DOMMouseScroll` and `MozMousePixelScroll` values (17) and scrolls its exact height (16.5 px a line: 99 px for six, 1039.5 for 63), so a fractional line failed all three arms against a 16 px expectation.

**Fix.** The expectation follows the line the page reports: `line = step / 3` is the scroll amount, and the events carry `int(line + 0.5)`, the rounding the red readings show (16.5 gives 17). An arrow key's three lines must be a whole number of half pixels. No tolerance, no retry.

**Not shown: why one launch had a 16.5 px line.** Twelve launches of the guard's own identity (`os="macos"`, Tests run 43699379065, job 132768186557) all gave a 17 px line at a device pixel ratio of 1, with identical `sans-serif` and `Helvetica` widths, so the 16.5 px launch did not recur. A half-pixel line is what a device pixel ratio of 2 gives, which a Retina macOS has, but nothing here measured that ratio in the red launch. The guard now follows the line either way, and a launch whose font resolved differently is the fonts guards' to catch.

**Evidence.** `ci/tests/test_wheel_guard_line_height.py` feeds `mac_failures` the red job's readings (a 16.5 px line, events of 17): red on the old code (2 of 4 tests fail, the 16.5 px case and the exact-scroll check), green on the new one. Two negative controls give the same verdict on both: a 17 px line passes, and events that fail to round a 16.5 px line fail.

**What misled the investigation.** The font draw looked like the cause, and every launch drew the same font.


## #463: an Intel Mac identity failed to draw about half the time

**Found by:** measuring #458's NewContext fix: `launch_options(os="macos", cpu={"arch": "x86"}, canvas_noise=True)` failed 21 of 40 times on `main` d2ff7880.

**Symptom.** `ValueError: No recorded mac GPU fits a 1728x1117 screen`, and the same for 1512x982, 1800x1169, 1470x956, 1710x1112 and 2056x1329. Each is a panel only Apple-silicon Macs ship.

**Root cause.** fpgen drew the macOS screen and core count without regard to the claimed CPU. Then `webgl.sample_webgl_for_screen` kept only GPUs that fit both the x86 CPU (`coherence.gpu_fits_cpu`) and that screen (`gpu_fits_machine`, `_intel_mac_misfit`). Beside an Apple-silicon panel no recorded GPU is left.

**Fix.** When `os` is macOS and the `cpu` option resolves to x86, `launch_options` passes `coherence.intel_mac_conditions()` to fpgen: a `screen` predicate that refuses the Apple-silicon panels, and a core count some Intel Mac has. Both are fpgen's own conditions, so no new sampler is needed.

A first version passed the screen predicate beside the display bound (`Screen.as_conditions()`, predicates on `screen.width` and `screen.height`). fpgen called the node predicate but ignored its answer beside the field predicates. Headful on a 1512x982 display, it still failed 24 of 40. So `generate_fingerprint` now folds the bound into the one `screen` predicate. fpgen-js behaves the same way, and the TypeScript launcher does the same.

**Evidence.**
- Red then green: `python/tests/test_intel_mac_draw.py` and `typescript/tests/intel-mac-draw.test.ts`, 30 launches per case. Both fail on `main` with `No recorded mac GPU fits a 1512x982 screen`, and pass 3 runs of 3.
- The display-bound case goes red again with the bound merge disabled, in both languages.
- Measured with the fork.3 macOS binary on an arm64 Mac: 100 of 100 headless and 40 of 40 headful launches drew, against 21 of 40 failing before.

**What misled.** The error names the GPU draw, but the GPU draw was right: the screen was drawn first, for a machine the CPU rules out.


## #452: stock Firefox's log could not be deleted while its children exited

**Fixed by:** the PR that refs #452. **Found by:** e2e probe run 43481814285 (`probe=patch_guard.py`, Windows build 43456656106), job 132079996522; again in fork.3's Windows probe 43550832485.

**Symptom.** `main-world-eval-globals` failed on Windows before comparing anything: `PermissionError: [WinError 32] The process cannot access the file because it is being used by another process: '...\\getter-cost-parity-p5opac_a.log'`. The same build and guard file had passed in run 43469379888.

**Root cause.** `stock-gpu-parity.stop_browser` ran `taskkill /F /T` and then `proc.wait()`, which waits for the parent only. Stock Firefox's stdout and stderr point at the log, so every child inherited its handle, and a child still exiting kept the file locked when the guard unlinked it. Whether the delete worked depended on timing. `getter-cost-parity.py` tolerates the failed delete behind `contextlib.suppress(OSError)`, which `test_a_log_that_cannot_be_deleted_does_not_hide_the_result` pins.

**Fix.** `stop_browser` collects the browser's processes before killing (the parent's descendants, plus any process whose command line carries the throwaway profile, which finds orphans a parent walk misses), kills them through psutil and waits on every pid. It raises if one is alive after 30 s. `taskkill` and `pkill` are gone. No sleep-and-retry around `unlink`.

**Evidence.** `ci/tests/test_stop_browser_waits_tree.py` replaces the kill command with one that ends only the parent, for a live parent and for one that has already exited. It failed 2 of 2 on the old helper (`child ... outlived stop_browser`) and passes on the new one. The race itself exists only on Windows and one run proves little about a timing race, so that test is the contract evidence.

**What misled the investigation.** The old helper looked complete: `/T` reads as "the whole tree". It ends the tree, and `proc.wait()` waits for one process, so nothing waited for the tree to be gone.


## #444: three of the sync's guards could not run off Linux

**Fixed by:** PR #445. **Found by:** e2e probe run 43469379888 (`probe=patch_guard.py`, Windows build 43456656106, head 2f5d9b5e), job 132037002566.

**Symptom.** On the Windows patch-guard probe, three guards that arrived from upstream failed before measuring anything:
- `cpu-vendor-estimates`: `FAIL: needs an Intel, AMD or ARM64 host, not AMD64 'AMD64 Family 25 Model 17 Stepping 1, AuthenticAMD'`;
- `startup-size-frame-extents`: `FileNotFoundError: Could not find module 'libX11.so.6'`;
- `context-process-isolation`: `FileNotFoundError: [WinError 3] ... '/proc'`.

**Root cause.**
- `cpu-vendor-estimates.py`'s `host_vendor()` read the vendor from `/proc/cpuinfo` only, so every x86-64 host that is not Linux read as no vendor.
- Its launches claim Linux. On another host that identity is another OS, so the launcher covers the canvas with random readback (`plan_rendering`), which `canvas:seed` 0 does not turn off.
- The other two guards are about Linux: an X11 window manager's `_NET_FRAME_EXTENTS`, and a process count read from `/proc`. `ci/run_patch_guards.py` never classified them, because upstream runs its guards on Linux only.

**Fix.**
- `host_vendor()` reads the vendor string each OS reports: `PROCESSOR_IDENTIFIER` on Windows, `sysctl -n machdep.cpu.vendor` on macOS, `/proc/cpuinfo` on Linux.
- The guard launches with `canvas_noise=False` as well as seed 0.
- With both fixed, the Windows probe matched stock for Intel and AMD (run 43481814285, job 132079996522), then stopped at the arch arm: `ValueError: No recorded lin GPU fits a 1024x768 screen`. Off a Linux host the identity's GPU is sampled, and no Linux GPU fpgen recorded passes the sampler beside an ARM64 CPU, at 1024x768 up to 2560x1440 and 4 to 12 cores. On a Linux host the launch claims the host's renderer instead. So off Linux the guard asks the launcher's sampler first and reports the arch arm as not applicable with its refusal. On Linux the arm always runs, so a launch that cannot be drawn there still fails.
- `startup-size-frame-extents` is in `LINUX_ONLY`.
- `context-process-isolation` is in `NOT_ON` for Windows and macOS, with the `/proc` reason. #450 is the port to psutil that would measure it there.

**Evidence.** Red then green: `test_cpu_vendor_guard_reads_the_host_vendor_off_linux` in `ci/tests/test_ci.py` failed 3 of 3 on the old guard and passes on the new one. `test_cpu_vendor_guard_arch_arm_runs_on_linux_and_is_not_applicable_elsewhere` pins the arch arm: run on Linux, not applicable on Windows and macOS. (Since daijro/camoufox#1033 the sampler draws llvmpipe beside ARM, so the arm runs on every host; the test is now `test_cpu_vendor_guard_arch_arm_runs_on_every_host`.) On the same Windows build:
- **Red:** probe run 43469379888 (job 132037002566). All three guards fail.
- **Partial:** run 43481814285 (job 132079996522). `startup-size-frame-extents` and `context-process-isolation` are reported not applicable with their reasons. `cpu-vendor-estimates` matches stock for Intel and AMD, then stops at the arch arm.
- **Green:** run 43492226035 (job 132116145127, head 3fa4515a). `✓ cpu-vendor-estimates.py`, spoofing 32/32.
- **Linux:** the guard stays green in Tests 43494883739 (head 7e50ca6c, spoofing job 132142290566).

**What misled.** `cpu-vendor-estimates` printed the processor string it could not classify, `AuthenticAMD` included, which read as an unsupported CPU rather than a vendor the guard never looked for.

## #444: the sync's CPU-vendor guard read the fork's canvas noise as the wrong CPU

**Fixed by:** PR #445. **Found by:** Tests run 43433801675 (head 88f17baf), Patch guards: spoofing, job 131935845574.

**Symptom.** Upstream's `cpu-vendor-estimates.py` failed for every claimed CPU: `cpu=intel: color eb85f567 (stock b2e8412c)`, and `multiply`, `source-over`, `screen` and `soft-light` differed too. The Web Audio, Opus and NaN keys matched stock.

**Root cause.** The guard launches a Linux identity on a Linux runner, which is the host's OS, so the launcher draws `canvas:seed` (utils.py) and `canvas-spoofing.patch` perturbs every readback. Upstream has no canvas noise, so its references are clean pixels.

**Fix.** The guard launches with `canvas:seed` 0, which `CanvasSeedManager::Perturb` treats as off; `browser.new_page()` gets no per-context seed, because `setCanvasSeed` comes only through `NewContext`.

**Evidence.** Red: job 131935845574 (Tests run 43433801675, head 88f17baf). Green: job 131964339263 (Tests run 43446332785, head 403757cd), `✓ cpu-vendor-estimates.py`, spoofing 36/36.

**What misled.** The first suspect was `windows-crt-math.patch`, regenerated on top of `cpu-vendor-estimates.patch` in this sync. It only runs under `javascript.options.use_ucrt_math` (Windows identities), and Skia's pixels do not go through `Math.cpp`. The tell was that `multiply` and `source-over` failed: the guard's docstring says no estimate touches them, so no CPU could explain those.

## #444: goapi's schema and launcher data lagged upstream's CPU keys

**Fixed by:** PR #445. **Found by:** Tests run 43433801675, goapi (browser), job 131935845369.

**Symptom.** `TestProducerSchemaDrift`: `properties.json key "cpu:arch" has no config.go field (producer cannot emit it)`, the same for `cpu:manufacturer`. `TestEmbeddedLauncherDataMatchesPythonlib`: `data/launcher-constants.json differs from ../../../python/src/camoufox/launcher-constants.json`.

**Root cause.** goapi is the fork's own; upstream's daijro/camoufox#1024 added the `cpu:*` keys and the CPU constants (`x86IntelShare`, `cpuIdentityPref`, `cpuManufacturers`, `intelOnlyCoreCounts`) to the Python side only.

**Fix.** `config.go` gains `CPUArch` and `CPUManufacturer`, and the embedded `launcher-constants.json` is the Python one again. goapi does not draw a CPU yet: its identities leave `cpu:*` unset, so the browser computes as the host.

**Evidence.** Both tests fail in job 131935845369 (Tests run 43433801675) and pass in job 131964339236 (Tests run 43446332785, head 403757cd), and locally (`go test ./pkg/config ./pkg/fingerprint`).

**What misled.** Nothing; the tests name the cause.

## #447: fork.2 shipped uBlock Origin 1.76.0, which moves RegExp in the global order of later tabs

**Fixed by:** PR #448. **Found by:** upstream's measurement for daijro/camoufox#1012, read during the sync (#444).

**Symptom.** With uBO 1.76.0 loaded, `RegExp` stands after `URL` in the global order of every tab after the first; stock Firefox 158 and 159, no uBO and uBO 1.75.4 keep it after `Number`. v159.0-beta.35-fork.2 bundles 1.76.0.

**Root cause.** Two gaps. #425 pinned AMO's newest release at the time, 1.76.0, in `ci/ubo-pin.json`, but only `tests.yml` read it: `build.yml` and `release.yml` set no `CAMOUFOX_UBO`, so `fetch-ubo.py stage` took AMO's newest for every package. And no guard could see the tell: `main-world-eval-globals.py` compares tabs with each other, and with uBO loaded they all shift together (run 43436015756 passed with 1.76.0 staged).

**Fix.** `browser/scripts/data/ubo.json` holds the one pin, 1.75.4, which `fetch-ubo.py resolve` and `stage` read when `CAMOUFOX_UBO` is unset (`newest` prints AMO's latest as a candidate); `ci/ubo-pin.json` is gone. `main-world-eval-globals.py` loads uBO and checks directly that RegExp stands right after Number in tabs 2 to 4 of three launches, against stock Firefox's order in the same tabs; a stock that does not show that order is SETUP-INVALID. Settled in `ci/tribal-rules.yml` (`ubo-release-pinned`). Rejected: leaving the guard as it was, which passed with 1.76.0.

**Evidence.** Red: run 43447225045, job 131966312655 (`Patch guards: automation`), 9 of 9 later tabs `['Number', 'URL', 'RegExp']` against stock `['Number', 'RegExp', 'URL']` (RegExp at index 924, URL at 600), with 1.76.0 staged. `test_resolve_is_the_committed_pin_and_needs_no_network` failed before in Static checks (run 43434413993, job 131915974344). Green: this PR's last Tests run, with 1.75.4 staged.

**What misled.** A green guard read as "no tell": it compared later tabs only with each other, so a shift they share was invisible. The first run of the guard that loaded uBO passed for that reason.

## #441: getStats() gave a page the machine's interface address under `no_host`

**Fixed by:** PR #442. **Found by:** the #420 probe (`e2e/probes/webrtc_no_host.py`, 8 launches per arm on Linux, macOS and Windows).

**Symptom.** With the shipped prefs a page's `onicecandidate` strings were empty and the SDP held no host address, but `RTCPeerConnection.getStats()` returned the runner's own address (`10.1.5.65`, `10.1.0.130`, `192.168.64.11`) as a host `local-candidate`; the page's own two peer connections ended `failed`.

**Root cause.** `defaultPref("media.peerconnection.ice.no_host", true)` in `camoufox.cfg`. Firefox's `ToRTCIceCandidateStats` (`MediaTransportHandler.cpp`) puts the address in the stats of a candidate that has no `domain_name`, and `no_host` hides only the candidate events. Stock Firefox with `no_host` true does the same. The pref came from 2a806e5a, which reverted to it after a build-tester run leaked a LAN IP with mDNS "not engaging"; build-tester's own `FIREFOX_WEBGL_PREFS` had set `obfuscate_host_addresses` false since b41fe84e, so that run measured a pref the product does not ship.

**Fix.** `camoufox.cfg` no longer sets `no_host`: Firefox's `no_host` false and `obfuscate_host_addresses` true apply, and a page sees only `<uuid>.local` names. Every place that assumed the old model changed with it: goapi stopped forcing obfuscation off (and `WithMDNSObfuscation`, which only undid that, is gone), build-tester and the observer harness stopped switching obfuscation off, `ipv4-only-network` turns only obfuscation off for its probe. Settled in `ci/tribal-rules.yml` (`webrtc-fork-model`). Rejected: keeping `no_host` and masking `getStats()`, which would fabricate a host candidate shape no browser shows.

**Evidence.** Run 43246362403 (head 97071952, shipped cfg): `webrtc-context-ip.py` fails with "context with no WebRTC IP: getStats host candidates ['10.1.0.95', '10.1.0.95', '10.1.0.95', '10.1.0.95'] carry an IP literal", with the mDNS-off control reading the same address. It passes after the flip (PR #442). The guard runs on Linux only; macOS and Windows rest on the probe runs.

**What misled.** The first reader used one peer connection and an isolated-world `evaluate`: the one crashed with "Permission denied to access object", and a single connection was never the measured shape (two connected connections, getStats read on both).

## #425: Tests runs followed AMO's newest uBlock Origin, so a uBO release turned a guard red with no commit

**Fixed by:** PR #440. **Found by:** `main-world-eval-globals` going from 12 of 12 to 0 of 12 launches between two browsers with the same compiled-inputs digest (#419).

**Symptom.** A guard that loads uBO passed on a browser staged at 14:09 UTC on 2026-11-08 and failed on ones staged after uBO 1.76.0 reached AMO at 17:02 UTC.

**Root cause.** The `resolve` job ran `fetch-ubo.py resolve` (AMO's newest) every run, and the build job restaged it over a cache hit. uBO is in no commit and not in the cache digest, so nothing in the repo changed.

**Fix.** `ci/ubo-pin.json` holds the version, AMO file url and sha256; `resolve` emits it unless the `ubo` input is set. The file sits outside `ci/browser_inputs.py`'s digest, so a bump costs no cold build. Settled in `ci/tribal-rules.yml` (`tests-run-with-a-pinned-ubo`, folded into `ubo-release-pinned` by #444, where the pin moved to `browser/scripts/data/ubo.json` and became a compiled input). Rejected: logging the version only (a red still moves without a commit), keying the cache on it (a cold build per uBO release).

**Evidence.** `test_tests_run_with_the_uBO_pinned_in_the_repo` fails before (no pin file, `resolve` step calls AMO) and passes after.

**What misled.** The digest and the cache key were identical across the green and red browsers, which read as "same browser".

## #438: the TypeScript test `accepts a list of OSes` failed when 20 unseeded draws landed on one OS

**Fixed by:** PR #439. **Found by:** Tests run 43124756186 (job 130874671135), on a PR that only deleted a docs file.

**Symptom.** `AssertionError: expected 1 to be 2` at `fingerprints.test.ts:957`; the same test passed on the PR's previous head.

**Root cause.** The test drew 20 fingerprints with `generateFingerprint({ os: ["linux", "windows"] })` and required both platforms. fpgen-js 1.3.0 takes no seed: its only randomness is `Math.random()` in `sampleValueFromDistribution`. With the pinned model P(Linux) is 0.2843 (`trace("os", ...)`; 555 Linux of 2000 sampled draws), so P(all 20 on one OS) is 0.7157^20 + 0.2843^20, about 0.00125.

**Fix.** The test replaces `Math.random` with a seeded mulberry32 for its 20 draws (restored in `finally`), so the draws are identical every run. The per-draw platform check stays. Rejected: raising 20 (still a lottery), pinning `Math.random` to a constant (the OS also depends on the beam's other nodes: anchors 0 to 0.5 all drew Windows, 0.7 and 0.9 Linux, 0.999 Windows). The Python twin has no such test: Python raises `InvalidConstraints` for an OS list.

**Evidence.** The old body with `Math.random` forced to 0.001 (every draw Windows) fails with the same `expected 1 to be 2`. The new test passes 60 runs of `tests/fingerprints.test.ts`.

**What misled.** Nothing; the failure message already named the cause. The trap is that the test depends on the pinned model: a model bump re-rolls the seeded sequence, and the test then fails deterministically at about 0.125% per bump, to be fixed by choosing another seed.

**Since the 4c909d69 upstream sync.** The seeded mulberry32 test body was replaced by upstream's (#1094, daijro/camoufox#1099): `fingerprints.test.ts` now spies on `Generator.prototype.generate` and checks the OS predicate directly, with no random draws, so a model bump cannot re-roll it. The Python twin still raises `InvalidConstraints` for an OS list.

## #428: a launch crashed with `UnicodeEncodeError` when the browser did not know a config key

**Fixed by:** the PR that fixes #428. **Found by:** reading the sync PR (#426): an unpinned launcher fetches a release whose `properties.json` lacks `voices:speechd`.

**Symptom.** On Windows with stdout under cp1252, `launch_options()` raised `UnicodeEncodeError: 'charmap' codec can't encode character 'ā'` from `validate_config`.

**Root cause.** `validate_config` printed the skipped key together with its value: `print(f'Skipping unknown patch {key} : {value}')`. The value of `voices:speechd` is the voice grid, which holds U+0101, and the console cannot encode it. The TypeScript launcher printed the same line with `pyStr(value)`.

**Fix.** Both launchers print the key only: `Skipping unknown patch {key}`. A reader needs the name, not a value that can be huge. Rejected: `errors="replace"` on stdout, which treats the symptom for one stream and leaves the value in the line.

**Evidence.** `test_an_unknown_key_prints_only_its_name_so_a_console_cannot_choke_on_the_value` writes to a cp1252 stream: red with the `UnicodeEncodeError` above before the fix, green after. The TypeScript test asserts the exact line.

**What misled.** The existing voice-grid test passes a grid with empty lists, which encodes anywhere; only a real grid holds the non-ASCII voice names.

## #431: `test_web_apis_behave_like_the_reference[pkg]` reported an audio difference when uBlock Origin held the probe's request

**Fixed by:** PR #437. **Found by:** Tests runs 42956004271 (job 130318498018) and 43012099185 (job 130548452535).

**Symptom.** `audio: camoufox='error: Error' reference=...`, the Camoufox probe stuck at `{'ms': 8000, 'step': 'loadstart'}` while the reference reached `loadedmetadata` in 11 ms. About 4% of launches (3 of 80, the request held 7.6 to 7.8 s against the probe's 8 s bound).

**Root cause.** The journey compared a default Camoufox launch, which loads the bundled uBlock Origin, with Playwright's own Firefox, which loads no extension. uBO holds every page request from its listener's registration until its lists compile (#403, documented and settled). The audio probe's `/tone.wav` request sometimes lands in that window, so the journey reported uBO's start-up hold as a web-API difference. The two sides were not on the same axis.

**Fix.** `run_apps` takes `exclude_addons`, and the Camoufox side of this journey launches with `exclude_addons=[DefaultAddons.UBO]` (the drivers pass it to `NewBrowser` / `launch_options`; goapi loads no uBO). Same remedy as #401. Coverage: this journey no longer exercises web APIs with uBO loaded; every other journey launches with defaults, uBO included.

**Alternatives.** PR #434 patched uBO to remove the hold: rejected, because the hold is #403's documented behaviour and the defect is the comparison. Raising the 8 s bound would hide a real slow API and still lose to a longer hold.

**Evidence.** Red: the two runs above. The collision is 4%, so a red cannot be reproduced on demand; the green is the Tests run on this PR's head. The evidence that uBO is absent is the code path (`launch_options(exclude_addons=...)`), not a printed line.

**What misled.** Framing it as "uBO delays the probe" pointed at the browser; the failing line was a comparison, and the reference had nothing to delay it.

## #427: the bundled uBlock Origin switched Firefox's prefetch and preconnect off after startup

**Fixed by:** the PR that fixes #427. **Found by:** e2e probe runs 42927033470, 42928752915 and 42930286175 (Windows), which read the prefs and the server's view in stock, with and without uBO.

**Symptom.** A page added after the first seconds of a default launch with `<link rel=prefetch>` saw no prefetch request and no `PerformanceResourceTiming` entry, and `<link rel=preconnect>` opened no connection; stock 159.0 does both. Prefs read through Marionette: `network.prefetch-next` false, `network.dns.disablePrefetch` true, `network.http.speculative-parallel-limit` 0 (stock: true, false, 20). Launches without uBO matched stock, and a page loaded in the first seconds was still prefetched, so the state was also timing dependent.

**Root cause.** uBO's default `prefetchingDisabled: true` (`js/background.js:123`, uBO 1.76.0) is applied by `js/start.js:195-198`, `vAPI.browserSettings.set({'prefetching': !µb.userSettings.prefetchingDisabled, ...})`, which `js/vapi-background.js:199` turns into `privacy.network.networkPredictionEnabled.set({value: false, scope: 'regular'})`. Firefox 159's `ext-privacy.js` maps that to `speculative-parallel-limit: 0`, `disablePrefetch: true`, `prefetch-next: false`. When prefetching is enabled uBO calls `clear()` instead (`vapi-background.js:195`), which sets nothing.

**Fix.** `browser/scripts/fetch-ubo.py` `freeze_lists` edits the extracted uBO's default to `prefetchingDisabled: false`, so start-up calls `clear()` and the three prefs are never touched (stock values, not extension-controlled). Managed storage, the route the issue suggested, does not exist here: Camoufox ships no policy file (`no-enterprise-policies`, and a policy file puts Firefox in enterprise mode); it is the same reason `autoUpdate` is edited at extract time (`ubo-lists-pinned-to-bundled`).

**Evidence.** `ubo-speculative-loading` guard, Tests run 43026669175 (head 2e2600c3, before the fix): control arm (same proxy and pages, uBO excluded) requests `['/links.html', '/prefetch-me.txt', '/favicon.ico']`, 1 preconnect connection; uBO arm requests `['/links.html']`, 0 connections, after uBO had blocked the ad script. Only the uBO arm failed.

After the fix, Tests run 43031439753 (head d116e21a, attempt 4; attempts 1 to 3 failed in apt with `Temporary failure resolving 'azure.archive.ubuntu.com'` before any test ran): `ubo-speculative-loading.py` passed in the Patch guards: automation job 130686084718, and every job of the run passed. The guard docstring says why a pass is not vacuous: it fails when uBO never blocks the ad script, and its control arm must see both requests.

**What misled.** A read taken before uBO applies its setting is stock, so the guard waits for uBO to block an ad (its lists compile after `start.js:195`). The first guard had no control and ran behind a proxy, on which the fork changes prefs itself, so its red could not have been attributed to uBO.

## #419: `driven-dblclick-gap` failed in some runs when the first double click after launch was paced late

**Fixed by:** the PR that fixes #419. **Found by:** the Linux Tests run on the sync branch and the diag runs that followed (diag-63, 70, 71, 75).

**Symptom.** `first press 272 ms after the pointer reached the button, want 50-250` (and 276), always the first double click after launch.

**Root cause.** In those runs the parent's `setTimeout` for the dwell fired 70 to 210 ms late (diag-75, run 42950463501: a 150 ms wait took 220 to 285 ms; the wait itself was computed correctly at the page's arrival and the press left within 1 to 8 ms of it). The old and the fixed Juggler overshoot the same (diag-77, run 42953609503). The bundled uBlock Origin's startup work is the one documented load on the parent seconds after launch; the tail was seen with it in diag-75 and not in diag-72 or diag-77, so the runner's load matters too, and the cause is not proven (diag-77's arms with uBO were clean as well).

**Fix.** The guard launches without uBlock Origin (`exclude_addons`), as `navigation-preconnect-proxied` does, and says so in its docstring with the numbers and what is not proven. The 50 to 250 ms window is unchanged: the old code's late ack (+225 ms) was a product defect that the ceiling caught (the entry above).

**Evidence.** The guard without uBO: 20 of 20 on the fixed Juggler (diag-77); with uBO 8 of 10 (diag-75). If the tail ever shows without uBO, the ceiling's design is the next question.

**Since the 4c909d69 upstream sync.** Upstream removed humanization from the browser (daijro/camoufox#1000), and with it the code this entry fixed (the double-click gap), and `driven-dblclick-gap.py`.

## #419: `identity-golden` "reproduces 800 voice lists" timed out on a hosted runner

**Fixed by:** the PR that fixes #419. **Found by:** Tests run 42976257299 on the sync branch (job 130376551923, `typescript`).

**Symptom.** `FAIL tests/identity-golden.test.ts > voice draws > reproduces 800 voice lists: Test timed out in 30000ms` (the test took 35345 ms). The branch's earlier green runs had it at 25495 ms (42956004271) and 26639 ms (42926922611); on `main` it took 586 ms (42627294779).

**Root cause.** Since upstream #997 a Linux voice draw is the Ubuntu release's whole speech-dispatcher grid, about 14000 voice objects (14805 or 13362), and the fixture holds 200 Linux cases. The test hashed each list (`canon`, `orjsonDumps`, sha256): measured locally per list, the draw 5.7 ms, `canon` 9 ms, `orjsonDumps` 25 ms. The 200 Linux cases have only 2 distinct lists, so 198 hashes re-proved a list already proved. The draw itself is cheap (1.4 s for the 200 on a laptop) and the launchers do not pay for the list: they ship the grid (`voices:speechd`). The `ENOSPC` line in that job's log is `download-stream.test.ts`'s own fixture and prints in every run.

**Fix.** The test draws every case and checks its length and the 8 fixture cases that carry the full list. It hashes a Linux list once per grid (`drawVoiceConfig(...)["voices:speechd"]`, the one object per release) and compares every other case's whole list against that grid's first, as `JSON.stringify` lines joined. The Map is keyed on the grid object: if `drawVoiceConfig` returns fresh objects the test only gets slower, never weaker. The timeout is unchanged. Locally the test takes 2.5 s (6167 ms before).

**Red-to-green.** Two negative controls: changing the Linux `voiceUri` separator fails the test (`linux null seed 0: expected [ …(14805) ] to deeply equal [ …(14805) ]`), and a Linux draw that swaps one voice from its 41st call on, keeping the length, fails the per-case check (`linux en-GB seed 0: list differs`). Pending: Tests on the PR's head.

**What misled.** The `ENOSPC` line a few lines above the failure, and reading the red as a slow runner: the test had used 85% of its budget since the sync.

## #419: `gfx-probes-packaged` read a hosted macOS VM's refused GL as a missing gfxtest

**Fixed by:** the PR that fixes #419. **Found by:** the macOS patch-guard probe on the sync build (run 42966475660, parity group).

**Symptom.** `FAIL: a bare launch was refused a WebGL context by the blocklist ... tryNativeGL (FEATURE_FAILURE_CGL_FBO) ... EXHAUSTED`. The Windows probe passed the same guard.

**Root cause.** The guard matches "Exhausted GL driver options" as the signature of an empty gfxInfo (missing `gfxtest`). On macOS there is no `gfxtest`; the hosted VM refuses native GL to every browser, and the refusal prints the same words. On `main` the launch got software GL because `camoufox.cfg` set `webgl.forbid-software false`, which upstream #997 removed, so the guard stopped being a control on macOS (lesson 4).

**Fix.** On macOS a refused bare launch is compared with stock Firefox's bare launch on the same host. When stock is refused too the guard exits red as `SETUP-INVALID` naming the host. It stays red there by design, like `stock-gpu-parity`; it is not marked not applicable, because the check holds on a host with a GPU. `stock_firefox` and its loader moved to `helpers.py`, shared with `getter-cost-parity`.

**Red-to-green.** Pending: the macOS probe on the PR's head.

**What misled.** The guard passed on macOS before the sync for a reason that was not its subject.

## #419: `getter-cost-parity` failed on a hosted macOS runner with "stock Firefox's page failed: worker died before it reported"

**Fixed by:** the PR that fixes #419. **Found by:** the macOS patch-guard probe on the sync build (run 42923629488, job 130204462226, parity group).

**Symptom.** The reference launch, not the subject, failed: `FAIL: stock Firefox's page failed: Error: worker died before it reported`.

**Root cause (by reading; the macOS probe on the PR's head is the proof).** The sync added a WebGL getter bench to the worker (`new OffscreenCanvas(16, 16).getContext('webgl')`, then `G.getParameter`) and a `w.onerror` that prints that message. `run_stock` launches stock Firefox raw, with no `webgl.force-enabled`, which the Camoufox launcher sets on every launch. On the hosted macOS VM native GL is refused (`FEATURE_FAILURE_CGL_FBO`), so stock got a null context and the worker threw. `stock-gpu-parity` sets the pref for stock and got a context on the same VM. The reference was not launched on the same axis as the subject.

**Fix.** The stock profile gets `webgl.force-enabled: true`. A stock page that still fails fails with `SETUP-INVALID`, and the worker's error message now names the thrown message, so the failing side is readable (a worker error is the worker's context, any other the window's). The bench is not skipped when stock has no context.

## #419: `test_web_apis_behave_like_the_reference[go]` had no WebGL context on a hosted macOS runner: goapi never set `webgl.force-enabled`

**Fixed by:** the PR that fixes #419. **Found by:** the macOS e2e control on the sync build (run 42934464186): only the `[go]` parameter failed; `[pkg]` and `[pw]` printed "ok a WebGL context exists".

**Symptom.** The Go library's browser had no WebGL context on the hosted macOS VM, whose native GL is refused (`FEATURE_FAILURE_CGL_FBO`, "Exhausted GL driver options" in the gfx probe). A page reading `getContext('webgl')` got null, itself a bot tell.

**Root cause.** The Python launcher (`utils.py`, where the WebGL fingerprint is merged) and the TypeScript one (`utils.ts`) set `webgl.force-enabled: true` with every WebGL identity. `goapi` never did; only three examples (`botdetect`, `creepjs`, `deepcheck`) added the pref by hand. On `main` the library got by because `camoufox.cfg` had `webgl.forbid-software false`, a software fallback once native GL is refused; upstream's #997 removed that line, which exposed the divergence. diag-65 (run 42938834546) showed the sync browser has a WebGL context on that VM headless in every arm and with a launcher that sets the pref, and stock has one, so the browser was not the cause.

**Fix.** `setWebGL` (`goapi/rendering.go`), called in `Launch` beside `setWebGPU`, sets `webgl.force-enabled` for an identity that names a GPU and keeps a pref the caller set. The three examples no longer set it by hand. `camoufox.cfg` is unchanged.

**Evidence.** `TestWebGLIsForcedOnForAnIdentityThatNamesAGPU` (identity, no identity, caller's value kept). e2e run 42942482321 on the same macOS build (`-f k=web_apis`): `6 passed, 149 deselected`, `[go]` included; the control run 42934464186 failed `[go]` on the same build.

**What misled the investigation.** The first reading was a browser regression from the sync (a context on fork.1, none on the sync build), and `webgl.forbid-software` looked like the cause; a launcher that sets `webgl.force-enabled` showed a context with or without it.

## #419: a driven click's first press came 10 ms short, or up to 225 ms long, after the move: the dwell counted from the queue ack, not from the page

**Fixed by:** the PR that fixes #419. **Found by:** `driven-dblclick-gap` in the Linux Tests run on the sync branch (head 8823db63): "first press N ms after the pointer reached the button, want 50-250".

**Symptom.** `hoverDwell()` draws 60 to 240 ms, and the guard reads the page's mouseover to first mousedown. On the old code 18 of 300 samples read under 60 ms (diag-63, Tests run 42932070267), and the "again" arm read about 10 ms under the dwell when the dwell was forced to a constant (150 ms: medians -9 to -11 for a warm `locator.dblclick`, about 0 for `mouse.dblclick`; diag-70, Tests run 42942601332). The first double click after launch read up to 225 ms over it (diag-71, run 42944916941).

**Root cause.** `PageHandler._clickPacing` counted the dwell from `_movedAt`, stamped when the renderer's queue ack (`mousequeued`) reached the parent. The page does not get the move then but at the next refresh tick: 9 to 11 ms later for a driven locator (its move lands right after Playwright's actionability steps), and on a cold page the parent could see the ack up to 225 ms after the page had the move. Press and move also arrive back to back from the client, so `beforeDispatch` found no move to wait for and the pacing started before the page had it. Measured per sample in diag-71: the parent's wait was exact (p3 minus p1 = 149 to 150), the page's mouseover came 9 to 11 ms after the stamp, the press reached the page 2 ms after it left; the offset is the press lag minus the move lag.

**Fix.** `EventWatcher` records when each event reached this process (`receivedAt`, `Helper.js`), the queued-move handle gives `arrivedAt()` (`MouseDispatch.js`), `_sendMove` keeps the move's `_arrival` promise and `_arrivedAt`, and the hover branch of `_clickPacing` awaits `_arrival`, then counts the dwell from `_arrivedAt ?? _movedAt`. The queue-ack stamp is the fallback when no arrival event comes, and the wait is the one `delivered()` already bounds. A press with no move, a move outside the window, and a move followed by a navigation were measured for a stall (diag-74, run 42948979732: 2 to 5 ms, 127 to 138 ms and, for no move at all, no arrival to wait for; nothing near the 5 s deadline).

**Tried and failed.** Stamping `_movedAt` when `_moveDelivered` resolves (diag-64) stamped at the press's arrival, not the page's, and added late outliers (319 ms natural, 447 forced). Stamping the event's receipt without awaiting it (diag-72, run 42946715927) fixed the cold tail but left the warm -11 ms: the press read `_arrivedAt` before the event existed.

**Evidence.** Dwell forced to 60, 150 and 240, orders L M L and L L L L, 10 launches per cell (diag-75, run 42950463501): every warm cell reads 0 to 2 ms over the dwell and nothing reads under it (before: -9 to -11). The first-double-click tail that remains is the parent's `setTimeout` firing 70 to 210 ms late (p3 minus the arrival stamp 220 to 285 ms for a 150 ms wait, the wait itself computed correctly) in some runs and not in others (present in diag-63, 70, 71, 75, absent in 66, 72, 77); the old and the fixed code overshoot identically (diag-77, run 42953609503: median -1 ms, max 0, 0 of 80 samples above 50). `driven-dblclick-gap` launches without uBlock Origin for that reason (below).

**What misled the investigation.** `_moveDelivered` looked like the delivery time and was not: it runs when the next command asks for it, so its stamp was the press's arrival. `beforeDispatch`'s comment says the page has seen the move before any other command runs, which is false for a press sent behind a move. A diag that added page-side `mousemove` recording moved timing enough to hide the offset (diag-66).

**Since the 4c909d69 upstream sync.** Upstream removed humanization from the browser (daijro/camoufox#1000), and with it the code this entry fixed (`_clickPacing`), along with `EventWatcher.receivedAt` and the queued move's `arrivedAt`, which only it read.

## #419: five patch guards were red on a hosted Windows runner after the upstream sync, for five different reasons

**Fixed by:** the PR that fixes #419. **Found by:** the Windows patch-guard probe (`e2e.yml`, `probe=patch_guard.py`) on the sync's Windows build: run 42888796068, job 130084161444, head `be03d4d8`. The browser was not the cause of any of them.

**Symptom.** Parity and spoofing groups red: `stock-gpu-parity`, `navigation-preconnect-proxied`, `css-device-size-fractional`, `driven-wheel-notches`, `driven-move-coalescing` (and `popup-window-size`, on `main` too, see below). Each was measured in a diag run on the same Windows artifact before it was changed.

**Root causes and fixes.**

- `stock-gpu-parity`: the runner's stock Firefox reads `Microsoft Basic Render Driver`, a software renderer fpgen never recorded (diag-47, run 42901810722, job 130129491408). Main's guard pinned `webGl:vendor` and `webGl:renderer` to the nearest device's pair in that case; the merge took upstream's guard, which dropped the pin because upstream's software renderer (llvmpipe) is recorded. The launcher drew a random GPU and the guard compared it with the device pair (`claimed GPU`). The pin is back for a host GPU that is not in `firefox_gpus(target_os)`, and on that branch the guard prints that the claimed GPU is not measured (reading back what it pinned would prove nothing) and checks what the launcher does decide there: the canvas is covered, read from a second launch with the tables alone (naming a GPU covers the canvas by itself, so the pinned launch cannot tell). The launcher is coherent: `plan_rendering` returned `(True, None)` for that host, canvas noise on.
- `navigation-preconnect-proxied`: the direct arm waited a fixed second for `direct-prefetch.test` to reach the resolver's log, and it was there in about half of the Windows launches and never in the rest, also after a second load (diag-54, run 42920027480). Two guesses were refuted first: the socket process (diag-46, run 42900315227: the parent writes the log, the children's are empty) and a stuck loader count (a reload did not drain it). diag-56 (run 42925241398) read the browser's state in each launch: the system proxy answered `DIRECT`, nothing was recorded as proxied, and `network.dns.disablePrefetch` was false right after the load in 3 of 8 launches (the link was resolved in exactly those) and true by the end of all 8. uBlock Origin's default `prefetchingDisabled` (`js/background.js:123`, applied in `js/start.js:197`, uBO 1.76.0) switches prefetching off at a moment that depends on its startup, so the direct arm raced it and the proxied arms would have passed whatever the browser did. The guard launches without uBO (`exclude_addons`) and says why; it polls for the direct name (30 s, "never resolved" fails) and the proxied arms wait max(1 s, 3 x that latency). Firefox's HTMLDNSPrefetch has no skip log line to wait for (read in mainline, not the 159 tree), so the negative wait is a calibration, said so in the docstring.
- `css-device-size-fractional`: it needs two Xvfb displays of fixed sizes, so it is Linux-only (`LINUX_ONLY`), with the reason in its docstring; not measured on Windows or macOS (the #415 form).
- `driven-wheel-notches`: it hard-coded GTK's 20 px line (`MozMousePixelScroll` 60, 120 px a notch); Windows' line is 19 px, which `docs/input-dispatch.md` says of stock 159.0 ("same shape, pixels differ only because line height does"). The notch's pixels are now checked against what one arrow key press scrolls (three lines, a path the wheel does not take: 60 px on Linux, 57 on Windows, 51 under the macOS identity, diag-52, Tests run 42916968815 and e2e run 42916974040). `window.scrollByLines(1)` was tried first and reads 0 when read at once, instant or smooth, isolated world or main (stock 159.0 does the same and the page has scrolled 34 px a second later: diag-53, run 42919678949, so it is Firefox's behaviour, not a difference) (the guard's first Linux run, Tests 42910599847, caught it); an earlier arrow-key attempt assumed one press is one line. Its macOS-identity arm cannot be drawn on a 1366x768 display (nor on a hosted macOS runner's 1280x720, probe run 42923629488) (`RestrictiveConstraints`, diag-48, run 42902541346, not a crash: every browser exited 0) and moved into `driven-wheel-notches-macos.py`, not applicable on Windows or macOS (`NOT_ON`), so it runs on Linux.
- `driven-move-coalescing`: coalescing needs moves that outrun the refresh tick. On this runner Juggler's moves arrive 16.0 ms apart (median, max 32.0) against a 15.6 ms rAF tick, with `performance.now()` resolving 1 ms; stock's real input (`SendInput`) coalesces at 8 ms a move and gives one pointermove each at 25 ms (diag-50, run 42909452571). The guard now fails with `SETUP-INVALID` on any OS where the sweep does not outrun the tick, prints the gap and the tick in its PASS line, and is not applicable on Windows or macOS (`NOT_ON`; macOS: 17.0 ms against a 16.7 ms tick, probe run 42923629488). Main has none of this pacing (no `kMoveIntervalMs`, no `input-coalescing-parity.patch`): it arrives with the sync. An earlier reading of the gap from `event.timeStamp` was a quantized OS clock and was not trusted until the handler clock agreed.

**Not done.** `popup-window-size` (on `main`) is red for the same monitor reason as `css-device-size-fractional` (a 1366 px window on a 1024 px monitor); not part of this change. Whether Juggler's moves are slower per move on Windows than on Linux is not measured (the Linux gap now prints in the guard's PASS line).

**Evidence.** The diag runs above, each on the sync's Windows artifact (run 42873288735). The fixed guards' own runs are in the PR.

**What misled the investigation.** Two comparisons that compared a binary with itself: `util.unpack` names its directory after the zip, so the release and the build zip (same name) shared one (diag-45's first run, diag-47's browser column), which would have shown "no difference" for the browsers; fixed in the probes and not used. A pace read from `event.timeStamp` looked like a 16 ms tick. "GTK-only reference" for the wheel guard came from a code comment; the guard's own docstring points at a Windows measurement.

## #419: `webrtc-context-ip` and `webrtc-port-range` saw no STUN Binding Request after the upstream sync

**Fixed by:** the PR that fixes #419. **Found by:** the Linux Tests run on the sync branch (head 08bccb9b, run 42807370183, the spoofing job).

**Symptom.** Both guards failed with `SETUP-INVALID`: "no srflx candidate, the STUN responder was not reached" and "no STUN Binding Request reached the server". They were green on `main`.

**Root cause.** `browser/tests/playwright/patches/helpers.py` defines `STUN_COOKIE = b"\x21\x12\xa4\x42"` (bytes) for `is_binding_request` and `binding_success`. The merge appended upstream's STUN block below it, including a second `STUN_COOKIE = 0x2112A442` (int). The later binding won, so `is_binding_request` compared `data[4:8]` with an int, never matched, and the guard's responder answered nothing.

**Fix.** Upstream's STUN block (`own_address`, `stun_binding_response`, `AnsweringStun`, the int cookie) is deleted. This branch keeps the fork's WebRTC guards, so the block duplicated `is_binding_request` and `binding_success` and had one caller, `navigation-preconnect-proxied.py`, which now takes `default_route_ipv4` (both pick the default-route source address with a UDP connect). The imports the block orphaned are removed.

**Evidence.** diag-44, run 42858339235, two launches per arm, both guards: main tree with main dist and main tree with the sync dist green 2/2; sync tree with either dist red 2/2; main tree with only the sync `helpers.py` and main dist red 2/2, which isolates the file. The fix's own Tests run is in the PR.

**What misled the investigation.** The dist, the launcher, the AppArmor sysctl and the runner were each suspected first (diag-40 to diag-42) and each was cleared by measurement. The guards are byte-equal to main's, so the difference sat in a shared helper that nobody had read for a name collision.

## #419: `popup-covered-click` clicked a second after `showPicker()` returned, before the picker was open

**Fixed by:** the PR that fixes #419. **Found by:** the Linux Tests run on the sync branch (head 08bccb9b, run 42807370183, the stock-parity job). The guard came with upstream's #997.

**Symptom.** One red in about 25 launches: `FAIL: headless: the page got the clicks, so no popup covered #t: ['picker', 'mousedown', 'mouseup', 'click', 'mousedown', 'mouseup', 'click']`. The same dist and launcher passed 24 of 24 launches in run 42830763227 (8 each of three arms), and the guard had passed in runs 42488209417 and 42540349228.

**Root cause, by reading.** `MouseDispatch.sendAcked` (`browser/additions/juggler/input/MouseDispatch.js`) hands a click to a popup only when `_popupAt` finds a `panel`, `menupopup` or `tooltip` whose `state` is `open` at that moment. The guard's page logs `picker` when `showPicker()` returns, which only asks the parent to open the picker, and the guard then waited a fixed 1000 ms before it clicked. A picker that had not reached state `open` by then let both clicks through to the page, which is the log above. No launch has been caught in the `showing` state, so the mechanism is a reading of the code, consistent with the red, not a measurement of a slow open.

**Fix.** The guard waits for the condition `_popupAt` tests. After the picker click it reads the parent's popups through Marionette's chrome context (`helpers.Marionette`, as `long-press-no-link-preview.py` does) until one is `open` and takes mouse events, under a 10 s deadline. A miss fails with the states it last saw (`closed`, `showing`, or none), so a red names the half of the race it lost. The time from `picker` to `open` goes in the PASS line. Nothing is retried and no threshold changed.

**Evidence.** Run 42840257675, the sync dist (42807370183), libegl1 installed as in the parity leg: 12 of 12 launches green in both arms (headless, and a private Xvfb display), and Marionette's chrome context worked in the headless arm. Milliseconds from `picker` to an open popup (an upper bound: it includes the Marionette connection made after the click, the 20 ms poll and one round trip): headless 1397, 110, 321, 315, 412, 297, 478, 221, 695, 492, 113, 349 (median 335); display 346, 473, 480, 356, 479, 341, 289, 114, 463, 451, 318, 432 (median 394). One of 24 readings, the first launch of the job, is above the old 1000 ms; it includes the connection setup, so it is not proof that the panel itself took longer. Red capability: three launches with no picker open, two clicks on `#t`, and the page log held `mousedown`, `mouseup`, `click` twice each in 3 of 3; with run 42807370183's red, that is the evidence that the page log sees an uncovered click. There is no red-to-green: the red does not reproduce on demand.

**What misled the investigation.** The guard is not on `main` (it came with #997), so the red looked like a regression of the sync; the compiled inputs and the launcher of the red run and of a green run were the same. A 24-launch rerun that passed was read as "not reproduced", not as "fixed": the diag job was the automation leg, without the parity leg's setup.

## #419: `main-world-eval-globals` failed whenever uBlock Origin was loaded: the guard compared a first tab with a later one

**Fixed by:** the PR that fixes #419. **Found by:** the Linux Tests run on the sync branch (head c12894fa, run 42540349228). The bundled uBlock Origin is not part of the build's inputs, see #425.

**Symptom.** The guard, which arrived with upstream's #997, failed with `global order moved by one mw: evaluate: [['RegExp'], ['RegExp']]`: `RegExp` stood at index 22 of the watched names in the `mw:` tab and index 2 in the plain tab. Runs whose staged uBO was 1.75.4 passed it; runs after uBO 1.76.0 was published (2026-11-08 17:02 UTC) failed it. The variable was the uBO the run staged, not the build: the bb24 tree with 1.76.0 failed 12 of 12.

**Root cause.** The guard compares the window's property order in a plain tab with the order in a tab that got `mw:() => 1`. With uBlock Origin loaded, the second tab of a browser lists the standard classes in a different order from the first even when no `mw:` evaluate runs. Measured on the browser of run 42744962270 (uBO 1.76.0), 12 launches per arm, one job, interleaved (run 42794433294): two plain tabs differed in 12 of 12 launches (`RegExp` at index 7 in the first tab and 925 in the second in 11; the twelfth stayed at 7 but the full orders differed); plain then mw differed 12 of 12; mw then plain differed 12 of 12 with the first (mw) tab canonical, so it follows the tab's position, not the evaluate; plain then mw with uBO excluded was identical in 12 of 12. What decided it: swapping `addons/UBO` between the failing browser and the passing one flipped the result both ways, 12 of 12 each (run 42786962179), and swapping `libxul.so`, the three Juggler files that differ, or every other file changed nothing. The two bundled different uBO releases, 1.75.4 and 1.76.0 (published 2026-11-08 17:02 UTC). In the failing tab `Boolean`, `String`, `RegExp` and `JSON` left the front group of the order and stand near its end. A control with uBO off and a script that touched `String` and `Boolean` before the enumeration put exactly those two at the end in the order they were touched (run 42802030765), so that pattern is what a touch looks like, and it is consistent with a main-world script having run in the failing tab. Which uBO script it is has not been shown. The control did not settle `RegExp`: the page source held a regex literal that the first tab never ran, and `RegExp` stood at the end in both tabs, so it resolves when the script compiles.

**Fix.** The guard launches the browser with `exclude_addons=[DefaultAddons.UBO]`, as `driven-evaluate-globals.py` does for the same reason, and its docstring states what that gives up: it no longer covers an `mw:` evaluate in a browser that has uBO loaded. It watches `RegExp` among the classes a script touches, not `String` or `Boolean`. `driven-global-order.py` also loads uBO, but it compares one driven page with one undriven page, not a first tab with a later one; it passed in run 42540349228 with uBO 1.76.0 (one run).

**Evidence.** Red to green, one job, on the browser of run 42744962270, 12 launches each (run 42802030765): the guard as it was, with uBO loaded, failed 11 and passed 1 (the same race as the rest); the fixed guard passed 12; the fixed guard with an `mw:` evaluate that touches `RegExp`, `String` and `Boolean` failed 12, so it can still go red. Not measured: pages uBO has scriptlets for, Windows, macOS.

**What misled the investigation.** Four reads were wrong before a file diff of the two browsers: the voice-spoofing registration order, `stdcxx-compat`, bb24's whole WebRTC patch set, and an exact rebuild of bb24's compiled inputs (digest equal to bb24's, still failing). Each changed only compiled inputs, and uBO is not one: `tests.yml` stages it per run after a cache hit. No identity line printed the uBO version until diag-31, so the bb24 browser (1.75.4, staged 14:09 UTC on 2026-11-08) looked like the same inputs. A hybrid that swapped config, defaults and the Juggler files but not `addons/UBO` gave a mixed result that looked like a race.

## #419: `driven-wheel-notches` scrolled short on a 200 px scroller: Gecko limits one wheel scroll to a page

**Fixed by:** the PR that fixes #419. **Found by:** the Linux Tests run on the sync branch (head c12894fa, run 42540349228, the stock-parity job).

**Symptom.** `FAIL: macOS mouse.wheel (long) scrolled 999 px, expected 1071`: the 63-line turn scrolled short of 63 times the 17 px line. Later launches read 1016 to 1040.

**Root cause.** The guard's scroller was 200 px tall. Gecko limits one wheel scroll to a page of the scroller unless the user allows more (`dom/events/EventStateManager.cpp:3779-3797`), and the long turn sends events of up to 12 lines, 204 px at a 17 px line. It is not the browser's input path: the same scroll on a 600 px scroller was exact.

**Fix.** The scroller is 600 px tall; the docstring gives the clamp and the arithmetic (a 15 px line makes 180 px, under 200).

**Evidence.** Five launches each, one job (run 42674949930, the stock-parity job): 600 px scroller 1071 in 5 of 5; 200 px scroller 1016 to 1040 with this build and 999 to 1057 with a 16 px font page.

**What misled the investigation.** The guard passes at upstream with a 200 px scroller, which looked like a regression in the sync. A 15 px line would keep the largest event under the page; whether upstream's runs had that line was not measured.

## #419: the merge of upstream's #997 undid two fixes: the spoofed voices came after the speech services, and `--enable-stdcxx-compat` never applied

**Fixed by:** the PR that fixes #419. **Found by:** the Windows patch-guard probe 42487841636 (`spoofed-voice-speaks.py`, `context-lists-across-processes.py`) and Tests run 42488209417 (`getter-cost-parity.py`).

**Symptom.** On the Windows build the page read `{'voices': 0}` and "the launch level has 0 voices". On Linux, `getter-cost-parity.py` read WebGL `VENDOR` and `VERSION` at 24 ns against stock's 51 ns (0.58x), the case the faster-than-stock check exists for.

**Root cause.** Two separate merge conflicts resolved to the wrong side. Upstream's `voice-spoofing.patch` calls `AddSpoofedVoices()` after `NS_CreateServicesFromCategory`, which is the order #313 fixed: SAPI registers voices synchronously and notifies content as soon as it runs. Upstream's `base.mozconfig` selects `--enable-stdcxx-compat` from `$CAMOUFOX_TARGET`, which upstream's `patch.py` sets. This fork's `patch.py` never wrote it (it came with #886's LTO/PGO, which this fork keeps reverted), so the flag was dead and `std::string` kept its small-string buffer, which stock Linux's old-ABI build lacks.

**Fix.** `AddSpoofedVoices()` runs before the services start, with the #313 comment. `patch.py` prepends `CAMOUFOX_TARGET=<moz_target>` to the mozconfig; base.mozconfig takes only the stdcxx `case` and none of #886.

**Evidence.** See the PR: the Windows rebuild's `spoofed-voice-speaks.py` and `context-lists-across-processes.py`, and the Linux build's configure line and `getter-cost-parity.py`.

**What misled the investigation.** The stricter `FASTER_MIN_GAP_NS` upstream added to the same guard made it look like a new, over-tight check. It is the check doing its job.

## #419: every launch of the Firefox 159 macOS build timed out: `usesSystemProxy()` read `PACURI` outside a try

**Fixed by:** the PR that fixes #419. **Found by:** the macOS patch-guard probe 42487844362 on build 42465077569. The defect is in upstream's #997 (`browser/additions/juggler/TargetRegistry.js`); it never reached `main` or a release of this fork.

**Symptom.** Nearly every guard of the probe died with `BrowserType.launch: Timeout 180000ms exceeded`, and the job hit its limit. The browser's own stderr in the call log read `JavaScript error: resource://gre/modules/juggler/TargetRegistry.js, line 119: NS_ERROR_FAILURE ... [nsISystemProxySettings.PACURI]`.

**Root cause.** `usesSystemProxy()` read `settings.PACURI` before its `try`, and only the `getProxyForURI` call after it handled `NS_ERROR_FAILURE`. On macOS the getter fails with exactly that code whenever no autoconfig URL is set: `toolkit/system/osxproxy/nsOSXSystemProxySettings.mm`, `GetPACURI` (lines 327-338 in Firefox 159.0) returns `NS_ERROR_FAILURE` when `IsAutoconfigEnabled()` is false. The exception left `TargetRegistry`'s startup unfinished, so Juggler never answered Playwright's launch.

**Fix.** `PACURI` has its own `try`, and `NS_ERROR_FAILURE` there means "no PAC file". It must not share a `try` with `getProxyForURI`, which would also skip that call: a macOS host with a manual system proxy and no PAC file would then read as direct. `getProxyForURI` keeps its own handling.

**Evidence.** Red: probe 42487844362 (above). Green: see the PR for the rebuilt macOS binary's probe and e2e run.

**What misled the investigation.** Only macOS throws there. The Linux and Windows builds launched (the Windows probe 42487841636 ran its guards), so the Linux and Windows builds and tests stayed green and the failure looked like a slow runner.


## #423: `test_sign_in_and_shop` read the account page before it was parsed

**Fixed by:** the PR that fixes #423. **Found by:** Tests run 42574217947 (job 129024553516, `pw-humanize`) and Tests run 42581191693 (job 129045079910, `pkg-humanize`), both on PR #422, whose diff does not reach the journey.

**Symptom.** `Page.evaluate: can't access property "textContent", document.getElementById(...) is null` on the line that reads `#welcome` after signing in.

**Root cause.** The test waited for `location.pathname === '/account'` and then read `#welcome` once (`e2e/journeys/test_04_automation.py`). The URL is the new document's as soon as the navigation commits, while the parser has yet to reach `<h1 id="welcome">` in `e2e/web/pages/account.html`. A poll that lands in between passes the wait and finds no element.

**Fix.** The wait also requires `document.readyState !== 'loading'`, which holds once the parser has finished the document, so the read that follows sees the whole page. The check itself is unchanged. The SPA wait on `/shop/cart` in the same test has the same shape but no race: `history.pushState` and `render()` run in one task, so no evaluate lands between them. `sign_in` in `test_05_contexts.py` waits on the pathname too, but its callers read nothing from the account page.

**Evidence.** With `/account`'s body held back for 2 s after its first 60 bytes (a local, uncommitted change to `e2e/web/server.py`), the old test fails 2 of 2 (`pw-plain`, `pw-humanize`) with the error above, and the fixed test passes 2 of 2. Without the delay the fixed test passes 4 of 4 (`pw` and `pkg` drivers). Release `v159.0-beta.35-fork.1`, macOS arm64.

**What misled the investigation.** Nothing. The first local reproduction crashed in its own server change (`render()` already returns bytes) and produced the same error from a broken response, so it was discarded and repeated with a clean server.

**Since the 4c909d69 upstream sync.** The `humanize` legs cited above then ran the browser's own humanization. Humanization now runs in the driver, and the `pw-humanize` leg attaches it by hand (`e2e/drivers/playwright_drivers.py`); the fix, a `readyState` wait, does not depend on either.

## #421: a release-asset 504 in pythonlib skipped the Linux build

**Fixed by:** the PR that fixes #421. **Found by:** three `pythonlib` failures on 2026-11-09 (jobs 129007541532, 129008759434 and 129011278012).

**Symptom.** `pythonlib` failed on `504 Server Error: Gateway Time-out` from `github.com/.../releases/download/...`: once in `test_geoip_sources.py` for the GeoIP All-in-One database, twice in `pin-fpgen-model.py` for the fpgen model. `build` needs `pythonlib`, so each 504 also skipped the Linux build and every browser suite behind it. The same URL answered 200 from a workstation in between.

**Root cause.**
- Both downloads already went through `webdl`'s retry from #242 (`pkgman._get_with_retry`): three attempts, 1 s and 2 s apart. Every failure spent all three, about 14 s from the request to the error (06:04:47 to 06:05:01, 06:08:28 to 06:08:42, 06:16:32 to 06:16:47 UTC). The host answered 504 for longer than the budget.
- Eleven jobs in `tests.yml` and one in `e2e.yml` downloaded the sha256-pinned fpgen model for Python on every run, so every run was exposed to the host. Only the TypeScript launcher's copy was cached.

**Fix.**
- `DOWNLOAD_RETRY_DELAYS` is `(5, 10, 20, 40)`: five attempts over about 75 s. TypeScript's `NETWORK_RETRY_DELAYS_MS` matches it, as #242 kept the two equal. A 4xx other than 429 still fails at once. An outage longer than 75 s still fails, after 75 s rather than 3 s: the GeoIP liveness test failed that way on the second Tests run of the fix, during the same outage, and that is by design, since the test gates on the source publishing.
- `.github/actions/pin-fpgen-model` caches fpgen's data directory with `actions/cache`, keyed on `fpgen-model.json`, and runs the pin script after the restore, so a cached pin makes no request to the model URL. Every pin site in `tests.yml` and `e2e.yml` uses it. Since #444 upstream's `.github/actions/fpgen-model` replaces it: it caches the model archive rather than fpgen's data directory, and checks the archive against the pin on a cache hit too.
- Not done: pointing the Python jobs at `CAMOUFOX_FPGEN_DATA`. Python's fpgen reads its model only from its own package directory (`fpgen/pkgman.py`: `DATA_DIR = Path(__file__).parent / 'data'`); the variable moves only the TypeScript launcher's copy. Not done: caching the GeoIP databases, which would stop `test_geoip_sources.py` from noticing a source that no longer publishes. Not done: retrying a connection reset after the response headers, which no failure here showed.

**Evidence.** `python/tests/test_webdl_retry.py`: 8 of 12 fail on `origin/main`, among them four 504 answers then a 200 (the three 4xx controls and the connection-error retry pass there); all 12 pass with the fix. `typescript/tests/pkgman.test.ts`: the four-504 outage and the spent-budget tests fail on `origin/main`; all 36 pass with the fix. The cache hit is in the pull request: the second Tests run's `static` and `pythonlib` restore the model and log no `Downloading fpgen model`.

**What misled the investigation.** The issue asked for a retry, as if `webdl` had none; it had one since #242, too short for this outage. Its scope also read as if the Python jobs could reuse the `typescript` job's `CAMOUFOX_FPGEN_DATA` cache; only the TypeScript launcher honours that variable.

## #415: the macOS build failed in `mach package`: `llvm-strip: error: unsupported load command (cmd=0x27)`

**Fixed by:** the PR that fixes #415. **Found by:** build run 41984983254 (`macos-arm64`, 3 h 9 min in).

**Symptom.** The compile finished and the Build step failed at the end of `mach package` on `Camoufox.app/Contents/MacOS/camoufox`: `llvm-strip: error: unsupported load command (cmd=0x27)`.

**Root cause.** 0x27 is `LC_DYLD_ENVIRONMENT` (`mach-o/loader.h`). Firefox 159's `browser/app/moz.build` links the browser with `-Wl,-dyld_env,DYLD_VERSIONED_FRAMEWORK_PATH=/Library/Apple/System/Library/StagedFrameworks/Safari`, so the binary now carries one. `moz.configure` resolves `STRIP` to `llvm-strip` on the clang search path (the log: `checking for strip... /opt/homebrew/Cellar/llvm@20/20.1.8/bin/llvm-strip`), and neither llvm@20 (20.1.8) nor Homebrew's current llvm (23.1.5) handles that command. Mozilla patches its own toolchain's `llvm-objcopy` for it (`build/build-clang/llvm-objcopy-macho-dyld-environment.patch`). The fork.3 run (41840755185, Firefox 158) had no such command, and strip passed there.

**Fix.** `build.yml` sets `STRIP=/usr/bin/strip` for the macOS legs; configure reads it from the environment (`mozbuild/base.py` passes `os.environ` to the configure sandbox) and `validate_strip` accepts a path that is not `llvm-strip`. A local macOS build with Homebrew's llvm still fails the same way; set `STRIP=/usr/bin/strip` in the environment before `./mach build`. Not done: deleting `-dyld_env` from `moz.build` (it is a Mozilla change for macOS 10.15's AuthenticationServices; not read through to a conclusion for this fork), or `browser/assets/macos.mozconfig`, which would change the compiled-input key of every target.

**Evidence.** A hello binary linked by lld with the same `-dyld_env` flag: `llvm-strip -x -S` (the flags `moz.configure` uses on Darwin) fails with the error above on llvm@20 20.1.8 and on llvm 23.1.5; Apple `/usr/bin/strip -x -S` exits 0, the binary runs, and `otool -l` shows the `LC_DYLD_ENVIRONMENT` command identical before and after. Apple's strip re-signs ad hoc (the file grew 24 bytes). Not shown: dyld acting on the variable after strip (a `DYLD_PRINT_LIBRARIES` probe printed nothing before or after, so it did not discriminate), and a full Firefox binary through strip; the green is a macOS build run on the fix.

**What misled the investigation.** The failure comes 3 hours into the build, so it reads as a late toolchain fault. The compile was fine; only packaging failed.

## #415: the Windows guards broke on the Firefox 159 merge: HiDPI arm, stale manifests, EXT_texture_norm16

**Fixed by:** the PR that fixes #415. **Found by:** e2e probe run 41987190894 (`patch_guard.py` on the Windows build 41968410837).

**Symptom.** Three Windows guards failed. `display-scale-resolution`: `ValueError: window.outerWidth 1280 at display scale 1 needs 1280 pixels, but this monitor has 1024`. `contentaccessible-parity`: `manifest records Firefox 158.0.1 but this build is 159.0`. `stock-gpu-parity`: `webgl2 EXT_texture_norm16: stock True, recorded release None, Camoufox None`.

**Root cause.**
- `display-scale-resolution.py` ran its second arm on every OS. That arm needs a private Xvfb display and `GDK_SCALE=2`; `hidden_display` yields `""` off Linux, so it asked a 1024-pixel Windows monitor for a 1280-pixel window.
- The upstream merge regenerated only the Linux contentaccessible manifest; `contentaccessible-manifest-windows.json` and `-macos.json` still recorded 158.0.1. Regenerating them failed first: Mozilla's Windows and macOS installers ship `omni.ja` optimized, with the central directory at offset 4, and `zipfile` looks for it before the end record (`BadZipFile: Bad magic number for central directory`). 158.0.1's Windows manifest had been recorded with `unzip`, which tolerates it; #338 later moved the generator to `zipfile`, so no one had run it on a stock Windows or macOS jar.
- `_TEXTURE_NORM16_OSES = ('mac', 'lin')` filtered the extension on Windows on the claim that "ANGLE decides per device". ANGLE sets it from `DetermineTextureNorm16Support` (`Caps.cpp`) over the D3D11 caps of the 16-bit UNORM and SNORM formats, and Direct3D feature level 10_0 requires every capability that function asks for, on all six DXGI formats (Microsoft's feature level 10.0 format table: Texture2D, TextureCube, Texture3D, sample, mip, render target). WebGL2 needs 10_0.

**Fix.** The HiDPI arm runs on Linux only and the docstring says it is not measured on Windows or macOS. `open_jar` in the generator moves an optimized jar's central directory to where `zipfile` looks; both manifests were regenerated from stock 159.0 (installer SHA-256 checked against `SHA256SUMS`): 22 files added, 13 removed, 279 and 280 changed against 158.0.1 on Windows and macOS. `win` joins `_TEXTURE_NORM16_OSES` in Python and TypeScript. Not done: exempting the extension in `stock-gpu-parity`.

**Evidence.** `ci/tests/test_contentaccessible_open_jar.py` fails on the old generator (`BadZipFile`) and passes now. `test_texture_norm16_follows_the_backend` and `test_draft_extensions_filtered_on_every_os` (Python) and the same two in `webgl.test.ts` fail with the old constant and pass with `win` added. The guards' green on the Windows build is recorded in the PR. The Windows claim rests on reading ANGLE and one hosted software device: not shown on real Windows hardware.

**What misled the investigation.** The comment's "ANGLE decides per device": the caps are queried per device, but feature level 10_0 fixes what they must report for these formats. The regenerate error looked like a corrupt download; the installer hash matched.

## #415: pointer-lock-offscreen failed on Firefox 159 with "System access is required"

**Fixed by:** the PR that fixes #415. **Found by:** Tests run 41968323976 on 69e8607e (job 127080661246).

**Symptom.** The `pointer-lock-offscreen` guard was the only one of 21 automation guards to fail; `Marionette:SetContext` answered "System access is required".

**Root cause.** `run()` built the browser env as `{**os.environ, "LD_PRELOAD": ...}`. Firefox 159 grants Marionette chrome access only through `MOZ_REMOTE_ALLOW_SYSTEM_ACCESS`, which `helpers.marionette_env()` adds and this guard bypassed. The other four Marionette guards already used it.

**Fix.** `env = {**marionette_env(), "LD_PRELOAD": ..., "MOZ_CRASHREPORTER_DISABLE": "1"}`.

**Evidence.** Red: the job above. Green: the Tests run on the PR head.

**What misled the investigation.** Nothing; the error names the missing grant.

## #400: fonts.json and essential-fonts.json still claimed 29 macOS names the manifest had dropped

**Fixed by:** the PR that regenerates both files and adds `ci/tests/test_font_data_matches_manifest.py`. **Found by:** regenerating on the pinned bundle while fixing #318 (#399).

**Symptom.** `gen-fonts-json.py --print-bases` on the pinned font bundle (`font-bundle-v1`) did not reproduce the committed macOS data: `fonts.json[mac]` had 567 names against 538 regenerated, and `essential-fonts.json[mac]` had 369 against 368. Windows and Linux reproduced exactly.

**Root cause.** The committed files were current when written (658806eb, 2026-10-06): the generator at that commit, run on the same bundle, reproduces both files byte for byte, so the bundle did not move. Two later changes moved the inputs and nobody regenerated. c27396c3 (2026-10-16) removed the 29 localized `System Font` names from the sonoma base in `font-manifests.json` and regenerated `font-bases.json`, but not `fonts.json`, which the font draw samples; so a macOS identity could still report `Police système` or `系統字體`, which a real Mac does not resolve (the macOS 26.6.2 and 27.0 captures in the manifest claim `System Font` once and none of the 29). #318 changed `gen-fonts-json.py` so an alias name enters the essential floor only when its target is in every base; `Noto Sans Canadian Aboriginal Regular` is an alias of `Noto Sans Canadian Aboriginal`, which only the sonoma base has, so the floor, which every macOS identity carries, should not hold it. Nothing compared the committed pools with the manifest, and the Go drift test only compares the Go copy with the Python one.

**Fix.** Regenerate both files with `gen-fonts-json.py --print-bases` on the pinned bundle, copy them to `goapi/pkg/fingerprint/data/`, and add `ci/tests/test_font_data_matches_manifest.py`. It needs no bundle: every name in `fonts.json` must be one the generator can report (manifest, marker fonts, aliases, extras), and the essential floor must be common to every base or an alias of such a family. Only the macOS part changed: 29 names left `fonts.json` and one left `essential-fonts.json`; Windows, Linux and name order are unchanged. Not done: a CI step that regenerates from the bundle, which is 843 MB.

**Evidence.** The new test fails on the committed files (`fonts.json[mac]` 29 stale names, `essential-fonts.json[mac]` `Noto Sans Canadian Aboriginal Regular`; the other four cases pass) and passes on the regenerated ones. `go test ./pkg/fingerprint/` and `tests/test_font_distribution.py` pass.

**What misled the investigation.** The issue guessed at a stale `SCAN_FAMILIES` entry or a changed bundle. The bundle had not changed; regenerating at the commit that last wrote the files, before reading the manifest history, is what separated the two.

## #395: a Linux claim's generics ignored the shipped fonts.conf for Hebrew, Thai and the Indic, Armenian, Georgian, Ethiopic, Khmer and Tibetan pages

**Fixed by:** the PR that fixes #395. **Found by:** the Latin fix for #333, then #389.

**Symptom.** A Linux identity drew `serif`, `sans-serif` and `monospace` on a `lang="hi"`, `ta`, `he`, `th` and the other pages of `LANG_GROUPS` as on a Latin page. A Linux host with the same bundle draws FreeSerif for `hi` serif, Frank Ruehl CLM for `he` serif and Cascadia Code for `he` monospace.

**Root cause.** The same as #389: `kCamouLinuxLangChains` held six groups, and a group without a row took the Latin chain.

**Fix.** `gen-font-aliases.py` takes `LANG_GROUPS`, a map from the lang group the browser keys on to the `lang` fontconfig is asked for (`x-devanagari` is measured as `hi`), and writes 18 more rows. The browser needs no change: the row is found by the page's lang group, as in #389.

**Evidence.** See the PR.

**What misled the investigation.** The issue's table is keyed by `fcLang`, not by lang group. The browser matches the group, which for a script is `x-devanagari`, and `vi` is not a group at all: Vietnamese is written in Latn, so a `lang="vi"` page is `x-western` and never reaches the `vi` row.

## #410: a bare `vitest run <file>` skipped the cache isolation and wrote the fpgen model to the real cache

**Fixed by:** the PR that moves `vitest.config.ts` to the package root. **Found by:** a single-file run during the #318 work.

**Symptom.** `cd typescript && npx vitest run tests/fingerprints.test.ts -t "Calibri"` left five files, about 210 MB, in `~/Library/Caches/camoufox/fpgen`, although #269 isolates the TypeScript tests from the real cache.

**Root cause.** The isolation (`setupFiles: tests/isolate-cache.ts`, `globalSetup: tests/golden-setup.ts`) was in `typescript/tests/vitest.config.ts`. Vitest finds a config only in the package root, so only `pnpm test` and `ci.run_typescript`, which passed `--config tests/vitest.config.ts`, got it. A bare run used the defaults: `src/paths.ts` set the fpgen model directory to `INSTALL_DIR/fpgen`, and `ensureModel()` downloaded into it.

**Fix.** `typescript/tests/vitest.config.ts` moved to `typescript/vitest.config.ts`, and the `--config` argument left `package.json` and `ci/run_typescript.py`. Every way of starting vitest in `typescript/` now has the isolation. A bare run also records the golden fixtures first, so it needs `CAMOUFOX_PYTHON` or the repo `.venv`, as `pnpm test` always did.

**Evidence.** With a scratch `HOME` and `TMPDIR` at fb9a894d, a bare `vitest run tests/fingerprints.test.ts -t "Calibri"` wrote 5 files under `$HOME/Library/Caches/camoufox`; after the move it wrote 0. The real cache held 0 files before and after. The CI run is on the PR.

**What misled the investigation.** `CLAUDE.md` and #269 say the suites fail before any test when a cache path escapes, which is true of the suite as `pnpm test` starts it and not of the vitest binary.


## #404: a granted geolocation permission gave no callback where the OS has not granted location access

**Fixed by:** the PR that adds the `GetIgnoreAllowSitePermission` hunk to `0-playwright.patch`. **Found by:** the e2e geolocation arm (#385): red on hosted Windows and macOS, green on Linux.

**Symptom.** A context granted `geolocation` and given a position never called back from `getCurrentPosition` on hosted Windows (every run) and on some hosted macOS runners, with the `timeout` option never starting. Playwright's Firefox answered on the same runners.

**Root cause.** Stock `Geolocation.cpp` (`FIREFOX_158_0_1_RELEASE`, :102-108) has `nsGeolocationRequest::GetIgnoreAllowSitePermission` return `mBehavior != NoPrompt`, and `mBehavior` is the OS location-permission state (`RequestIfPermitted`, :1180-1195), which is not `NoPrompt` on macOS and Windows while the OS has not granted location access. The stored `geo` ALLOW permission that Juggler's grant writes is then ignored, and a content permission prompt is raised that nothing answers. Playwright's `bootstrap.diff` (v1.62.0, :1056-1064) changes both this function and `Allow()` to `mBehavior != NoPrompt && !gs->IsOverride()`; `0-playwright.patch` carried only the `Allow()` hunk. Ruled out: the grant code (`TargetRegistry.js`, identical to Playwright's v1.62.0), the launcher's config (the bare binary failed the same), `geo.provider.testing`.

**Fix.** The missing hunk, as Playwright writes it with the service type this tree uses. It applies with GNU `patch -p1 --forward -l --binary --dry-run` against the pristine 158.0.1 `Geolocation.cpp`, and `geolocation-spoofing.patch`'s `Geolocation.cpp` hunks still apply after it (offset 3 lines, no fuzz). Not done: `dom.permissions.testing.enabled`, which Playwright sets and Camoufox does not; it changes what `navigator.permissions.query` reads (`prompt` after a grant on Windows), not whether `getCurrentPosition` answers.

**Evidence.** See the PR: the e2e geolocation arm of #396 on a fixed Windows and macOS build, where its `KNOWN #404` entry flips to "fixed?".

**What misled the investigation.** `navigator.permissions.query` read `prompt` on Windows after a grant, which pointed at the grant's principal; it was the Permissions API folding in the OS state (`dom.permissions.testing.enabled`), and the grant code was identical to Playwright's. A local Mac that has allowed location access answers, so every local run was green.

## #389: a Linux claim's generics ignored the shipped fonts.conf for Japanese, Chinese, Korean and Arabic pages

**Fixed by:** the PR that fixes #389 (the six lang groups; the others are #395). **Found by:** the Latin fix for #333.

**Symptom.** A Linux identity drew `serif`, `sans-serif` and `monospace` on a `lang="ja"`, `ko`, `zh-CN`, `zh-TW`, `zh-HK` or `ar` page as it does on a Latin one: Noto Serif, Noto Sans and DejaVu Sans Mono. A Linux host with the same bundle and conf draws Noto Serif CJK JP (ja serif), Droid Sans Fallback (ja sans-serif), Noto Sans CJK SC (zh-cn sans-serif), and so on, and Cascadia Code for Arabic serif.

**Root cause.** The #333 chains were measured for `lang=en`, and `CamouGenericCandidate` picked a chain by generic alone. `FcFontSort` ranks by language before the conf's weak family order (`PRI_LANG` before `PRI_FAMILY_WEAK`), and Firefox caches a generic by the exact language for Hans, Hant, Jpan, Kore and Arab, so each group is its own list. The Arabic serif head is Cascadia Code because it is the only face of the first few that carries `ar`.

**Fix.** `gen-font-aliases.py` measures the six groups (then `LANG_TAGS`, now `LANG_GROUPS`) and writes `kCamouLinuxLangChains`: the shipped faces in `FcFontSort` order, twelve at most. `CamouGenericCandidate` takes the page's lang group on both paths (base `AddGenericFonts`, whose `langGroup` is already derived, and the `FindGenericFamilies` table step, which passes `GetLangGroup(aLanguage)`) and walks that group's list; a group with no row keeps the Latin chain.

**Alternatives.** Filtering the chain by the Linux font pool in the generator was rejected: it is a second copy of the pool, and an identity's list is a random subset of it, so the admission has to happen at lookup. A covers-lang bit and the pref limit were left out because they cannot change which face is first admitted.

**Evidence.** See the PR.

**What misled the investigation.** The page language is not what the table step sees: on Windows and macOS only the lang group reaches it, and on Linux the raw atom does, so a table keyed on tags such as `ja-JP` would have worked on one path and not the other. The Latin test of #333 could not see any of it, because `about:blank` has no language.

## #385: the e2e geolocation arm compared a timeout with a timeout

**Fixed by:** the PR that moves the probe to its own page and test (`e2e/journeys/test_06_web_apis.py::test_geolocation_answers_like_the_reference`). **Found by:** reading the `pkg`, `pw` and `go` probe timings of `test_web_apis_behave_like_the_reference` (8001 ms on every launch).

**Symptom.** The `geolocation` probe of `test_06_web_apis` read `error: Error` (`timeout`) on Camoufox and on the reference Firefox, on all three operating systems, and scored `same`. It spent the page's whole 8 s budget on every launch.

**Root cause.** `apps.html` asked for a position at load in a context with no geolocation permission. The browser raises its permission prompt, nothing answers it, and neither callback runs; the `timeout: 3000` option does not start until the permission is settled, so only the page's own 8 s race ended the wait. A reference that cannot differ from the value under test (the same non-answer on both sides) scores `same` whatever Camoufox does. Measured on macOS arm64 with the page's script: no callback within 9 s at load, 500 ms after load and on a click, on Camoufox and on Playwright's Firefox 153; with `permissions=["geolocation"]` and a `geolocation`, the position comes back in 13 to 520 ms on both. Playwright's `evaluate` is not the page's own call: it got `User denied geolocation prompt` in about 1 s, which is why a quick check from `evaluate` looked fine.

**Fix.** The probe left `apps.html` for `web/pages/geo.html` and its own test. Every driver's context is granted `geolocation` and given the same position, so each side answers at once with a position (kind and coordinates are compared). A second Camoufox launch with another position must differ from the reference, and the reference must answer with a position, so a run that falls back to the old non-answer fails instead of passing. `goapi/cmd/e2edriver` took `permissions`, `geolocation` and `origin` for `browser.new_context` so the `go` driver runs the same arm; The grant under the wrong name (`geolocation` for goapi) was #397: it leaves the permission denied without an error.

**Evidence.** The old arm: `ok geolocation: camoufox='error: Error' reference='error: Error' (camoufox {'ms': 8001}...)`. The new test with the grant removed fails on both controls (`the reference Firefox answers with a position`, `a different position is told from the reference (else VACUOUS)`). With the grant, `test_06_web_apis.py` passes for `pkg`, `pw` and `go` on macOS arm64 (6 passed, 71 s) and the browser cache stays empty. See the PR for CI.

**What misled the investigation.** A grant under the wrong name (`geolocation` for goapi) reads as "geolocation is broken in goapi": the permission query said `denied`. And `permissions=[]` is not "no grant": Juggler records a denial, both browsers answer error 1 at once, and the comparison still matches.

## #318: a Linux identity always claimed Calibri and Cambria

**Fixed by:** the PR that takes the two names out of the Linux essential floor and gives them to the LibreOffice unit. **Found by:** the Linux claim table of the fonts work (#312), 300 of 300 draws.

**Symptom.** Every Linux draw listed `Calibri` and `Cambria`, while `Carlito` and `Caladea` appeared in 29 of 300 (the LibreOffice addition, p = 0.112). A page measuring the real families found them absent.

**Root cause.** `browser/scripts/gen-fonts-json.py` added every name of its Linux `ALIASES` table to the essential floor (`common |= set(ALIASES[os_key])`, and into each base it intersected), on the argument that fonts.conf rewrites them unconditionally. fontconfig's `30-metric-aliases.conf` only names a substitute: `Calibri` accepts `Carlito`, and installs nothing. Measured with the bundle's `fonts.conf` in Docker linux/amd64 (Ubuntu 24.04): with Carlito and Caladea installed `fc-match Calibri` is `Carlito` and `fc-match Cambria` is `Caladea`; with only Liberation installed both are `Liberation Mono`, the default face, the answer for a family that does not exist (`Zzz Not A Font`). The other fifteen aliases have targets that every Linux base carries, so they stay.

**Fix.** The generator adds an alias to the floor only when its target is in every base, and no longer unions the aliases into the bases it intersects; `gen-font-groups.py` gives every unit that brings an alias's target the alias too, unless the floor already claims it, from the same `ALIASES` table (so `Calibri` and `Cambria` join the Linux `libreoffice` unit beside `Carlito` and `Caladea`, and the manifest needs no copy of the table). Regenerated, the diff is `essential-fonts.json` (Linux 274 to 272 names: `Calibri`, `Cambria`) and `font-groups.json` (the Linux `libreoffice` unit gains the same two); `goapi/pkg/fingerprint/data/` carries byte-identical copies, and the TypeScript launcher reads the pythonlib files. No launcher code changed: all three read the same draw tables, so the rule lives in one place. Not done: tying all aliases generically in the launchers, which would add three copies of a rule the data already expresses.

**Evidence.** One test per launcher (`python/tests/test_font_distribution.py`, `typescript/tests/fingerprints.test.ts`, `goapi/pkg/fingerprint/font_draw_test.go`) draws 1500 Linux identities and requires that `Calibri` implies `Carlito` and `Cambria` implies `Caladea`, and that each name is claimed at all. Before: Python `Calibri claimed without Carlito`, TypeScript `Calibri without Carlito: expected 1341 to be +0`, Go `draw 0 claims Cambria without Caladea`. After: all three pass.

**What misled the investigation.** Regenerating on the pinned bundle also changes the macOS part of `fonts.json` (29 families, 567 to 538) and one macOS essential name (`Noto Sans Canadian Aboriginal Regular`), independent of this change (#400); those files were not regenerated here, so the diff stays the issue's.

## #387: the stock-parity storage-partition check timed out on about 3 launches in 100

**Fixed by:** the PR that launches the probe page without uBlock Origin. **Found by:** Tests run 41611148277 (PR #380), job "Patch guards: stock parity".

**Symptom.** `stock-parity-probes.py` failed with `storage-partition: cross-site iframe hasStorageAccess() = timeout`, on a hosted Linux runner, in a PR that touched none of the browser.

**Root cause.** The iframe's request was held for about 6 s before it left the browser, and the probe's timer starts when the iframe is appended and runs 5 s. In the parent log of a red iteration (`MOZ_LOG=nsHttp:4,DocumentChannel:5`) the channel for `http://127.0.0.1:<port>/frame` is opened at 36.970, then `nsHttpChannel::Suspend` is called from `resource://gre/modules/WebRequest.sys.mjs:998` (an extension's blocking `webRequest` listener) at 36.973, and `ResumeInternal` from `WebRequest.sys.mjs:1147` at 42.949. The `GET /frame` reaches the server at 42.951. The socket thread is idle in between. The message from the iframe then arrives 5.8 to 8.1 s after the append, after the timer has fired. The only extension a default launch installs is uBlock Origin, and the existing entry #211 shows the mechanism that holds requests there (`loadFilterLists()` suspends the network). I did not read which uBO code path held this particular request.

**Fix.** `run_probes` in `stock-parity-probes.py` launches with `exclude_addons=[DefaultAddons.UBO]`, as `worker-config-reads.py` already does for a similar harness error. The check asks about storage partitioning, not about ad blocking. The 5 s timer, the order of the steps and the page are unchanged. The hold itself is not fixed here: every default launch holds page requests until uBO has compiled its lists (#403 measured it and documents the opt-out).

**Evidence.** The browser was main's Linux build `camoufox-dist` of Tests run 41716611808 (ed74a287; it differs from the 3a370c3c base only in the Linux font-alias patch). Every number is a hosted ubuntu-24.04 runner, a fresh browser per iteration, from a throwaway branch's workflow (deleted since). Reproduction, with the probe's page and launch and the storage step instrumented: 3 of 100 timeouts (run 41729632285), 12 of 200 (41731450117), 12 of 600 with `MOZ_LOG` on (41734720703). Arms that cut earlier steps out of the page (41733100357): without the `RTCPeerConnection` block 0 of 300, with it 5 of 240. With the default addon removed (41736351708): 0 of 400, against 11 of 400 with it. Red to green on the real guard, 240 runs each (41739961405): main's `stock-parity-probes.py` red 8 times, all `storage-partition ... = timeout`; with the fix 0 times.

**What misled the investigation.**

- **The issue's candidate, a slow runner, was not what the log shows.** The held request waited on a suspended channel, not on CPU or on the network.
- **The `RTCPeerConnection` correlation is not the cause.** Cutting that block removed every red, which reads like a WebRTC teardown delay. The log shows an extension holding the request, and removing the addon removes the reds with WebRTC still running. Why the WebRTC step makes the hold likelier I did not establish; it delays the iframe by up to 6 s, so it may move the request into the window in which uBO holds requests.
- **The iframe never loaded** was the first reading of the three first reds, because the server saw no `/frame` request before the browser closed. A run that kept listening 25 s past the timer showed the request arriving late, not never.

## #397: goapi GrantPermissions forwarded Playwright's names to Juggler, which denied them silently

**Fixed by:** the PR that translates the names in `goapi/permissions.go`. **Found by:** the e2e geolocation arm (#385), whose `go` driver read `denied` after a grant.

**Symptom.** `GrantPermissions(ctx, origin, []string{"geolocation"})` returned nil, then `navigator.permissions.query({name: "geolocation"})` read `denied` and `getCurrentPosition` failed with code 1.

**Root cause.** The names went to `Browser.grantPermissions` unchanged. Juggler uses its own (`ALL_PERMISSIONS` in `TargetRegistry.js`: `geo`, `desktop-notification`, `local-network`, `loopback-network`), and `grantPermissionsToOrigin` allows the listed ones and denies every other name of that list, with no error for a name it does not know. Playwright's Firefox client translates and throws on an unknown name (playwright v1.62.0 `ffBrowser.ts`, `doGrantPermissions`); goapi, which mirrors the Playwright API, did neither.

**Fix.** `jugglerPermissions` maps `geolocation`, `notifications` and `local-network-access` once, and any other name is an error (Juggler's own `geo` included, so a caller sees the API's names only). Playwright's `persistent-storage`, `push` and `screen-wake-lock` are refused too: Juggler has no permission to grant for them.

**Evidence.** `goapi/permissions_test.go` captures the `Browser.grantPermissions` request on a scripted connection. Before the fix: `GrantPermissions([geolocation]) sent [geolocation], want [geo]`, and `GrantPermissions("camera") sent [camera] and returned no error`. After: both tests pass, `go test ./...` in `goapi` passes. Against the macOS arm64 build, granting `geolocation` through the e2e `go` driver reads `granted` and the page gets the position set with `SetGeolocation`.

**What misled the investigation.** A grant that returns nil and then reads `denied` looked like geolocation being broken in goapi, not a name that never reached a permission.

## #333: a Linux claim's generics ignored the shipped fonts.conf

**Fixed by:** the PR that refs #333 (the Latin page; other language groups are #389). **Found by:** the realism review of #325.

**Symptom.** A Linux identity drew `serif` as Nimbus Roman, `sans-serif` as Nimbus Sans, `monospace` as Cousine and `cursive` as Nimbus Sans. A Linux host with the same bundle and conf draws Noto Serif, Noto Sans, DejaVu Sans Mono and Z003 (`fc-match -s`, e2e run 41633068315).

**Root cause.** `gfxPlatformFontList::CamouGenericCandidate` (`font-list-spoofing.patch`) answers a generic from OS-agnostic rows (`kCamouSerifRow`, `kCamouSansSerifRow`, `kCamouMonospaceRow`) whenever a launch mask or a per-context list applies. The rows start with `Times`, `Helvetica` and `Courier New`, which the #325 alias rewrite turns into Nimbus Roman, Nimbus Sans and Cousine. The launcher also wrote `font.name-list.*` for Linux from three hand-synced copies (Cousine, Tinos, Arimo); the browser never read them, because the table answers first.

**Fix.** `gen-font-aliases.py` writes the conf's chain for each generic into `FontAliasesLinux.hpp`, read as `FindGenericFamilies` reads it. For a Linux claim `CamouGenericCandidate` takes the first chain family the list admits, on every host. The Linux entry is removed from the three launcher copies and their tests.

**Alternatives.** Removing the rows for Linux and letting fontconfig answer would have left a Linux claim on Windows or macOS with no fontconfig at all (the host pref path), so the same claim would have drawn different faces on different hosts.

**Evidence.** See the PR.

**What misled the investigation.** The three prefs copies looked like the fix already shipped, and then like dead code. They are read only on the Linux pref path, but that path is what drew the symptom on a Linux host: with the prefs present, `AddGenericFonts` takes the base pref path, whose table step resolves the row key `times` through the virtual lookup and draws Nimbus Roman; without them it takes `FindGenericFamilies`, whose table step resolves the key through the scope-qualified base lookup, finds no family called `times` on a GTK host, and falls into fontconfig's own loop, which gives the conf. So deleting the prefs alone moves a Linux host to the conf, and the browser change is what fixes Windows and macOS hosts, where the alias rewrite makes the row key resolve. `fc-match -s` also lists host-order fallbacks past the third family (Cascadia Code, FreeSerif), which Gecko never reads: it stops at `max_generic_substitutions`.

## #390: a Playwright shard errored at setup when the upstream test server could not bind its port

**Fixed by:** the PR that makes `ci/pw_camoufox_plugin.py` bind the upstream test servers on kernel-chosen ports. **Found by:** Tests run 41633372099, job `Playwright 2/6` (job 125920147366), on #382.

**Symptom.** The first pytest invocation of the shard ended `278 errors in 13.93s`, every one at setup of the session fixture `start_server`: `twisted.internet.error.CannotListenError: Couldn't listen on 127.0.0.1:41247: [Errno 98] Address already in use.` The three later invocations of the job, each with its own server, passed. No test body ran, so the browser and the PR were not involved.

**Root cause.** playwright-python v1.62.0 `tests/server.py` draws a server's port in `Server.__init__` (`find_free_port`: bind 0, read the number, close; `:56-60`, `:166`) and listens only in `start()` (`:293`, `:326`). Nothing holds the number in between, and `tests/server.py` builds `TestServer()` (an HTTP and an HTTPS server) at import, so the gap runs from collection to the first test. Two things can take the number in it:

- the other server: the HTTP server draws, closes, the HTTPS server draws and can get the same number, and the second `listen` fails exactly as in the log (HTTP listens first, `:369`). Measured on Linux (kernel 7.2, Python 3.12, port range 32768-60999): 400000 consecutive `find_free_port()` calls returned 38 equal neighbours, about 1 in 10000, and every port was odd (14115 candidates);
- another process opening a socket in the gap. Measured on the same host: every outgoing connection's source port out of 20000 was even, so a source port cannot be the odd 41247. Only another `bind(0)` or an explicit bind of that number could.

The log does not name the holder. 41247 is odd, which fits a `bind(0)` draw (the same one twice) and does not fit a connection's source port.

**Fix.** `install_kernel_chosen_ports` (called from `pytest_configure`) wraps `Server.start`: it sets the server's port to 0 for that call, so the first `listenTCP` or `listenSSL` asks the kernel for it, then reads the bound number back and rewrites `PORT`, `EMPTY_PAGE`, `PREFIX` and `CROSS_PROCESS_PREFIX` before anything uses them. The `::1` listen then reuses that number. No port is held or drawn ahead, so neither candidate has a window. Upstream's files are untouched; the plugin asserts the shape it relies on (`start` not overridden, both reactor calls present, the URLs carrying the drawn port, a port read back) and fails the run if a Playwright bump changes it. Not done: retrying, or catching `CannotListenError`, which would hide the same clash in the next server.

**Evidence.** `ci/tests/test_pw_server_ports.py` runs a stand-in of upstream's server shape on real sockets. With the fix switched off, the same-port case fails with `CannotListenError: Couldn't listen on 127.0.0.1:41247` and the taken-port case with `Address already in use`. Against the real upstream `tests/server.py` v1.62.0 with twisted 25.5.0 on Linux, both servers drawn 41247: unfixed `CannotListenError Couldn't listen on 127.0.0.1:41247: [Errno 98] Address already in use.`; fixed, the two servers listen on 43795 and 34769. See the PR for the Tests run.

**What misled the investigation.** The issue offered "another process took it as a source port" as one of two equal readings. On Linux, `bind(0)` and `connect()` take opposite port parities, so the odd number settles which kind of draw produced it.

## #310: the observer and goapi browser tests never ran on macOS or Windows

**Fixed by:** the PR that adds both gates to the macOS and Linux legs of `e2e.yml` (Windows follows #345). **Found by:** the observer harness failing on its first Windows run.

**Symptom.** `ci.run_observer` (#303) and `ci.run_goapi` (#301) ran only on Linux, in `tests.yml`, and a pull request never builds macOS or Windows, so a regression in the observer or the Go launcher on those hosts reached a release unseen.

**Root cause.** The runners were wired to the Linux jobs alone. The first Windows run (e2e run 40615989606, `e2e (windows-x86_64)`) then failed three of the four observer tests (`[observer] 1 passed, 3 failed (4 collected)`), after they printed their PASS lines: `PermissionError: [WinError 32] ... observer\gecko.log`. `marionette_driver` writes `./gecko.log` and deletes the old one when it starts the next browser, and Windows will not delete a file the previous browser still holds. The scripts start a second session after the first closes (armed, then disarmed), so each of those hit it at the second start (`test_readout.py` starts one session and passed).

**Fix.** `e2e.yml` gets three steps ahead of the journeys, on every leg but Windows: unpack the browser (`e2e/util.py --zip|--release` prints its path; the journeys' `binary` fixture now calls the same `fetch_release` and `unpack`), `ci.run_observer`, `ci.run_goapi`. A red gate does not skip the journeys (they run `!cancelled()`), and a dispatch with `probe` or `k` leaves the gates out. `harness.Session` gives each session a gecko log in its own temp directory, which also stops the tests writing `gecko.log` into the source tree. No dependency is added: `marionette_driver` is already in `browser/tests/build-tester/requirements.txt`. The gates stay off the Windows leg: for an identity that is not Windows, every browser process spends about 6 CPU-seconds indexing the bundled fonts (#345), and on a loaded runner goapi's 30 s main-context wait expires (`TestScrollToBottom`, `TestScrollToAndBy`, job 123480161524). Raising the timeout would hide it.

**Evidence.** See the PR.

**What misled the investigation.** The Windows log showed PASS lines before the traceback, which reads as a passing test with noisy teardown; the exit code and the `PermissionError` frame are what failed the run.

## #317: Math.pow of a negative number to the power 0.5 or -0.5 had the wrong NaN sign on Apple silicon

**Fixed by:** the PR that closes #317. **Found by:** the `windows-crt-math` guard in the macOS parity run (41565897021), `FAIL: cold pow: 3 of 1396`.

**Symptom.** `windows-crt-math.py` on macOS arm64, for a Windows identity: 3 of 1396 `Math.pow` results and the same 3 of `**`, cold and hot, differ from stock Firefox on Windows. `sin`, `cos` and `tan` match 1677 of 1677.

**Root cause.** Not rounding, and not FMA contraction. The three pairs are `x < 0` with `y` of 0.5 or -0.5, and the result is NaN with the other sign bit: Windows `fff8000000000000`, the macOS app `7ff8000000000000`. `js::ecmaPow` (`js/src/builtin/Math.cpp`) answers a finite non-zero `x` with `y == 0.5` as `std::sqrt(x)` and `y == -0.5` as `1.0 / std::sqrt(x)` before it reaches `pow_libm_or_fdlibm`, so before the hook that calls `ucrt_pow`. Its comment calls the square root bit-deterministic across platforms, which holds for every result except a NaN: the sign of the NaN a square root of a negative number returns is the CPU's, `SQRTSD` on x86-64 gives `fff8…` and `FSQRT` on arm64 gives `7ff8…`. A standalone C program on the M1 prints `7ff8000000000000` for `sqrt(-2.5)` and for `1.0 / sqrt(-2.5)`. Linux x86-64 was green only because it has the same instruction as Windows. The JIT has the same shortcut: `MPow::foldsConstantPower` (`js/src/jit/MIR.cpp`) turns a constant exponent of 0.5 into `MPowHalf`, which emits `sqrtsd` or `fsqrt` inline.

**Fix.** In `windows-crt-math.patch`, with `javascript.options.use_ucrt_math` on, `ecmaPow` leaves a negative `x` to `pow`, and `MPow::foldsConstantPower` keeps a call to `ecmaPow` for both exponents, since the sign of `x` is not known at compile time. `ucrt_pow(-2.5, 0.5)` and the three failing pairs return `fff8000000000000` (compiled with `-ffp-contract=off` on the M1), the value Windows gives. A positive `x` keeps the square root, as stock Firefox on Windows does. Not tried: a fixed NaN constant at the call site, which would be a special case for one pair of inputs. The probe now also runs the literal exponents `Math.pow(x, 0.5)` and `Math.pow(x, -0.5)` hot, so the `MPowHalf` path is compared with the Windows results; before this the probe passed its exponents from an array and Ion never compiled a square root.

**Evidence.** On the fork.2 macOS arm64 app the guard prints `cold pow: 1393/1396`, `hot pow: 1393/1396`, `literal exponent +-0.5, every call: 3/6` and exits 1. On a macOS arm64 build of this branch (build run 41600986722) it prints `cold pow: 1396/1396`, `hot pow: 1396/1396`, `literal exponent +-0.5, every call: 6/6`, `constant-folded: 6/6`, sin, cos and tan 1677/1677 cold and hot, the `use_ucrt_math` off control still differing, and exits 0. On a build of this branch with the `MIR.cpp` hunk removed and the `ecmaPow` hunk kept (probe branch, build run 41643031690) cold and hot pow are 1396/1396 but the literal arm is `3/6` and the guard exits 1, so the arm reaches the `MPowHalf` path and the hunk is needed. The arm calls each literal function 100000 times per pair, far above `javascript.options.ion.threshold` (1500), and keeps every result.

**What misled the investigation.** The issue called it a last-bit difference in `Math.pow` and `Math.exp`. The probe's `exp` is `a ** b` on the same inputs, not `Math.exp`, so there is one failure, and the printed hex shows it is a sign bit; the likely causes for a last-bit difference (FMA contraction, a libm fall-through) were all ruled out by reading the bits first. The patch comment saying SpiderMonkey's square-root shortcuts are the same on every platform was true for numbers only.

## #378: the Python and TypeScript launchers handed a symlinked or ".." executable path to the macOS app

**Fixed by:** the PR that closes #378. **Found by:** reading both launchers for the shape of #362, then launching the fork.2 macOS arm64 app through bare Playwright 1.58.

**Symptom.** `[err] Couldn't load XPCOM.` from `playwright.firefox.launch(executable_path=...)` for a symlink to the binary and for a path with a `..` component. An absolute path and a plain relative path launched.

**Root cause.** Python's `launch_options` converted only a `str`, with `os.path.abspath`: absolute, `..` collapsed, symlinks kept, and a `Path` argument untouched (`python/src/camoufox/utils.py`, the `isinstance(executable_path, str)` check). TypeScript used `path.resolve` (`typescript/src/utils.ts`): the same, minus the `Path` case. The launchers read `application.ini`, `properties.json` and the fonts from beside that path, so a symlink kept outside the build also failed earlier, with a missing file, which hid the XPCOM error.

**Fix.** Python resolves the value once where it enters, for `str` and `Path` alike, with `os.path.realpath`. It sits above the version read, the GPU probe and the returned `executable_path`, which all use the one value. TypeScript uses `fs.realpathSync(path.resolve(p))` when the file exists, and leaves a missing binary to the existing read of its files, which names `application.ini`. The Python function imports `realpath` and `fspath` by name, because `launch_options` has an `os` parameter that shadows the module; a first attempt with `os.path.realpath` failed on that.

**Evidence.** Python `tests/test_executable_path_resolution.py` (symlink and `..`, each as `str` and as `Path`) and TypeScript `executable_path resolution` in `tests/launch.test.ts` (symlink, `..`, a missing binary), none of them needing a browser. On main: Python 3 of 4 red (symlink as `str` and `Path`, `..` as `Path`; `..` as `str` already passed), TypeScript 1 of 3 red (the symlink; `..` and the missing binary already passed). After the fix all pass.

**What misled the investigation.** The goapi fix for #362 was written from a test that used `..` and called it a relative path, so the same shape looked like it applied to a plain relative path in the other launchers too. It does not: only `..` and symlinks fail, and each launcher already normalized one of them.

## #338: stock-gpu-parity crashed on a hosted Windows runner

**Fixed by:** the PR that refs #338; #338 stays open for `windows-crt-math` on macOS (#317) and the macOS runner's GPU spelling. **Found by:** e2e run 41584656260, `stock-gpu-parity.py` on the Windows x86_64 build of main.

**Symptom.** The guard died with a traceback, not a verdict: `KeyError: '{"vendor":"Google Inc. (Microsoft)","renderer":"ANGLE (Microsoft, Microsoft Basic Render Driver (0x0000008C) Direct3D11 vs_5_0 ps_5_0), or similar"}'` from `webgl._pin`.

**Root cause.** Three layers, each hidden by the one above.
1. `nearest_device` looked up the host GPU's own recorded devices. The earlier gate (`utils.plan_rendering`: a software renderer matches any GPU) let Microsoft Basic Render Driver through, but fpgen never recorded it on Windows, so the lookup raised. Linux's llvmpipe is recorded, which is why no Linux run ever reached this.
2. Once a device came from the whole OS, its disagreement count was `sum(stock.get(k) != v for k, v in recorded.items())`: it counted only the device's own keys. A device with no WebGL2 records fewer values, so it looked closest to a stock that has WebGL2, and the probe page threw `ReferenceError: WebGL2RenderingContext is not defined` and never reported (`did not report within 120s`).
3. The guard then expected Camoufox to claim the host's GPU. `webgl_for_gpu` refuses a GPU fpgen never recorded (`ValueError: No recorded WebGL data for vendor 'Google Inc. (Microsoft)'`), so the identity is the chosen device's GPU, and its `7937` renderer string differs from stock's by construction.

**Fix.** `nearest_device` takes the OS's recorded devices when the host GPU is not recorded, and counts a value stock reports and the device lacks as a disagreement (`stock.keys() | recorded.keys()`). For an unrecorded host GPU the guard expects the chosen device's GPU and does not compare the renderer string `7937`. A recorded GPU, including llvmpipe, takes the same path as before. Tried and rejected: pinning the host's own vendor and renderer (`launch_options` raises, layer 3).

**Evidence.**
- Red to green, `python/tests/test_stock_gpu_parity_device.py`: the unrecorded Basic Render Driver raised `KeyError` on the first commit's parent; a stock with half its WebGL2 values changed picked a device without WebGL2 until the count included missing keys.
- Windows, same build (41570521384), guard alone: `KeyError` (run 41584656260), then `WebGL2RenderingContext is not defined` (41595395212), then a wrong claimed GPU (41595985110), then `ValueError` from the host-GPU pin (41596630988), then `1/1 guards passed` (41598036743).

**What misled the investigation.** Each failure looked like the last one's cause fixed: the lookup crash hid the missing-key count, which hid the claim. The guard's own docstring said a software renderer "is not gated here", which made the first crash read as an oversight in one line rather than a path never run on a host whose software GPU is unrecorded. This guard passes on Windows only because the identity differs from the host, so green here says the browser-owned values follow stock, not that the host's GPU is claimed.

## #375: the Skiplist audit failed on every run once pip 26.3 came out

**Fixed by:** the PR that closes #375. **Found by:** Tests run 41553986984 on PR #374, `Skiplist audit`, with no code in the PR that could reach it.

**Symptom.** `ci.run_skiplist_audit` died while installing the upstream suite's requirements: `ERROR: Distributions from PyPI cannot declare direct URL dependencies. autobahn depends on web3[ipfs] @ git+https://github.com/ethereum/web3.py.git#v6.0.0-beta.9#egg=web3 ; extra == "all"`. The same job had passed on main about nine hours earlier (run 41475235918).

**Root cause.** `make_venv` in `ci/suite.py` ran `pip install --upgrade pip` in the fresh venv, so the suite's install ran under whichever pip PyPI had that day. playwright-python v1.62.0 pins `autobahn==23.1.2` in `local-requirements.txt`, and that release lists a `git+https` dependency in its `all` extra, which nothing in the suite selects. pip 26.3 (published 2026-11-02 20:34Z, between the two runs) applies PyPI's direct-URL rule to extras as well: "Apply PyPI's direct URL dependency restriction to extras and cached wheels" (pypa/pip#14341). Earlier pip checked only the dependencies it installed.

**Fix.** `make_venv` installs `pip==PIP_VERSION` (26.2.2) instead of upgrading. The constant carries the reason, and says to raise it once a venv for the current tag installs under the newer pip. Alternatives rejected: skipping the audit or letting the install fail quietly (the audit is the check), `--no-deps` (drops the suite's real dependencies), and a constraint on autobahn (the pin is upstream's, and a different autobahn is not the suite the tag shipped with).

**Evidence.**
- Same `local-requirements.txt` (v1.62.0), fresh venvs, this host: `pip install --upgrade pip` gave pip 26.3 and the install exited 1 with the error above; `pip==26.2.2` exited 0 with autobahn 23.1.2, pytest 9.0.3 and Twisted 25.5.0 installed.
- Red to green: `test_the_suite_venv_pins_pip` records the commands `make_venv` runs. On the old `ci/suite.py` the pip install is a bare `pip` (`assert ['pip'] == ['pip==26.2.2']`); with the fix it passes.

**What misled the investigation.** The failing step is the audit, so the audit's skiplist looked like the suspect, but the error came from `pip` before any test ran. Nothing in the PR under test could have caused it: a red check with no related diff is a change in the environment, and an unpinned tool is where one comes in.

## #316: the stalled-apt tests failed on a loaded macOS host

**Fixed by:** the PR that closes #316. **Found by:** `python -m pytest ci/tests/test_apt_install.py` on a macOS host that was also running a patch-guard run.

**Symptom.** `test_a_stalled_update_fails_the_step_and_names_the_command` failed with `assert [] == ['update']` and `test_a_stalled_install_fails_the_step_and_names_the_command` with `assert 'apt-get install' in '::error::apt-get update did not finish in 1s\n'`. Linux CI never failed them.

**Root cause.** Both tests ran the real script with `APT_TIMEOUT=1` and a stand-in `apt-get` shell script, and expected the 1 s budget to expire on a command that was already running. `ci/apt_install.py` hands the budget to `subprocess.run(["sudo", "apt-get", *args], timeout=LIMIT)`, and that timer starts when `sudo` is spawned, not when the stand-in has written its first line. The stand-in has to start two shells and append to the call log inside the budget. When that takes longer than 1 s, the process is killed before it records anything (`calls == []`), and in the install test the healthy `update` step is the one that runs out of time, so the message names `update`. The script was right in both cases. The test measured its host's process start-up time against a fixed second. A chain of `sudo` and `apt-get` stand-ins took up to 0.49 s to start on an idle machine.

**Fix.** The two stall tests no longer wait for a timer. They replace `subprocess.run` with one that raises `TimeoutExpired` for the command under test, and assert what the script does with it: it passes `LIMIT` as the timeout, exits 124, prints `::error::apt-get <command> did not finish in <LIMIT>s`, and does not run the install after a stalled update. The other three tests, which run the real script with a 900 s budget, are unchanged. Alternatives that were rejected: a longer budget in the test (still a race against start-up time, and a loosened timeout), and a retry (hides the fault). What the new tests do not check is that Python kills a real child at the deadline. That is `subprocess.run`'s documented behaviour, not this script's.

**Evidence.**
- Red, deterministic: the old tests with a `sleep 1.5` before the stand-in's first line fail both, with the issue's exact output (`assert [] == ['update']` and `apt-get update did not finish in 1s`).
- Red, under load: 60 busy loops and 4 pytest processes at a time, 20 runs of the old file gave 19 runs with a failure (5 with one failing test, 14 with two).
- Green: the same load, 20 runs of the new file, 20 passes.
- The new tests can fail: without `timeout=LIMIT` in `apt()` two of them fail, and with the exit check removed so the install runs after a stalled update three do.

**What misled the investigation.** The message `apt-get update did not finish in 1s` in the install test reads like a stall in the script's own update step, but the update there is `exit 0`. Nothing stalled; the budget was simply shorter than the time to start the stand-in.

## #359: getter-cost-parity was red on the hosted macOS runner

**Fixed by:** the PR that closes #359. **Found by:** the macOS leg of the guard, red on and off with no code change.

**Symptom.** `getter-cost-parity.py` failed intermittently on the hosted macOS runner, on getters that differed from run to run, and passed on Linux.

**Root cause.** Two causes, one in the browser and one in the measurement.
- The browser. `navigator.hardwareConcurrency` did a per-context store read and a config lookup on every call, in `Navigator::HardwareConcurrency` and `WorkerNavigator::HardwareConcurrency`. Stock does neither. On the Linux runner the worker getter cost 20-26 ns more than its untouched control, and the main-thread one 16-20 ns more. A launch-level identity (store miss, then config lookup) cost 4-12 ns more than a context identity (store hit, early return), which is the gap the guard compares two columns across. The config lookup itself measured 3-6 ns natively (2.7 ns on a miss, 5.7 ns on a hit, M1 Pro, standalone benchmark), so the rest was the store read and the thread-local memo behind it, on every call.
- The measurement. The guard's docstring said: "Each figure is the fastest of several rounds over two launches, so a busy runner inflates both browsers rather than one." That does not hold on a hosted macOS VM. Two launches of the same browser differ there by 15-30 ns per getter (Linux: 1-3 ns), and the quietest launch of one browser against the quietest of the other is a comparison of two noise draws, with 30 ns as the gap being decided. A minimum over two cannot be stable at that spread.

**Fix.**
- `zz-stock-cost-parity.patch` now resolves the spoofed hardwareConcurrency once per `RoverfoxStorageManager` generation per navigator, in the `nsScreen::CamouSpoofed` pattern: `Navigator` and `WorkerNavigator` keep `{generation, user context id, value}` and refill only when the generation or the context id changes. A launch identity and a context identity take the same single comparison, so the two paths cost the same and there is no skip branch. Stock's work still runs first. The generation is an atomic: `BumpGeneration` is `fetch_add(release)` and `Generation()` is `load(acquire)`.
- The guard compares medians of `LAUNCHES = 6` launches, and scales Camoufox's cost by stock's control cost over Camoufox's control cost before the slower test (`verdict()`). `SLOWER_FACTOR` 2.0, `FASTER_FACTOR` 2.0 and `MIN_GAP_NS` 30 are unchanged. The same N runs on every OS. The cold first read keeps the fastest launch, because a lookup that blocks on the parent does so every time. A control that differs from stock by the slower test fails the run as not comparable, unscaled.
- A new guard arm launches with an explicit `navigator.hardwareConcurrency` that is not the host's core count (the launcher snaps an unset value to the host's, which would make the arm vacuous) and requires the main thread and a worker to report it on the first read.

What the guard compares across: separate processes (stock Firefox against Camoufox, and launch against context), on one page and one machine. Two things make them comparable: an untouched control getter in each scope (`screen.orientation.type` in a window, `navigator.onLine` in a worker) whose ratio between the browsers scales the rest, and the control failing the run when it differs. The first establishes that the probe and the machine's speed moved together, not that the binaries differ only by the patch.

How N was chosen. Simulation over every pair of N-subsets of 8 launches per browser, on fresh data from the fixed build (Linux run 41408378219, macOS e2e run 41434368730 on build 41408406642), six getters, both arms: 0.0% false failures at N = 4, 6 and 8 on both OSes. The 3x negative control (Camoufox values times 3) was caught in 100% of cells except mac `wkHW` N=4 launch (99.5%). N=4 reaches 2.01x on mac `innerHeight` (a gap of +24 saves it), N=6 peaks at 1.79x / +20 ns (mac) and 1.55x / +34 ns (Linux, a worker getter whose ratio stays under 2), N=8 at 1.53x / +13 ns. N=6 is the smallest where each limit holds on its own. The subsets are drawn from the same 8 launches, so they are not independent draws. About +5 minutes on macOS over two launches.

**Evidence** (Linux run 41408378219, median of 8 launches, Camoufox minus stock, launch / context):
- main `hardwareConcurrency` +29 / +32, against controls `screen.orientation.type` +19 / +22 and `navigator.onLine` +18 / +18, and untouched `innerWidth` +28 / +28;
- worker `hardwareConcurrency` +12 / +14, against its control `navigator.onLine` -1 / -1;
- launch minus context: 0 ns on every getter and control but one (worker `onLine`, -1 ns).
- macOS (e2e 41434368730) worker `hardwareConcurrency` +10 / +9 against a control +3 / +2, where the build before the fix had +47 / +24.
- Red to green: `ci/tests/test_getter_cost_verdict.py` holds `verdict()` against a getter at three times its control against stock's one times (fails), a uniformly 2.2x slower build (passes), equal costs (pass), a ratio over 2 under 30 ns (passes), and an early-return getter (still fails FASTER). Replacing the scaled cost by the raw one turns the uniform-build test red; removing the gap clause of the faster test turns the early-return test red. The real-browser negative control, a slow getter added on a probe branch and run through Linux CI, was never in this PR.

**What the guard can see.** A regression of about 3x its control (99.5-100% of simulated cells on the fixed build's data; 88-100% on the pre-fix mac data at N=4). Not an excess of 20-30 ns: run on the build before the fix, the same rule fails mac `wkHW` 4.5% of the time at N=4 (2.27x, +60 ns), 0.5% at N=6 (2.04x, +51 ns) and 0% at N=8. The evidence that the fix removed that excess is the probe tables above, not the guard going green.

**Residual, stated as measured.** The worker `hardwareConcurrency` still costs about 12-15 ns over its control on Linux (+12 / +14 against -1 / -1), main-thread about 10-14 ns over its controls: under `MIN_GAP_NS` (30), not zero. The normalised cost of Camoufox's getters against stock's is still about 1.5-1.86x on the runner. The config lookup measured 3-6 ns; the rest of the per-getter excess also sits on getters the fork does not touch: `innerWidth`, `innerHeight` and `screen.orientation.type` read +17 to +33 ns over stock on Linux. That it comes from the build having no PGO or LTO is inferred from the mozconfig, not isolated by a build with them. No PGO issue is filed: one machine pair is not cross-machine evidence.

**What misled the investigation.**
- A control-normalised ratio per launch does not tighten the spread (its CV was equal or looser), which is why the fix is a median and not a better ratio. It was tried first.
- Mac local runs showed a FASTER failure (39 ns against 71) that was a loop artefact: `colorDepth` and `pixelDepth` share `nsScreen::PixelDepth`, and `pixelDepth` read 85 ns in the same launch.
- The new guard arm failed once (`first page read=8 first worker read=8` for a requested 3, probe run 41438746894, job 125272343860) while the same browser passed in the PR's run. Not the browser: with no `os`, the launcher draws a random identity, and on an Apple Silicon draw `coherence.py` snaps the user's core count up to 8 (`appleSiliconCores`, `_repair_apple_silicon_cores`). The arm now launches as `windows`.
- The first fix read is not a fail-open: a navigator that has not resolved a value returns stock's, so the guard's new arm needs an explicit value to be non-vacuous.

## #362: the macOS app exited with "Couldn't load XPCOM." when the executable path had a "..", or was a symlink

**Fixed by:** the PR that references #362. **Found by:** a developer Mac, where every launching goapi test failed with `camoufox: Browser.enable: juggler: EOF` after 0.01 s.

**Symptom.** `Browser.enable: juggler: EOF` at once, and with `WithDebug(true)` the single line `Couldn't load XPCOM.`. The same app started from a shell with an absolute path.

**Root cause.** The macOS app finds libxul from the path it is started with. `Launch` handed `WithExecutablePath`'s value to `exec.CommandContext` unchanged. Started by hand, `Camoufox.app/Contents/MacOS/camoufox --headless --version` printed the version for the absolute path and `Couldn't load XPCOM.` for each of: a path with a `..` component and a symlink to the binary. A plain relative path (`Camoufox.app/Contents/MacOS/camoufox`) launches. The first write-up of this entry said a relative path fails too; it had tested `../x/Camoufox.app/...`, which has a `..`, and the mistake was found while checking the Python launcher (#378). The reporter's own spelling is not recorded in the issue, so that one of these three was the reporter's is an inference; the symptom and the output match.

**Fix.** Just before it starts the browser, `Launch` resolves the path the way `exec` does (`exec.LookPath`: a bare name is searched on PATH, a path with a separator is checked as given), then makes it absolute and resolves symlinks (`filepath.Abs`, `filepath.EvalSymlinks`). A missing binary now fails with `camoufox: resolve executable path: ...` instead of the browser's start error. A first version used `filepath.Abs` alone and turned a bare `camoufox` into `<cwd>/camoufox`, which broke a name found on PATH; the `path` subtest covers it. The Linux launch uses the same path, so the fontconfig lookup in `launchEnv` also gets the real location.

**Evidence.** `TestLaunchResolvesTheExecutablePath` launches through four spellings (a plain relative path as a control that works unresolved, `..`, symlink, bare name on PATH). Red before the fix: `..` and symlink with `Browser.enable: juggler: EOF` (the bare name went red only against the first version of the fix, which used `filepath.Abs` alone); green after, 4 of 4, three runs in a row, with the fork.2 macOS arm64 app (macOS 15.7.4, Go 1.27.3, scratch HOME). The existing launching tests passed with a clean absolute path before and after.

**What misled the investigation.** The issue ruled out the environment, the arguments and the inherited pipes, and it did. A path that is spelled differently is none of those, and a shell test used an absolute path while `go test` was driven with whatever `CAMOUFOX_BIN` held. My first attempt to reproduce passed for the same reason: it used a clean absolute path. The failure appeared only when a probe test took its path from `$PWD/../..`.

## #371: TestWatchMutations raced the page's own timer

**Fixed by:** the PR that closes #371. **Found by:** `goapi (browser)` in Tests run 41405543370 on PR #364, whose diff did not touch the test. It failed again on main at 4ab01128 (Tests run 41425224297, job 125231861359, 8.71 s), so it was not rare.

**Symptom.** `mutation_test.go:72: timed out waiting for mutation`, `--- FAIL: TestWatchMutations (9.60s)`. The same test passed on the previous head of that PR and on two other PRs running at the same time.

**Root cause.** The test page appended its `<div>` from `setTimeout(..., 100)`, which starts at load. The test armed `WatchMutations` only after `Goto(DOMContentLoaded)` returned. When arming took longer than 100 ms, the append had already happened, nothing mutated afterwards, and the test waited out its 5 s.

**Fix.** The timer is out of the page. The test appends with `p.Evaluate` after `WatchMutations` returns, so the mutation is ordered strictly after the observer exists. The DOM is shared across worlds, so an isolated-world append still mutates. Raising the timer's delay would only have moved the threshold.

**Evidence.** Old test with a 300 ms `time.Sleep` between `Goto` and `WatchMutations`: timed out 3 of 3 runs. Fixed test, no sleep: passed 3 of 3. Fixed test with the same 300 ms sleep: passed.

**Checked and left alone.** `wait_test.go` (200 ms timer) uses `WaitFor`, which polls state, so a timer that fires before the call is armed leaves the element already visible. `binding_test.go` (1500 ms timer) is a negative control: a slower runner only makes the late listener later.

**What misled the investigation.** Nothing; the log line named the wait. The red run was not available from CI, so the gap was injected to make the race deterministic.

## #358: the Windows build lacked chrome://global/content/defaultagent/, a page could tell it from Firefox

**Fixed by:** the PR that closes #358. **Found by:** `contentaccessible-parity` on the fork.2 Windows build, the first run of that guard on Windows after #338.

**Symptom.** The guard reported one difference from stock Firefox 158.0.1 on Windows: `omni.ja|content|global: MISSING vs stock -- chrome/toolkit/content/global/defaultagent/default-browser-notification-privacy-image.svg`. A page can load that file from stock Firefox (`<img src="chrome://global/content/defaultagent/default-browser-notification-privacy-image.svg">`) and not from Camoufox.

**Root cause.** `browser/assets/base.mozconfig` sets `--disable-default-browser-agent`. `toolkit/moz.build` then skips the directory that holds the file: `if CONFIG["MOZ_DEFAULT_BROWSER_AGENT"]: DIRS += ["mozapps/defaultagent"]`. That directory's `jar.mn` is what registers `content/global/defaultagent/...svg` in `toolkit.jar`, so the file never reaches `omni.ja`. The `global` package is `contentaccessible=yes`. The agent's gate is `CC_TYPE == "clang-cl"`, which the Windows cross build satisfies (target `x86_64-pc-windows-msvc`), so the stock Windows build has the file and no other OS does.

**Fix.** `contentaccessible-parity.patch` lists the same file again in `toolkit/content/jar.mn` under `#ifdef XP_WIN`, from the same source path (`/toolkit/mozapps/defaultagent/assets/`). The agent stays disabled. This is the same shape as the crash reporter pages in that patch. The bytes match the recorded Windows manifest: SHA-256 `049284011a35af8bfead24032f90d214f13db34d371abcf66ad37c9451421c47`. The alternative, building the agent's directory without the agent, was not tried: that directory's `moz.build` also compiles the agent.

**Evidence.** Red: e2e run 41051584695, job 124048727857, on a probe branch that ran the guard. Green: see the PR for run and job ids.

**What misled the investigation.** Nothing was misleading, but the guard could not run on Windows before #338, so the difference sat unmeasured since the mozconfig line was written. A Linux or macOS green says nothing about it (lesson 3).

## #353: the build-tester crashed on Windows printing box-drawing characters

**Fixed by:** the PR that closes #353. **Found by:** a probe run of the build-tester against a Windows build zip on a GitHub Windows runner.

**Symptom.** `python -m ci.run_build_tester` exited 1 on Windows before grading, and the gate reported `build-tester exited 1 without writing build-tester-result.json`. The child's traceback ended in `UnicodeEncodeError: 'charmap' codec can't encode characters in position 2-61` at `print(f"\n{'─' * 60}")` in `scripts/runner.py`.

**Root cause.** The suite's report is written with box-drawing characters, check marks and em dashes (`runner.py`, `certificate.py`). Python takes the encoding of a piped stdout from the Windows locale, which is cp1252 and has none of them. On Linux and macOS it is UTF-8, so the suite never failed there.

**Fix.** `scripts/run_tests.py`, the one entry point of the suite, reconfigures stdout and stderr to UTF-8 before it prints anything, so every print in the suite is covered. The alternative, dropping the non-ASCII characters, would have changed the certificate and every message that uses them for one platform's locale. Setting `PYTHONUTF8=1` in the caller would hide the crash for that caller only, and the next one to run the suite would hit it again.

**Evidence.** `test_build_tester_prints_box_drawing_under_a_cp1252_stdout` runs `run_tests.main` in a child with `PYTHONIOENCODING=cp1252` and a stand-in suite that prints a box-drawing line. Without the fix it fails with the `UnicodeEncodeError` above; with it, it passes and the bytes on stdout decode as UTF-8.

**What misled the investigation.** Nothing; the cause was in the traceback. The class is the same as #311 and #314: a script that assumed Linux and macOS defaults.

## #338: eleven patch guards could not run, or measured nothing, on Windows and macOS

**Fixed by:** the PR that closes #338. **Found by:** runs of the guards on the fork.1 macOS app and on e2e probe branches against the fork.2 Windows and macOS builds.

**Symptom.** On Windows, `input-ack-backstop` died on `signal.SIGKILL`, `contentaccessible-parity` and `stock-gpu-parity` called `unzip` and `gpg` in ways Git's msys builds mishandle, `worker-config-reads` ran 1-5 contexts in 60 s, and the guards that needed Xvfb or `/proc` failed before measuring. On macOS the guards that need Linux tools started a virtual display that does not exist, and `windows-keyboard` and `system-font-alias-stall` read the host and compared nothing.

**Root cause.** Each guard assumed Linux. `os.kill(pid, signal.SIGKILL)` has no Windows spelling. Git's msys `gpg` prefixes the working directory to an absolute Windows path. Git's msys `unzip` reported "filename not matched" for patterns that match, for a cause not found. Four spinning workers on a 4-vCPU Windows runner starve the start of a new content process (61 s). `contentaccessible-parity` had one manifest, recorded from Linux Firefox, so it could not be compared with any other OS.

**Fix.** `ci/run_patch_guards.py` keeps `LINUX_ONLY` (five guards whose subject is Linux) and adds `NOT_ON` for the two guards that do not apply on one platform for that platform's reason; the runner counts them apart from the passes and prints the reason. Guards that only needed a display use the host's. `input-ack-backstop` kills with psutil, `worker-config-reads` uses two workers on Windows, `stock-gpu-parity` and `contentaccessible-parity` unpack with 7-Zip, `hdiutil` or `zipfile` and run `gpg` from a relative path, and the manifest generator reads jars with `zipfile` and has one manifest per OS (`contentaccessible-manifest-macos.json`, `-windows.json`). `windows-keyboard` gains a macOS arm that measures the editor caret with a control (`input:windowsKeyboard` off). `windows-crt-math` skips its control on a Windows host, where the host libm is the CRT. `stock-gpu-parity` now applies the launcher's own rule (`utils.plan_rendering`: a software renderer matches any GPU, a hardware GPU must be recorded) and says why it fails.

**Not fixed, filed.** Windows `contentaccessible-parity` finds a real difference, the missing `defaultagent` resource (#358). `getter-cost-parity` fails on the hosted macOS runner (#359). `stock-gpu-parity` failed on both hosted runners: its gate demanded a recorded GPU even from a software renderer, which the launcher does not (Windows runner: Microsoft Basic Render Driver); on the macOS runner stock says `Apple Inc.` where fpgen has `Apple`, so the launcher too treats that GPU as unrecorded. `windows-crt-math` on macOS is #317.

**Evidence.** See the PR for run and job ids.

**What misled the investigation.** A Linux green said nothing about the other two OSes (lesson 3). `webdriver-bidi-tabs` hung on one developer Mac for the fork.1 and the fork.2 apps and passed on the CI macOS runner; it was a condition of that Mac, not of the browser. A log is only about the binary the run unpacked, so every probe prints the BuildID it ran against.

## #356: Vietnamese text drew with the wrong glyphs in the window of a Camoufox on a Mac

**Fixed by:** the PR that closes #356. **Found by:** a goapi session on a macOS host with a Windows identity, whose window showed garbled Vietnamese while its screenshots were correct.

**Symptom.** On a macOS host with a Windows or Linux identity, Vietnamese text (and any text drawn from a bundled face such as Segoe UI or Arial) appeared in the window with wrong glyphs: the right letters in the DOM, other outlines on screen. `Page.screenshot`, the screencast and Marionette captures of the same page were correct, so nothing the automation could read showed it.

**Root cause.** On macOS, WebRender rasterizes glyphs in the GPU process. Content does not send it a font: it sends a descriptor made of a PostScript name and a file path (`UnscaledFontMac::GetFontDescriptor`, `ScaledFontMac.cpp:373-412`), and `add_native_font` (`gfx/wr/wr_glyph_rasterizer/src/platform/macos/font.rs:272-325`) looks the font up by that name and then adds the path as `kCTFontURLAttribute`, ignoring a failure (`if let Ok`). CoreText ignores the URL for a file that is not registered in the calling process, and falls back to another font (`Helvetica.ttc` here), whose outlines are then drawn with the bundled font's glyph ids. The bundle is registered only with `kCTFontManagerScopeProcess`, by `CoreTextFontList::ActivateFontsFromDir`, which only the `CoreTextFontList` constructor called. The GPU process never creates a `gfxPlatform` (`gfxPlatform.cpp:788` asserts it), so it never had a font list and never registered the bundle. A Windows or Linux host is not affected by reading: WebRender gets a file path there (`bindings.rs:2996-3011`, `UnscaledFontFreeType.cpp:69-78`).

**Fix.** `font-hijacker.patch` splits the gate and the activation out of the constructor into `CoreTextFontList::ShouldActivateBundledFonts` (pref `gfx.bundled-fonts.activate` not 0 and spoofed OS not macOS) and `ActivateBundledFonts` (nullable family set), and `GPUParent::RecvInit` calls them right before `wr::RenderThread::Start`. The directory comes from `gfxVars::GREDirectory()`, because `NS_GetSpecialDirectory(NS_GRE_DIR)` fails in the GPU process: the first version of the fix used it, built green, and registered nothing. Alternatives that were not taken: resolving the font by name in WebRender (refuted below), and leaving it to the user to turn the GPU process off (`layers.gpu-process.enabled=false` draws correctly, and is the reference of the test).

**Evidence.** `e2e/journeys/test_10_bundled_fonts_in_the_window.py` captures the real window (by window id, never the screen) in three launches: default, GPU process off, GPU process off again. It requires the rows to differ from a blank window's crop (else VACUOUS), the two GPU-off launches to be equal (else NOT COMPARABLE), and default equal to GPU-off. Red before the fix, locally and on CI (runs 41023853587 and 41025002946, job 123960947661, BuildID 20261027060636): the first two checks ok, the third failing. Green after: run 41098518733 on build 41064214560 (head 364090f2), both drivers, all three checks ok, 316138 bytes against 316138. `MOZ_LOG=fontlist:4` on that build reads `bundled-fonts gate gfx.bundled-fonts.activate=1 native-identity=0` and `bundled-fonts activating .../Contents/Resources/fonts` in the parent, the GPU process and every content process, for Windows, Linux and macOS-platform identities, and no `no fonts directory` line. On build 41026066613 (the NS_GRE_DIR version) the GPU process read `no fonts directory`. With `gfx.bundled-fonts.activate=0` in the profile the gate line reads 0 in every process, no activation follows, and the window draws legible system-font Vietnamese. The guard is `bundled-fonts-registered-in-the-macos-gpu-process` in `ci/tribal-rules.yml`.

**What this does not cover.** Canvas text under accelerated or remote canvas may reach the same lookup (`RecordedEventImpl.h:1511-1525`), but a non-host identity reads canvas back randomized, so it could not be measured. The `go` driver is excluded from the journey, because goapi applies prefs after the browser starts and `layers.gpu-process.enabled` is read at startup.

**What misled the investigation.** Every capture path that avoids WebRender (`Page.screenshot`, `drawSnapshot`, `CrossProcessPaint`, the screencast) paints the page correctly, so a clean screenshot said nothing; only a capture of the window shows it, and `remote.screenshot.use_readback` is not supported on macOS. The first hypothesis, that WebRender resolves the PostScript name to another copy of a duplicated name, was refuted: with the files registered, 9 of 9 name-plus-URL lookups returned the requested file, and unregistered ones all returned `Helvetica.ttc`. goapi's `WithFirefoxUserPref("layers.gpu-process.enabled", false)` had no effect, which made the first GPU-off reference invalid until the pref went into the profile's `user.js`. A stale window position (read before the window settled) shifted the crop by 50 px and was caught by the off-against-off control. And a green build said nothing about the GPU process: only its own log line showed the directory lookup failing.

## #354: a macOS build hung in mach's terminal-notifier and was cancelled at the 6 hour job limit

**Fixed by:** the PR that closes #354. **Found by:** `build.yml` run 40983620975 (`build (macos, arm64)`, job 123829360348).

**Symptom.** The `Build` step ran from 01:29Z, mach finished compiling at 03:34:50Z, and the step then produced no output until GitHub cancelled the job at 07:05:10Z. No artifact and no cache were saved.

**Root cause.** After a successful build mach calls `BuildBase.notify` (`python/mozbuild/mozbuild/base.py`), which runs `terminal-notifier` on macOS and waits for it. The last log lines are `105:02.68 /opt/homebrew/lib/ruby/gems/3.4.0/bin/terminal-notifier -title 'Mozilla Build System' -group mozbuild -message 'Build complete'` and then nothing; in the passing run 40882163721 the next line, `To view a profile of the build`, follows 1.3 seconds later. The function returns first when `MOZ_NOSPAM` or `MOZ_AUTOMATION` is set, and `build.yml` set neither.

**Fix.** The `Build` step sets `MOZ_NOSPAM=1` and has `timeout-minutes: 240`, 52 minutes over the slowest passing Build step (188 minutes, macOS arm64), so any other hang fails in four hours instead of six. `MOZ_AUTOMATION` was not used because it changes more than notifications.

**Evidence.** `test_the_build_step_cannot_hang_on_mach_s_notifier_or_run_to_the_job_limit` in `ci/tests/test_fork_workflow.py` failed on main (`MOZ_NOSPAM` absent) and passes with the change. The effect is read from the Firefox 158.0.1 source, `python/mozbuild/mozbuild/base.py`, `BuildBase.notify`: line 652 is `if "MOZ_NOSPAM" in os.environ or "MOZ_AUTOMATION" in os.environ:`, line 653 is `return`, and `terminal-notifier` is looked up at line 657 and run at line 663, after that return. No macOS build has run with the change, so the fix is unexercised until the first macOS build from main after the merge; that build's log must show no `terminal-notifier` line after `Build complete`.

**What misled the investigation.** The REST logs endpoint returned the job without any `Build` step output, which made the run look like it died in setup; `gh run view --log --job` has the step. The ccache miss rate (99.98%) looked like the cause of the long run, but the compile had finished in 105 minutes.

## #348: goapi pages raced on their handler list, and closed pages kept their handlers

**Symptom.** Under `go test -race`, a `BrowserContext.OnPage` handler that calls `Page.OnDialog` while the browser detaches the page is reported as a data race on `Page.subs`. Separately, a page that had been closed still received events for its session: handlers set with `OnDialog`, `OnConsole`, `OnPageError`, `OnCrash`, `OnRequest`, `OnResponse` and `OnFileChooser` stayed registered on the connection, and with them the `*Page` they captured, for the life of the browser.

**Root cause.** `Page.subs` was appended to at ten internal sites (`page.go`, `frame.go`, `dialog.go`) with no lock, while `finish()` ranged over it and set it to nil with no lock, on the read loop. `BrowserContext.publish` calls the `OnPage` handlers outside `pagesMu`, so a handler can register handlers while a detach runs `finish()`; an append after `finish()` was never deregistered. The public `On*` methods returned their subscription to the caller and never recorded it in `p.subs`, so `finish()` could not remove it.

**Fix.** One helper, `Page.own`, records a subscription under `p.mu`, and deregisters it at once when the page has already finished. Every internal registration and every public `On*` goes through it. `finish()` swaps the slice out under `p.mu` and deregisters outside the lock. The public methods still return the `Subscription`, and `p.Off` still works; deregistering a subscription twice does nothing.

**Evidence.** Red, then green, in `goapi/page_subs_test.go`, which drives a scripted connection and needs no browser: `TestOnPageHandlerRegisteringHandlersRacesDetach` reported `WARNING: DATA RACE` between `Page.finish` and `Page.OnDialog` and failed with `500 dialog handlers registered during the detach still run after the page closed`; `TestPageClosingDeregistersItsPublicHandlers` failed for `OnDialog`, `OnConsole`, `OnPageError`, `OnCrash`, `OnRequest` and `OnResponse` with `ran 2 times; it ran again after the page closed`. Both pass with `-race` after the fix. The leak test delivers each event once while the page is open first, so a handler that was never called cannot pass for a deregistered one.

**What misled.** The tests do not count handlers on the connection, which would have needed an accessor on `juggler.Connection` only for tests; they check what the leak does, which is call the handler of a closed page. `OnFileChooser` has the same fix but no test: its registration makes a blocking call that the scripted connection does not answer.

## #311, #314: the patch-guard runner and several guards failed on Windows and saw nothing on macOS

**Fixed by:** the PR that closes both. **Found by:** a run of the spoofing group on real Windows 10 against the fork.1 build.

**Symptom.** `python -m ci.run_patch_guards` died after its first guard with `AttributeError: module 'os' has no attribute 'sysconf'`. Run guard by guard, `context-lists-across-processes.py` and `system-font-alias-stall.py` raised `UnicodeDecodeError: 'charmap' codec can't decode byte 0x9d`, and `ipv4-only-network.py`, `webgl-live-state.py` and `webgl-renderer-pair.py` failed for lack of `unshare`, `ip` and a virtual display.

**Root cause.** Three assumptions that Linux CI satisfied. `leftover_browsers` read `/proc` and called `os.sysconf("SC_CLK_TCK")`: that raises on Windows, and on macOS there is no `/proc`, so the loop found nothing and reported every guard clean, which made the check vacuous rather than failing. `read_text()` and `open()` without `encoding=` use the locale codec, cp1252 on Windows, which cannot decode bytes in `fonts.json`. And three guards build a Linux network namespace or an Xvfb display, which have no counterpart elsewhere.

**Fix.** `leftover_browsers` lists processes with psutil (already in `ci/requirements.txt`) that run from the binary's directory, and raises when no process can be read at all. Every `read_text`, `write_text` and text-mode `open` in the guards, `ci/` and `e2e/` names `encoding="utf-8"`. `LINUX_ONLY` in `ci/run_patch_guards.py` makes the runner report those three guards as not applicable off Linux, counted apart from the passes ([tribal rule](../ci/tribal-rules.yml) `linux-only-guards-are-not-applicable-elsewhere`). Not taken: reading `/proc`, `ps` and PowerShell separately (three code paths for one list), and per-guard skips (a skip reads as green).

**Evidence.** Red then green in `ci/tests/test_ci.py`: `test_text_files_are_read_and_written_as_utf_8` listed 51 call sites before the change and none after; `test_leftover_browsers_sees_a_process_started_from_the_browsers_directory` returned an empty list on macOS before the change; `test_a_linux_only_guard_is_not_applicable_elsewhere_and_not_a_pass` ran `ipv4-only-network` on a darwin stand-in before the change and skipped it after.

**What misled the investigation.** The leftover check passing on macOS read as "no leftovers"; it could not see any process. A first version of its test read the child's executable too early: on a macOS framework Python the launcher re-executes into `Python.app`, so the path differs until the script runs.

## #335: the macOS build failed in "Setup and bootstrap" because patch.py ran `~/.cargo/bin/rustup`

**Fixed by:** the PR that makes `browser/scripts/patch.py` run `rustup` from `PATH`. **Found by:** `build.yml` run 40813393344, job 123249229239 (`build (macos, arm64)`, image `macos-26-arm64` 20261021.0445.8).

**Symptom.** `sh: /Users/runner/.cargo/bin/rustup: No such file or directory`, `make: *** [set-target] Error 1`, then `fatal error: command '~/.cargo/bin/rustup target add "x86_64-apple-darwin"' failed`. Job 123236045061 of run 40809437503, on image 20261013.0424.1, passed the same step.

**Root cause.** `add_rustup()` in `browser/scripts/patch.py` ran `~/.cargo/bin/rustup target add "<target>"`, a path only a rustup-installed toolchain has. Every other rustup call in the build, including the `build.yml` steps before it, uses `rustup` from `PATH`, so a runner whose own rustup lives elsewhere passes them and fails here.

**Fix.** `add_rustup()` runs `rustup target add` from `PATH`. A leg without rustup on `PATH` still fails the build, with `fatal error: command 'rustup target add ...' failed`: `ci/tests/test_patch_rustup.py` pins both cases. Where rustup comes from on each leg that runs `patch.py`: the Linux runner legs (Linux, and Windows cross-compiled) and the macOS runner both run bare `rustup` in the `build.yml` steps ahead of "Setup and bootstrap"; `browser/Dockerfile` puts `/root/.cargo/bin` on `PATH`; `browser/scripts/install-deps.sh` sources `~/.cargo/env` after installing it.

**Evidence.** See the PR.

**What misled the investigation.** The `build.yml` comment at the macOS install step already named image 20261021 and its rustup, and pinned the toolchains through `PATH`, so the image was thought handled. The log line `info: self-update is disabled for this build of rustup` appears on the passing image too, so it does not tell the images apart. That the older image had `~/.cargo/bin/rustup` is inferred from the two outcomes, not read: no job printed `command -v rustup`.
## #325: a Linux claim on a Windows or macOS host drew the Apple and Microsoft faces for Linux names

**Fixed by:** the PR that adds `browser/patches/zzz-linux-font-aliases.patch`, `browser/additions/camoucfg/FontAliasesLinux.hpp` and `browser/scripts/gen-font-aliases.py`. **Found by:** the face log (`CAMOU-FL face`, #327) read on a Windows host.

**Symptom.** A launch with `os="linux"` on Windows or macOS measured text in the Apple and Microsoft files of the flat package. `Helvetica` drew `Helvetica`, `Arial` drew `Arial`, `Courier New` drew `Courier New`, and `serif`, `sans-serif` and `monospace` drew `Times`, `Helvetica` and `Courier New`. A Linux host draws `Nimbus Sans`, `Arimo`, `Cousine`, `Nimbus Roman`, `Nimbus Sans` and `Cousine` for the same requests with the same font list.

**Root cause.** On Linux, fontconfig answers a named lookup through the aliases in `browser/bundle/fontconfig/linux/fonts.conf`, and Gecko takes every family before the sentinel (`gfxFcPlatformFontList.cpp:2564-2608`). DirectWrite and CoreText have no fontconfig, and the flat Windows and macOS packages hold the Apple and Microsoft files under those exact names, so the lookup found them. The generic path (`CamouGenericCandidate`) follows the same name resolution, so the generics drew them too.

**Fix.** The browser applies the conf's answer itself. `gen-font-aliases.py` reads each Linux name no Linux face carries through `fc-pattern` against the staged bundle and writes `FontAliasesLinux.hpp`. `zzz-linux-font-aliases.patch` rewrites such a name to its admitted targets in `gfxPlatformFontList::FindAndAddFamiliesLocked` when the context claims Linux, and in `gfxDWriteFontList` before the DirectWrite substitution. A target that is itself an alias key is skipped, so the rewrite cannot recurse. `test_font_aliases_table.py` fails when the header differs from the bundle, and prints the diff.

**Not tried / failed.** Removing the Apple and Microsoft files from a Linux claim's list was not possible: the allowlist filters by family name, and the same files serve the Windows and macOS contexts of the same package. Reading the answer from `fc-match` on the Windows host was not possible either, because it has no fontconfig. The generics' realism when no row key resolves is a separate gap (#333).

**Evidence.** `e2e/journeys/test_09_linux_claim_fonts.py` reads the drawing face from the face log. Red: e2e run 40837110717 (job 123324742569) on the Windows build 40809452153 of main 0190fa38 fails with `Helvetica: drew 'Helvetica', the Linux host draws 'Nimbus Sans'` and nine more requests. Green: e2e run 40837114640 (job 123326864251) on the Windows build 40809427405 of the branch, 1 passed. The same test passes on the Linux leg of the branch's Tests run, which proves the expected table is what fontconfig draws.

**What misled the investigation.** Ink quantization and `fc-match` output looked like a verdict and were not: neither reads the face that drew. The first Linux-host reference was itself a leak (#329). The first drift failure of the table test looked like a fontconfig version dependence and was a trailing blank line: the committed header ended in two newlines and the generator writes one, so the diff was one empty line, found only once the test printed it.

## #313: on Windows the first `voiceschanged` carried no spoofed voices

**Fixed by:** the PR that moves the `MaskConfig::MVoices` block of `voice-spoofing.patch` ahead of the speech services. **Found by:** `spoofed-voice-speaks.py` on the `v158.0.1-beta.34-fork.1` Windows build.

**Symptom.** On real Windows a launch with `voices` in `CAMOU_CONFIG` read 0 voices on its first `voiceschanged`: `speechSynthesis.getVoices()` was empty at that event and held the spoofed voices only at the second.

**Root cause.** `nsSynthVoiceRegistry::GetInstance()` (`dom/media/webspeech/synth/nsSynthVoiceRegistry.cpp:167` at FIREFOX_158_0_1_RELEASE) started the services with `NS_CreateServicesFromCategory(NS_SPEECH_SYNTH_STARTED, ...)` before the patch added the `MVoices`. `SapiService` registers its voices synchronously inside that call and then `NotifyVoicesChanged()` (`SapiService.cpp:239-248`), so the content process got its first `voiceschanged` (`SpeechSynthesis.cpp:317-324`) from the host's voices alone, and the spoofed ones came with the second.

**Fix.** The `MVoices` block runs before `NS_CreateServicesFromCategory`, in `voice-spoofing.patch`. Regenerated by the #131 procedure: both blob hashes match the patch's `index` line, the unedited baseline regenerates byte-for-byte, and `CAMOU_PATCH=gpatch scripts/patch.py 158.0.1 beta.34` applies the whole stack with exit 0 and no fuzz. `e2e.yml` runs `spoofed-voice-speaks.py` on every leg, unedited.

**Evidence.** See the PR.

**What misled the investigation.** The first reading took the voices after the first event and concluded that spoofed voices never reach the page on Windows. The page does get them, at the second event; the defect is the first. The timelines (`[ms, count]` per event) show it: before, 1 fake voice gave `[[5,0],[5,1]]`; after, `[[5,1],[5,1]]`.

## #331: the launchers named the fonts/ parent when groups.json or the OS's group directories were missing

**Fixed by:** the PR that makes `utils._generate_fontconfig`, `typescript/src/utils.ts` and `goapi/fontconfig.go` raise in that case. **Found by:** the #329 review.

**Symptom.** A bundle with no `groups.json`, or with a `readBy` list whose directories were all absent, launched without error and with `<dir>fonts</dir>` in the runtime conf. fontconfig scans a `<dir>` recursively, so every OS's faces were on the search path, the universe leak of #329 reached through a different door.

**Root cause.** Each launcher ended its scan-directory selection with a last resort: Python `scan_dirs = [fonts_dir]`, TypeScript `scanDirs = [fontsDir]`, goapi `return []string{fontsDir}, nil`. A damaged `groups.json` already raised (#186); an absent one, or one whose directories do not exist, did not.

**Fix.** All three raise, naming the OS and the path, when neither a group directory nor `fonts/<os>/` exists. The legacy `fonts/<os>/` branch stays: upstream's Linux releases up to `152.0.4-beta.29` (2026-08-21) ship `fonts/{linux,macos,windows}` with no `groups.json`, grouped bundles start at `156.0.1-beta.32` (2026-09-28), and `repos.yml` lists upstream as the "Official" repo a user can select, so the layout is still installable. The `bundle-old` golden fixture in TypeScript pins that layout.

**Evidence.** Red then green in each launcher. Python: `test_no_groups_json_and_no_per_os_directory_fails_instead_of_naming_the_parent` and `test_a_groups_json_whose_directories_are_missing_fails_instead_of_naming_the_parent` failed on main (2 failed, 3 passed) and pass after (5 passed). TypeScript: the two `(#331)` cases in `tests/utils.test.ts` failed (2 failed, 22 passed) and pass. Go: `TestFontconfigEnvLegacyBundleLayout` (its last assertion was `expected the fonts/ root`, now expects an error) and `TestFontconfigEnvFailsWhenNoReadByDirectoryExists` failed on main and pass. One fixture relied on the fallback: `test_executable_path_bundle.py` made an empty `fonts/` and asserted the parent was named; it now builds a one-group bundle and asserts the group is named and the parent is not.

**What misled the investigation.** A comment in each launcher said a damaged `groups.json` must not widen the scan, which read as the fallback being closed; it covered the damaged file only.

## #329: on a Linux host, bundle activation added every font group, bypassing the per-OS directory gate

**Fixed by:** the PR that adds `browser/patches/linux-bundled-fonts-toplevel.patch`. **Found by:** the #325 face-log measurement.

**Symptom.** A Linux launch on a Linux host drew files from `fonts/M/` for names its font list admits: `Helvetica` drew `M/27__Helvetica.ttc`, `Arial` drew `M/0__arial.ttf`, `Times` drew `M/69__Times.ttc`, and the generics `serif`, `sans-serif` and `monospace` drew `M/69__Times.ttc`, `M/27__Helvetica.ttc` and `M/910__Courier New.ttf`. `fc-match -s` against the generated `FONTCONFIG_FILE` listed only `L` and `LW` files, with Nimbus Sans first for `Helvetica`.

**Root cause.** `gfxFcPlatformFontList::ActivateBundledFonts()` (`gfxFcPlatformFontList.cpp:3095-3117` at FIREFOX_158_0_1_RELEASE) called `FcConfigAppFontAddDir` on `<GRE>/fonts`, and fontconfig scans that recursively. `browser/settings/camoufox.cfg` keeps `gfx.bundled-fonts.activate` at 1. Every group of every OS therefore sat on the application font list, past the group directories `utils._generate_fontconfig` names, and the allowlist filters by family name, not by origin (CLAUDE.md lesson 1).

**Fix.** Add only the files directly in `fonts/` (Firefox's own `TwemojiMozilla.ttf`) with `FcConfigAppFontAddFile`. Which groups an OS reads stays decided in one place, the launcher's generator. build-tester now sets `FONTCONFIG_FILE` from that generator, and `smoke.yml` calls it instead of substituting the `fonts/` parent into the conf by hand.

**Not tried / failed.** Setting `gfx.bundled-fonts.activate=0` through `custom_fonts_only=True` changed nothing, because the launcher applies that pref at runtime and the font list reads it at startup; it would also drop Firefox's own faces. Reading `groups.json` in C++ was rejected: it would be a second copy of the group choice.

**Evidence.** Face log (`CAMOU-FL face`), same preset font list, Linux host. Red, the build of PR #328 (Tests run 40781286151, probe run 40791200138): `Helvetica` `M/27__Helvetica.ttc`. Green, this change's build (Tests run 40785905651, probe run 40791218227): `Helvetica` `L/openadd-NimbusSans-Regular.otf`, `Times` `L/openadd-NimbusRoman-Regular.otf`, `Courier` `L/openadd-NimbusMonoPS-Regular.otf`, `Arial` `L/z__Arimo[wght].ttf`, `Times New Roman` `L/z__Tinos-Regular.ttf`, `Courier New` `L/z__Cousine-Regular.ttf`. `Twemoji Mozilla` draws `fonts/TwemojiMozilla.ttf` in both builds. Removing `fonts/M`, `fonts/W` and `fonts/MW` from the red build moved every row the same way (probe run 40780901666).

One guard moved: `system-ui-font-spoofing.py`, arm "macos context in a windows launch". Its precondition scored `Helvetica` against the width of `monospace`. In the red build that `monospace` drew `M/35__Menlo.ttc` inside a Windows launch, so the width differed from Arial's by accident of the leak; in the green build it draws `MW/382__arial.ttf`, the same face the `Helvetica` to `Arial` rewrite gives, so the control equalled the value under test. The arm is scored on the `step=system-ui key=arial` line, which both builds write; the width precondition is removed.

**What misled the investigation.** `fc-match -s` against the generated conf looked right and was the wrong universe: it does not see application fonts. The `activate=0` arm read as "the mechanism is something else"; it only showed the pref had not reached startup. Every Linux font measurement since the groups were introduced was taken with the M and W faces on the path (CLAUDE.md lesson 8). The rule is in `ci/tribal-rules.yml`: `fc-activates-only-firefox-own-bundled-fonts`.

## #321: a `windows` identity on a Windows host differed from stock Firefox 158.0.1 on the first legacy-name lookups

**Fixed by:** the PR that makes `browser/patches/font-other-names-sync.patch` leave a Windows claim on a Windows host on the stock path. **Found by:** the #319 review; measured against stock 158.0.1 on windows-2025.

**Symptom.** With `launch_options(os="windows", fonts=[...])` on a Windows host, two legacy names of one base family in the same page (for example `Segoe UI Light` and `Segoe UI Semibold`) read differently from stock Firefox. Width of `HxmW0 .8Qgy` at 72 px, `"<name>", monospace`, first reading, `all` arm (Semibold, Light, Semilight, Calibri Light, Franklin Gothic Medium): stock `[457.92, 435.42, 435.42, 420, 439.42]`, fork.1 `[457.92, 439.75, 449.02, 415.43, 439.42]`. Fork.1 showed the settled face of the later names at once; stock showed its not-yet-resolved fallback until the font loader had run. A page can compare the two.

**Root cause.** The first lookup of each name is identical in stock and Camoufox (single-name arms agree). The difference is the second lookup of a name with the same base. `FontList::FindFamily` has an `#ifdef XP_WIN` branch (`SharedFontList.cpp:1234-1317`) that strips the last word, reads the base family's face names once (`mFaceNamesRead[match]`) and answers an alias hit with the base family. A later lookup of another name with that base finds the base "already read" and returns `nullptr`, so the caller reaches `InitOtherFamilyNames`. Stock defers that read to an idle task (`mayDefer`). #247 had forced a synchronous read there for every masked page, so a Windows claim resolved the second name at once. After #319 only Linux and macOS claims looked up primary names; the #247 `mayDefer = false` still applied to a Windows claim.

**Fix.** One predicate, computed once in `FindAndAddFamiliesLocked` and used at both sites (the primary-names-only lookup and `mayDefer`): the page is masked and not already initialised, and on `XP_WIN` the claim (`GetSpoofedOS(ContextIdFor(provider))`) is Linux or macOS. A Windows claim on a Windows host therefore takes stock Firefox's code path, base-first answer and idle deferral included. Elsewhere every masked page still reads the names at once, as before. See `ci/tribal-rules.yml`, `legacy-family-names-windows-claim-stock-path`.

**Not tried.** Setting `gfx.font_loader.delay` (the cost recorded under #247), and keeping the forced read and emulating the base answer by hand.

**Evidence.** Probe run 40694052562 (job 122836062937, windows-2025, 10.0.26100) with the red build `v158.0.1-beta.34-fork.1` (BuildID `20261027085446`) and the fix build, run 40676976006 (job 122777829509, `windows-x86_64`, headSha `2fe0e61f1bec505b1de546eb15910920031e4908`; the docs commits after it touch none of the paths that decide a rebuild). Stock is Firefox 158.0.1 `win64/en-US` (installer sha256 `3259a2f8508e58cf2e383b6c99bfc64d6ddc86d1407b7c2f86f660af955b5d10`, checked against the https-served `SHA256SUMS`). Launcher: `camoufox` from this branch.

Regression arm (`legacy-family-names-first-measure.py`, `windows_host_parity`, Windows host only): identity `windows`, fonts `Segoe UI Semibold`, `Segoe UI Light` and a never-installed name in one page and pass. The control is the never-installed name; Light's own width (439.75) differs from absent's (468.08), but that is not guaranteed on every host, so the arm asserts Light's first width equals the never-font's and its settled width is its own.

| Reading, monospace | fork.1 (red) | fix build |
|---|---|---|
| Segoe UI Semibold first | 457.92 | 457.92 |
| Segoe UI Light first | 439.75 | 468.08 (= never-font) |
| never-font first | 468.08 | 468.08 |

The guard itself, run at head `ec821a8078671abd4bb4ba406d53624413bedb53` on windows-2025 (probe run 40711684052, job 122898388041; an earlier probe, run 40694052562, ran a copy of the guard without this arm, so its numbers below are from `e2e/probes/t02_resolve321.py`, not the guard). Host arm, monospace, `host first` / `host settled`:

| Check | fork.1 (exit 1) | fix build (exit 0, `PASS`) |
|---|---|---|
| first lookup of the base family's second legacy name reads as the never-font | `[FAIL]` 439.75 (expected 468.08) | `[ok  ]` 468.08 |
| first lookup of the base family's first legacy name answers | `[ok  ]` | `[ok  ]` |
| second legacy name settled on a width other than the never-font's | `[ok  ]` | `[ok  ]` |
| second legacy name settled on its own face (same width under both generics) | `[ok  ]` 439.75 | `[ok  ]` 439.75 |
| DejaVu arm: first width was not the settled width | `[FAIL]` `['DejaVu Sans Condensed']` | `[ok  ]` `[]` |

Host first, fork.1: Semibold 457.92, Light 439.75, never-font 468.08; fix: 457.92, 468.08, 468.08. Settled on both: 473.82, 439.75, 468.08. The two generics' fallbacks are not a usable control: the settled never-font reads 468.08 under both, so a check that they differ failed on both builds (run 40709865242) and was replaced by the settled Light-against-never-font check above.

`t02_resolve321.py`, 5 launches each, identical: fork.1 `Light=439.75 never=468.08`, fix `Light=468.08 never=468.08`. Time for Light to resolve after the first reading: 0.5 to 0.7 s on the fix build, with one 5.6 s outlier on fork.1 (run 0); the margin between "first" and "resolved" is small, but the first reading is one synchronous call and the assertion is on that call.

Name-order parity, `all` arm, monospace row, widths in px (the three lists are the five names in the order above):

| | first | at 15 s |
|---|---|---|
| stock 158.0.1 | 457.92, 435.42, 435.42, 420, 439.42 | 473.82, 439.75, 449.02, 415.43, 439.42 |
| fix build | 457.92, 435.42, 435.42, 420, 439.42 | 473.82, 439.75, 449.02, 415.43, 439.42 |
| fork.1 | 457.92, 439.75, 449.02, 415.43, 439.42 | 473.82, 439.75, 449.02, 415.43, 439.42 |

The sans-serif row differs between stock and the fix build by one constant: unresolved names read the generic fallback, 468.08 in stock and 457.92 under the Windows identity, for every name alike. The same holds in all single-name arms and in `Light` then `Calibri Light` in either order (stock `[457.92, 420]` and `[420, 457.92]`, fix the same). So the rows match name by name; the generic's own width is not the same object in the two browsers and is not claimed equal.

#319 proofs on the fix build, `DejaVu Sans Condensed` first reading, 3 launches each: `os=linux` 468.17, `os=macos` 468.17 (fork.1 520.45); the `windows` row unchanged (Semibold absent first, 473.82 settled).

**Not explained.** Stock `only:Calibri Light` returned no reading in run 40674899610 (no POST within 60 s). In run 40694052562 it returned in 3 of 3 repeats (first `[420, 468.08]`, settled 415.43), but `only:Segoe UI Semibold` returned nothing (`proc.poll=1`: the stock process had exited). Two different stock arms failed to report once each; I did not establish why, and the camoufox arms never failed to report. `MOZ_LOG=fontinit:5` printed no `OtherFamilyNames` lines for any Camoufox arm, so the idle task's timing is read from widths, not from the log.

**What misled the investigation.**
- The issue's "=absent" and "=base" verdicts used the identity's generic fallback as the reference. On this font set the generic can equal `Segoe UI`'s width, so a resolved name and an unresolved one could read the same. Raw widths, and the invariant "a resolved name has the same width under monospace and sans-serif", were the control (lesson 4). The comparator in the probe is itself confounded by the state change between its monospace and sans passes, and was not used for conclusions.
- #247's and #319's guards ran a non-Windows identity on the Windows leg, so the Windows-claim path on a Windows host had no arm at all.

## #319: on a Windows host, a `linux` or `macos` identity measured `DejaVu Sans Condensed` as `DejaVu Sans` on the first lookup

**Fixed by:** the PR that makes `browser/patches/font-other-names-sync.patch` look up primary names only for a Linux or macOS claim. **Found by:** the first assertion of `legacy-family-names-first-measure.py` failing on the Windows leg (run 40643268942).

**Symptom.** On windows-2025 with `v158.0.1-beta.34-fork.1`, `launch_options(os="linux" or "macos", fonts=[the three legacy DejaVu names, ...])` measured `"DejaVu Sans Condensed", monospace` at 520.45 px on the first lookup of a fresh browser, and 468.17 px after 12 s. 520.45 is `DejaVu Sans`'s width; the fallback is 475.2. Identical in all 6 launches (3 per OS).

**Root cause.** #247 made the first lookup read the other family names at once (`mayDefer` false). On Windows that code is never reached for a legacy name: `SharedFontList()->FindFamily(key)` in `gfxPlatformFontList::FindAndAddFamiliesLocked` has an `#ifdef XP_WIN` branch (`SharedFontList.h:146`, `aPrimaryNameOnly` false) that answers a legacy (GDI name ID 1) name with its base family's regular face until the loader has filled `AliasFamilies`. `DejaVu Sans Condensed` is answered as `DejaVu Sans`, so `family` is non-null and the `InitOtherFamilyNames` block below it is skipped.

**Fix.** Under `#ifdef XP_WIN`, the lookup passes `aPrimaryNameOnly = true` when the page is masked (`CamouGenericTableApplies`) and the claimed OS is Linux or macOS (`NavigatorManager::GetSpoofedOS(ContextIdFor(provider))`: the context's platform, else the launch's). A primary-names-only miss falls into the existing #247 block, which reads the names and finds the family. A Windows claim keeps the stock branch, because real Windows Firefox is base-family-first. The gate is Windows-only because that is where the bug and the branch it bypasses are: primary-names-only also skips the alias table (`SharedFontList.cpp:1221-1225`), which on a macOS host holds single-face aliases such as Osaka-Mono published at startup (`gfxMacPlatformFontList::InitAliasesForSingleFaceList`), and a masked macOS or Linux claim there would have lost them and paid the synchronous load. Linux hosts set `mOtherFamilyNamesInitialized` at init. The hunk adds the `mozilla/dom/NavigatorManager.h` include, and `system-ui-font-spoofing.patch` no longer adds it; see the patch-order trap below. `patch-dependencies.md` records the new dependencies.

**Not tried.** Forcing `gfx.font_loader.delay=0` (the cost already recorded under #247), and calling the loader synchronously on a Windows host only.

**Evidence.** Build 40661180714 (`windows-x86_64`, branch `fix/319-dejavu-first-lookup`, headSha `92d555c082ee8ae8ed8fdb137f005d85589df58c`, BuildID `20261028091235`) against `v158.0.1-beta.34-fork.1` (BuildID `20261027085446`) as the red; both on windows-2025 (10.0.26100), launcher `camoufox` from this branch, probe run 40666976745, job 122744151446. Width of `HxmW0 .8Qgy` at 72 px, `"DejaVu Sans Condensed", monospace`, first reading, 3 launches per cell, all identical:

| Arm | fork.1 (red) | fix build |
|---|---|---|
| `os=linux` launch | 520.45 | 468.17 |
| `os=macos` launch | 520.45 | 468.17 |
| `os=windows` launch, Segoe UI Semibold first / settled | absent / 473.82 | absent / 473.82 (the whole row unchanged) |
| Linux launch, `windows` context | 520.45 | 520.45 (stock base-first, as intended) |
| Linux launch, `macos` context | 520.45 | 468.17 |

The regression test is the guard itself. `legacy-family-names-first-measure.py` now launches a `linux` identity on a Windows host (a `windows` one uses the host fonts, which hold no DejaVu), and `windows` elsewhere. On the same job: fork.1 `[FAIL] legacy names whose first width was not their settled width: ['DejaVu Sans Condensed'] (expected [])`, exit 1; fix build `PASS`, exit 0.

Cost of the fix, `other_names_stall.py --os linux --runs 6` on the same two binaries, first call in ms per run: fork.1 6327, 6341, 6317, 6333, 7555, 9466; fix 7288, 6474, 6336, 6370, 6331, 6310. Second calls were 2 to 4 ms on fork.1 and 0 to 1 ms on the fix. The first call takes about 6.3 s on both builds, so that time is not the synchronous load, and the fix adds none measurable over it. What the 6.3 s is was not established.

**What misled the investigation.**
- #247's guard was green on Windows only because a `windows` identity there uses the host's fonts, not the bundle. The one arm that would hit the Windows branch (a non-host identity) was not on the Windows leg's path.
- A filtered dry-run hid a failure. The first fix build (40647125718) failed on `system-ui-font-spoofing.patch` with `Reversed (or previously applied) patch detected! 9 out of 9 hunks ignored` and a `.rej`: both patches added the same include, so GNU patch took the later patch's first hunk as already applied and skipped the whole file. The dry-run output had been piped through a filter that dropped that line. Read the full dry-run for `Reversed`, `FAILED`, `fuzz`, `.rej` and the exit code.

**Known limit.** `mOtherFamilyNamesInitialized` is process-wide. Once a Linux or macOS context has forced the load, every later lookup in that process, a `windows` context included, finds the real face and not the base-first one. That is a limit of mixed-OS browsers (see `docs/fonts-gating.md`), and it is not engineered around. Open parity gap: #322, a `windows` identity on a non-Windows host answers a legacy face at once (measured since; see `docs/fonts-gating.md`). #321, a `windows` identity on Windows differing from stock, is the entry above. Windows 10 was not tested.

## #307: getter-cost-parity failed once on `history.length`, a getter Camoufox does not spoof

**Fixed by:** the PR that removes `history.length` from the guard's `WINDOW` list and prints the host CPU on a failure. **Found by:** run 40441871195, job 122011451961, on the 158.0.1 sync.

**Symptom.** `getter-cost-parity.py` failed on `history.length`: 83 ns in Camoufox against 32 ns in stock, in both Camoufox arms. A re-run of that job (122015141243) on the same commit and browser input key passed, and the guard has passed since.

**Root cause.** `history.length` is not a spoofed getter. `window.history.length` has been `removed` in `browser/settings/properties.json` since 156.0.1-beta.32, no patch, hook or pref sits on its path, and in Firefox 158.0.1 `History.length` is `nsHistory::GetLength` (`dom/base/nsHistory.cpp:61`), then `ChildSHistory::Count` (`docshell/shistory/ChildSHistory.cpp:74`: `mLength` plus the pending deltas), with no pref or docShell-flag branch. The guard's `WINDOW` list ("spoofed getters") still carried it, so the guard measured the build-wide cost of Camoufox's binary against stock's (1.2-1.4x on getters the fork never touches, `history.length` at the top of that band, 1.4-1.75x across the CPUs sampled) against a 2x line. Four arms on one runner (AMD EPYC 7763, 8 launches each) showed the session-history prefs are not involved: stock with Camoufox's prefs read like stock (31.7 ns each), Camoufox with stock's prefs read like Camoufox (46.4 against 48.8 ns).

**Fix.** `"history.length"` is deleted from `WINDOW`; no other entry and no threshold changes. This removes an entry that was out of the guard's scope, it does not loosen a bound. The guard also prints one `host CPU:` line on a failure, read from `/proc/cpuinfo` and omitted where that file does not exist; it never affects pass/fail. Alternatives not taken: listing `history.length` as a control (controls fail at the same 2x and 30 ns, so the red would only be renamed, and a 1.2-1.5x band next to a 2x line makes a flaky sanity check), and diffing the build flags (the band is uniform across getters, so ratios to a same-browser control do not move).

**Not explained.** The 83 ns reading itself. Its stock figure (32 ns) matches the EPYC 7763's 31.7, but Camoufox read 83 ns there against 49 ns in all 8 launches on that CPU, with the run's own controls normal. A per-host ratio does not cover that, nothing found can force the state, and it has not recurred, so removing the entry stops the guard from measuring it rather than explaining it.

**Evidence.** No red: deleting a list entry has no meaningful red. Green is the guard passing in the PR's CI.

**What misled the investigation.** The list's name. `WINDOW` is "spoofed getters", so a slow read looked like a fork cost, and the first guess was a session-history pref (`max_total_viewers`, `fission.bfcacheInParent`). The code read and the four-arm split ruled that out. Upstream's copy of this guard carries the same stale entry, so the next sync must keep the deletion.

## #305: test_observer_records could not see a surface missing from harness.SURFACE_NAMES

**Fixed by:** the PR that parses the surface ids from `AccessObserver.hpp`. **Found by:** the red proof for #303: deleting `7: "audio"` from the dict left `ci.run_observer` at 4 passed.

**Symptom.** A surface the observer records but the harness does not list is never checked, and the run stays green.

**Root cause.** `test_observer_records.py` set `EXPECTED = set(harness.SURFACE_NAMES.values())`, and `SURFACE_NAMES` was a hand copy of `enum class SurfaceId` in `browser/additions/camoucfg/AccessObserver.hpp`. The expected set was derived from the thing that had to be checked. The harness comment said to extend the copy by hand.

**Fix.** `harness.parse_surface_names()` reads the enum (`Name = N`, lowercased) and raises on a member without an explicit value or a missing enum, so a shape it cannot read fails loudly. The hand copy and its comment are deleted. The test also asserts that every surface `probe_all_surfaces.html` pokes is in the parsed set, because a parse that silently loses a member would otherwise shrink the expected set and pass. Alternative not taken: exporting the ids from C++ to JS, which would need a browser change for a test-only need.

**Evidence** (fork.4, BuildID 20261025104645, `ci.run_observer`):
- Red (a): `Battery = 8` added to the enum, probe page unchanged: `AssertionError: surfaces NOT recorded: ['battery']`.
- Red (b): `Audio` dropped from the parse, with only the parse change in place it stayed green (`PASS: all 6 surfaces recorded`); with the probe cross-check: `AssertionError: probe page pokes surfaces missing from the SurfaceId enum parse: ['audio']`.
- Green: both reverted, `PASS: all 7 surfaces recorded`, `4 passed, 0 failed`.

**What misled the investigation.** Red (b) first stayed green: the cross-check against the probe page was added because of it.

## #303: CI never ran the tracking observer's tests

**Fixed by:** the PR that adds `ci.run_observer` and the `observer` job. **Found by:** two earlier observer regressions (#291 and the Firefox 156 regression) that no check saw.

**Symptom.** `browser/tests/build-tester/observer/test_*.py` passed on one Mac and nowhere else. A change that broke the observer left every CI check green, and the entries for #291 and for the Firefox 156 regression both record that nothing in CI runs the observer harness.

**Root cause.** The four tests are scripts (`main()` runs at import), so pytest does not collect them, and no workflow or `ci/` runner invoked them. `harness.py` also defaulted to `BIN_DEFAULT`, a scratch path on one Mac: run anywhere else without `CFX_BIN` it tested whatever stale build sat there, or nothing.

**Fix.** `ci/run_observer.py` runs each `test_*.py` as its own process with `CFX_BIN` set and takes the exit code as the verdict. A missing browser or a missing `marionette_driver` fails the gate instead of skipping. `tests.yml` gets an `observer` job under `xvfb-run -a`, listed in `summary`, `All tests passed`, `required=` and `ci/summarize.py`. `marionette_driver` was already pinned by `browser/tests/build-tester/requirements.txt`, which the job installs, so no dependency is added. On Linux the first CI run failed `test_observer_records.py` with `webgl: TypeError: can't access property "getParameter", g is null`: the harness hardcoded `headless=True`, and headless Firefox on Linux has no GL context (the same reason build-tester runs headful, #195). The harness now launches headful when `$DISPLAY` is set, as under `xvfb-run`; macOS, with no `DISPLAY`, stays headless. `BIN_DEFAULT` is deleted: `default_binary()` now exits with an error when `CFX_BIN` is unset.

**Evidence.**
- Red: with `harness.py` changed so it never sets `CAMOU_OBSERVE`, `python3 -m ci.run_observer` on fork.4 (BuildID 20261025104645): `0 passed, 4 failed`, e.g. `AssertionError: surfaces NOT recorded: ['audio', 'canvas', ...]`. The change was reverted.
- Green: the same command unchanged: `4 passed, 0 failed`.
- Not a valid red: deleting `7: "audio"` from `SURFACE_NAMES` stays green, because `test_observer_records.py` derives its expected set from that dict. The harness comment already says so; the dict is a hand copy of the C++ enum.

**What misled the investigation.** The harness comment suggests a dropped surface is caught; it is not.

## #295: goapi's browser tests skipped in CI, so a skip passed as green

**Fixed by:** the PR that adds the `goapi` job to `tests.yml`. **Found by:** the review of #289, whose `TestEvaluateMainWorld` was green in CI without ever launching a browser.

**Symptom.** 21 goapi test files started with `if os.Getenv("CAMOUFOX_BIN") == "" { t.Skip(...) }`, and `goapi.yml` runs `go test ./...` with no browser, so every browser-driven goapi test skipped and the job reported success.

**Root cause.** AGENTS.md says a missing prerequisite fails in CI. The TypeScript and Python suites follow it (`typescript/tests/prereq.ts`, `e2e/util.py`: fail when `CI` is set unless the job lists the name in `CAMOUFOX_TEST_ALLOW_MISSING`); goapi had its own inline skip, repeated in every file, and nothing in `tests.yml` ran it against the browser the run built.

**Fix.** `goapi/browser_test.go` has one helper, `browserBinary(t)`, that follows that convention with the name `browser`; the inline skips are gone. `goapi.yml` keeps its browserless run and allows the gap by name. A new `goapi` job in `tests.yml` runs `ci.run_goapi` under `xvfb-run` with the built browser, feeds the `goapi_browser` gate to `summary`, and is in the `All tests passed` needs.

**Evidence.**
- Red, on origin/main with `CI=true` and no binary: `--- SKIP: TestEvaluateMainWorld`, `--- SKIP: TestFillForm`, `--- SKIP: TestKeyboardPressEnter`, `ok`.
- Green: the same run on the fix reports `--- FAIL` with `test prerequisite missing in CI: browser`; with `CAMOUFOX_TEST_ALLOW_MISSING=browser`, or without `CI`, it skips.

**What misled the investigation.** The unit tests in the same package passed, so the job looked meaningful.

## #298: goapi `Keyboard.Press("Enter")` sent a composition keydown and did not submit forms

**Fixed by:** the PR that ports Playwright's US keyboard layout into goapi. **Found by:** a login form that never submitted after `Press("Enter")`.

**Symptom.** `Press(ctx, "Enter")` returned nil, the page saw `keydown:Process:Enter:229` and no `keypress`, `keyup:Enter` arrived twice, and the form did not submit.

**Root cause.** `namedKeys["Enter"]` in `goapi/keyboard.go` sent `text: "\r"`. In `PageAgent.js` `_dispatchKeyEvent` a keydown whose `text` differs from `key` goes through `tip.commitCompositionWith`, which dispatches the IME-style `Process`/229 keydown. Playwright's own client clears it: `ffInput.js` `RawKeyboardImpl.keydown` (playwright-core 1.58.0, lines 62-64) does `if (text === "\r") text = ""`, and 1.62.0 does the same in `lib/coreBundle.js`. The agent is right; the client was wrong, so Juggler is unchanged.

**Fix.** `Down` clears `"\r"` the same way. The key table is now a port of `usKeyboardLayout.ts` (see #297).

**Evidence.**
- Red, on origin/main with the installed fork.3 (BuildID 20261024021008): `TestKeyboardPressEnter` got `keydown:Process:Enter:229 keyup:Enter:Enter:13 keyup:Enter:Enter:13` and `submitted = undefined`.
- Green: `keydown:Enter:Enter:13 keypress:Enter:Enter:13 keyup:Enter:Enter:13`, `submitted = 1`. Playwright 1.58 `page.keyboard.press("Enter")` on the same binary logs the same three events and submits once.
- `goapi.yml` runs no browser (#295), so these tests skip in CI; the local run is the evidence.

**What misled the investigation.** The `keyup` that arrived twice looked like a second bug; it is the composition path's own keyup plus the explicit one.

## #297: goapi `Keyboard.Press` failed on punctuation, so `Type(..., WithDelay)` dropped the rest of the text

**Fixed by:** the PR that ports Playwright's US keyboard layout into goapi. **Found by:** a password ending in `{}` that was typed without them.

**Symptom.** `Type("a{b}c", WithDelay(d))` wrote `a` and returned `key Down "{": ... NS_ERROR_ILLEGAL_VALUE [nsITextInputProcessor.keydown]`. Every character after the first non-alphanumeric one was lost.

**Root cause.** `resolveKey` knew letters, digits and space. Any other rune got `code: codeForRune(r)` = `"Unidentified"` and `keyCode: charKeyCode[r]` = 0, and `nsITextInputProcessor.keydown` rejects that. `Down` also paired the shifted text with the unshifted key's code.

**Fix.** `goapi/keyboard_layout.go` is the table from playwright-core `usKeyboardLayout.ts`, with `buildLayoutClosure`'s lookup rules (code, key value, shifted value, aliases). `Down`/`Up` send its code, keyCode and location. `Type` follows `input.ts` `Keyboard.type`: a character in the layout is pressed, anything else (CJK, emoji) goes through `Page.insertText`. `charKeyCode`, `codeForRune`, `shiftChar` and the per-key `namedKeys` are gone. An unknown key is now an error instead of a made-up code.

**Evidence.**
- Red, on origin/main with fork.3: `TestKeyboardTypeWithDelayPunctuation`, `TestKeyboardPressBrace` and `TestKeyboardTypeLogMatchesPlaywright` failed with the `NS_ERROR_ILLEGAL_VALUE` above.
- Green: the same tests pass. `Press("{")` logs `keydown:Shift:ShiftLeft:16 keydown:{:BracketLeft:219 keypress:{:BracketLeft:123 keyup:{:BracketLeft:219 keyup:Shift:ShiftLeft:16`, identical to Playwright 1.58 on the same binary, and so does `Type("a{b}c")` event for event.

**What misled the investigation.** The issue suggested adding the unshifted code to the old map. Playwright's layout already holds all of it, and the agent adds Shift itself.

## #291: the armed observer logged "Property 'handleEvent' is not callable" once per window

**Fixed by:** the PR that adds `handleEvent()` to `TrackingObserverChild`. **Found by:** `CAMOU_OBSERVE=1` on the installed fork.3 app, which printed it 14 times in one session.

**Symptom.** `JavaScript error: , line 0: TypeError: Property 'handleEvent' is not callable.` on the browser console, once per window, whenever the observer is armed.

**Root cause.** `TrackingObserver.sys.mjs` registers the child actor with `events: { DOMWindowCreated: {} }`. For each such event `JSWindowActorProtocol::HandleEvent` creates the actor with `GetActor` when none exists (`dom/ipc/jsactor/JSWindowActorProtocol.cpp:174-193`, `createActor` defaults to true), then builds an `EventListener` on the actor object and calls it (`:200-204`). `TrackingObserverChild` had `actorCreated()` but no `handleEvent`, so the call threw.

**Fix.** `TrackingObserverChild` gets an empty `handleEvent()`. The event stays: it is what creates the actor in every window, so the drain timer in `arm()` runs without anything calling `getActor`. Dropping the event would have stopped the actor from existing.

**Evidence.**
- Red: `browser/tests/build-tester/observer/test_observer_console.py` on the installed fork.3 (BuildID 20261024021008), armed: `armed: the console logged 15 handleEvent error(s)`.
- Green: the same test on a copy of that app with only `TrackingObserverChild.sys.mjs` replaced in `omni.ja`: `armed: actor = registered | handleEvent console messages: []`, and the disarmed run (`CAMOU_OBSERVE` unset) reports `No such JSWindowActor 'TrackingObserver'`. `test_observer_records.py` on the same copy: `PASS: all 7 surfaces recorded` and `PASS: getImageData and readPixels recorded on a covered launch`.
- Nothing in CI runs the observer harness, so the PR's Tests run does not exercise this.

**What misled the investigation.** Nothing; the Firefox source names the call.
## #288: goapi could not evaluate in the main world, and `mw:` was silently ignored

**Fixed by:** the PR that adds `WithMainWorldEval` to goapi. **Found by:** running a React-fiber selector through goapi on a live React page.

**Symptom.** On a page whose scripts define `window.require` and whose React tree sets `__reactFiber$*` on DOM nodes, `p.Evaluate(ctx, "typeof window.require")` returned `"undefined"` and no element had a fiber key. The same expressions prefixed with `mw:`, with `allowMainWorld` set through `WithConfig`, returned the same values and no error.

**Root cause.** Juggler serves `mw:` only in `Runtime.callFunction`, and only in Playwright's call shape: a declaration naming `utilityScript.evaluate`, called with `[utilityScript, isFunction, returnByValue, expression, argCount]` (`isMainWorldRequest`, `browser/additions/juggler/content/Runtime.js:67`). `Page.Evaluate` sent `Runtime.evaluate`, where `mw:` is a JavaScript label, so `mw: <expr>` ran `<expr>` in the isolated world. Its doc comment said "main world", which it never was.

**Fix.** `WithMainWorldEval(true)` sets `allowMainWorld`. `Page.Evaluate` sends an `mw:` expression as `Runtime.callFunction` in Playwright's shape, through the same context wait and retry as before, and `decodeSerialized` turns the Playwright-serialized result into the plain values `Evaluate` returns otherwise. Playwright's serializer writes every object or array it reaches a second time as `{"ref": id}` (`serializeAsCallArgument`), not only cycles, so `decodeSerialized` resolves a ref to the value already decoded, as `parseEvaluationResultValue` does, and returns an error for a ref to an object still being decoded: a self-referencing Go map would overflow the stack in `fmt` (observed on Go 1.27.3), while `encoding/json` and `reflect.DeepEqual` handle one. Isolation stays the default (`ci/tribal-rules.yml`, `evaluate-is-isolated-by-default`).

**Evidence.**
- Red: before the change, on the page above, `mw:typeof window.require` returned `"undefined"` and `mw:` counted 0 elements with a `__reactFiber$` key; `window.wrappedJSObject` counted 232, so the expandos were there.
- Green: with `WithMainWorldEval(true)`, `mw:typeof window.require` returns `"function"` and the direct count is 232.
- `TestEvaluateMainWorld` (`CAMOUFOX_BIN`-gated) checks the disabled error, isolated vs main-world `window.secret`, an object round-trip and a thrown expression; `TestDecodeSerialized` covers every serialized tag the decoder maps.

**What misled the investigation.** `mw:` returned plausible values and no error, which read as "main world reached, the page has no such global". `typeof window.wrappedJSObject` being `"object"` is the tell that an evaluation is behind Xray wrappers.

## #283: e2e.yml legs with no browser passed green having tested nothing

**Fixed by:** the PR that adds the `targets` job to `.github/workflows/e2e.yml`. **Found by:** e2e runs 39970634587 and 39992077720, each with two green legs that ran no test.

**Symptom.** `gh workflow run e2e.yml -f run_id=<a one-platform build>` ended `success` with three green legs, two of which only printed `::notice::run <id> has no CamoufoxBuilds-<target>; nothing to test on this leg`.

**Root cause.** A fixed three-entry matrix started every leg (checkout, Python, Go, apt, pip, `playwright install firefox`), and only the "Which browser" step found there was no artifact. It then wrote `E2E_SKIP=1` and exited 0, and the Run and Probe steps were skipped by `if: env.E2E_SKIP != '1'`. That is the skip-as-green AGENTS.md forbids: "A missing prerequisite fails in CI; it never passes as a skip."

**Fix.** A first job, `targets`, lists the build run's non-expired artifacts (`gh api repos/<repo>/actions/runs/<id>/artifacts`) or the release's assets and keeps the targets whose `CamoufoxBuilds-<target>` or `-<asset>.zip` it holds. The e2e job takes that list as its matrix, so a leg with nothing to test never starts. An input that holds none fails in `targets` with `::error::run <id> holds no browser for ...`. `E2E_SKIP` and its two `if:` conditions are gone, and the target table lives only in `targets`. `ci/tests/test_e2e_workflow.py` runs the job's own resolver on synthetic name lists.

**Evidence.**
- Red: on `main` the five resolver tests fail because there is no `targets` job, and `test_the_skip_mechanism_is_gone` fails on `E2E_SKIP` (6 failed).
- Green: 6 passed.
- Live runs are in the PR.

**What misled the investigation.** The runs were green. A run's conclusion says nothing about which legs ran a test; read the legs' logs.
## #282: the cross-process font and voice guard could not run on macOS

**Fixed by:** the PR that gives `context-lists-across-processes.py` `*.localhost` sites. **Found by:** running the guard on a Mac while checking the upstream sync (#278).

**Symptom.** `python3 -m ci.run_patch_guards --only context-lists-across-processes` on macOS died with `Page.goto: Timeout 30000ms exceeded ... navigating to "http://127.0.0.2:<port>/"`.

**Root cause.** `HOSTS = [f"127.0.0.{n}" for n in range(1, 9)]` used eight loopback addresses as eight sites. Linux routes all of `127.0.0.0/8` to `lo`; macOS configures only `127.0.0.1` on `lo0` (`ifconfig lo0 | grep inet`), so addresses 2-8 are unreachable.

**Fix.** `HOSTS = [f"site{n}.localhost" for n in range(1, 9)]`. The server is unchanged: Firefox answers `localhost` and every name ending in `.localhost` as loopback without asking the OS resolver (`IsLoopbackHostname`, `netwerk/dns/DNS.cpp:231-244`, called from `nsHostResolver.cpp:539`, both at `FIREFOX_158_0_RELEASE`), so one list works on every OS and needs no resolver configuration on a runner.

**Evidence.**
- Red: the unchanged guard on macOS (fork.2, BuildID 20261022041804) failed at 127.0.0.2 as above.
- Green: the same command passed (`1/1 guards passed`).
- Control: the guard with its `setFontList`/`setSpeechVoices` init script removed fails on the first page (`FAIL fonts: the context list did not apply on site1.localhost (319 of the launch-level 319)`).
- The parent's `ProcessIsolation` log (`MOZ_LOG=ProcessIsolation:5`) reads the same for the names and for one repeated `127.0.0.1`: every navigation logs `Not isolating '<origin>^userContextId=6' as isolation is disabled` and stays in remote type `web=^userContextId=6`. Pages spread across the context's content-process pool in both cases; a name is no more and no less a process of its own than an address was.

**What misled the investigation.** Counting content processes with `ps` after the pages loaded read 9 for eight `*.localhost` names and 9 for one address loaded eight times: the pool is already full, so the count cannot tell the lists apart.

## #279: the Python tests could reach the developer's real camoufox cache

**Fixed by:** the PR that moves the environment redirect to the top of `python/tests/conftest.py`. **Found by:** reading `conftest.py` after the TypeScript suite wiped a real cache (#267, fixed by #269).

**Symptom.** None yet in Python. The TypeScript suite had deleted `~/Library/Caches/camoufox`; the Python suite had the same exposure.

**Root cause.** `no_browser_fetch` redirected only `addons.ADDONS_DIR`. `pkgman.py:64` (`INSTALL_DIR = Path(user_cache_dir("camoufox"))`) and `geolocation.py:31` (`GEOIP_DIR`) are computed when `camoufox` is first imported, and `multiversion.py:21-24` derives four more from `INSTALL_DIR`. `conftest.py` imports `camoufox` at module top, so a fixture that sets `HOME` runs after the constants are fixed. `multiversion.py:29-31` and `__main__.py:852` call `shutil.rmtree(INSTALL_DIR)`, so one test that reached them would delete the real cache.

**Fix.** `conftest.py` creates a temp root and points `HOME`, `USERPROFILE`, `LOCALAPPDATA` and `XDG_CACHE_HOME` at it before importing `camoufox`, so every import-time constant and every call-time `user_cache_dir()` lands inside it. `pytest_sessionstart` scans the package's module-level paths and aborts the run before any test if one with a `camoufox` component is outside the root, so a new constant is covered without being listed. An autouse fixture empties the root after each test. Alternative rejected: monkeypatching each constant per test, which needs the copies in `addons`, `multiversion`, `utils` and `__main__` kept in step by hand.

**Evidence.**
- Red: `tests/test_cache_isolation.py` against the unchanged conftest, with `HOME` at a scratch directory: 12 failed, 1 passed.
- Green: 16 passed. Pointing the guard at the wrong root makes the session abort with `cache paths outside the test root` before any test runs.
- `python3 -m ci.run_pythonlib` with the real `HOME`: 708 passed, 0 failed; the real cache held 0 files before and after.

**What misled the investigation.** Nothing; the exposure was read from the code, not reproduced.

## #275: the runtime-library install hung for the job's whole hour and printed nothing

**Fixed by:** the PR that adds `ci/apt_install.py` and uses it for every runtime-library install in the workflows. **Found by:** Tests run 39801913772, attempt 1, job "Patch guards: spoofing".

**Symptom.** The step "Install browser runtime libraries" of `.github/actions/prepare-browser/action.yml` printed its header at 15:12:11 and nothing after it until the job was cancelled at its 1 h limit (3609 s). The re-run of the same commit passed.

**Root cause.** Not established. The step ran `sudo apt-get update -qq` and then `sudo apt-get install -y ...` with no bound on either. In a healthy run `install` prints "Reading package lists..." immediately, so the stall was before `install` produced output, most likely in `update`, whose `-qq` hid its progress. The log cannot confirm that. It happened once in 900 runs of the step, so it is an environmental stall that cannot be reproduced on demand, and this fix makes it fail fast and say where; it does not remove it.

**Fix.** `ci/apt_install.py PACKAGE...` runs `apt-get update` and then `apt-get install -y --no-install-recommends`, each bounded by 600 s, and exits 124 with `::error::apt-get <command> did not finish in 600s` when one runs out of time. `-qq` is gone, so a repeat shows its stage. There is no retry: a retry would turn the stall into a slow pass. The four runtime-library installs that run on a pull request use it (`prepare-browser`, the TypeScript job's Xvfb install, the zstd install of the overlay step, and `e2e.yml`).

The limit comes from the step's own duration over 900 runs (60 Tests runs, every job using `prepare-browser`): median 9.6 s, p95 28.9 s, p99 103.5 s, slowest success 164.6 s. 600 s is 3.6 times the slowest success and 1/6 of the hour the job gave the stall. Composite action steps have no `timeout-minutes` (the metadata syntax reference lists `id`, `if`, `name`, `run`, `shell`, `uses`, `with`, `env`, `continue-on-error` and `working-directory`), so the bound is in the script.

**Evidence.**
- Red: the tests in `ci/tests/test_apt_install.py` failed before the script existed (5 failed), and `test_no_workflow_hides_the_progress_of_apt_get_update` named the `-qq` copies.
- Green: 5 passed, and `python3 -m pytest ci/tests -q`, 262 passed. A stalled `apt-get update` (a stand-in that sleeps) with `APT_TIMEOUT=2` printed `::error::apt-get update did not finish in 2s` and exited 124 without running `install`.
- The Tests run on the PR shows the new step output.

**What misled the investigation.** The slowest `prepare-browser` action in those runs, 651 s (run 39610918463), looked like an apt time. Its apt step took 9.7 s; the rest was `actions/download-artifact`. The 1 h cancel showed no output at all, which read as a hang in the step's last command, and attempt 2 passed with no change, which read as a flaky test, though no test had started.

## #273: the tests gate printed FAIL beside a tier it had allowed to be skipped

**Fixed by:** the PR that derives each tier's mark in the `gate` job of `.github/workflows/tests.yml` from the same decision that fills `problems`. **Found by:** the gate logs of runs 39793265227 and 39801913772.

**Symptom.** On every fork pull request the gate printed `FAIL  fetch-browser  skipped`, `FAIL  install  skipped` and `FAIL  sundial  skipped`, and then `every tier passed; this pull request is mergeable.`

**Root cause.** The loop that fills `problems` excuses a skipped tier through `may_skip`. The table printed after it chose its own mark with `mark = "ok  " if result == "success" else "FAIL"`, which ignores `may_skip`, so the two disagreed about the same tier.

**Fix.** The loop records one mark per tier (`ok`, `skip` or `FAIL`) and appends to `problems` only where it records `FAIL`. The table prints those marks. No second condition remains.

**Evidence.**
- Red: `ci/tests/test_fork_workflow.py::test_the_gate_marks_an_excused_skip_as_a_skip_not_a_failure` runs the gate's own script (extracted from the workflow with `_job_block`) with a synthetic `needs` and failed with `assert {'FAIL'} == {'skip'}`.
- Green: the same file, 13 passed, and `python3 -m pytest ci/tests -q`, 261 passed. The other three new tests (a skip nothing excuses, a failed tier, a `fetch-browser` skip on a run that built the browser) pass before and after: they pin the behaviour that must not change.

**What misled the investigation.** The exit code and the final line were right, so the gate looked correct. Only the table was wrong, and no test ran the script: the existing tests string-match the YAML.

## #271: "every bundled preset launches with its own GPU" followed the core count of the machine running it

**Fixed by:** the PR that pins the host core count to each preset's own in `python/tests/test_identity_salt.py::TestPinnedIdentityIsStable::test_every_bundled_preset_launches` and in the TypeScript test of the same name in `typescript/tests/launch.test.ts`. **Found by:** running `launch.test.ts` on an Apple M1 Mac with 10 logical CPUs.

**Symptom.** `macos 1: expected 'Apple M1, or similar' to be 'Intel(R) HD Graphics 400, or similar'`. The Python twin fails the same way (`AssertionError: ('macos', 1)`). Both pass on the CI runners.

**Root cause.** The launch replaces the preset's `navigator.hardwareConcurrency` with the host's, snapped into `plausibleCoreCounts` (`fix_hardware_concurrency`, `python/src/camoufox/fingerprints.py`). `coherence.drop_incoherent_source_values` then rejects a pre-Apple-Silicon Mac integrated GPU beside a count outside `intelMacIgpCores` (`[2, 4, 6, 8, 12, 16]`), and the GPU is drawn again. macOS preset 1 is that Intel GPU, so a host of 10 or 20 cores loses it and the launch names an Apple GPU instead. The result depends on the core count, not on the operating system: a Linux host faked to 10 cores fails the same way. The product behaves as documented, and `test_coherence.py` and the TypeScript test "a preset GPU is checked against the host core count" already test the drop. The defect was in the two tests, which left the host's count unpinned. The issue as filed blamed the launcher claiming the host's GPU on a Mac; that is a second path to an Apple GPU, not this one.

**Fix.** Each test pins the host core count to the preset's own `navigator.hardwareConcurrency` before launching it, so the launch keeps the preset's cores and the test asks only whether every preset can launch with its own GPU. No product code changed. A preset recorded with 2 cores is snapped up to 4 by the launcher, and 4 is in `intelMacIgpCores`, so every bundled preset still passes the coherence rule.

**Evidence.**
- Red, Python: the unchanged test with the host faked to 8, 10 and 20 cores. 8 passes; 10 and 20 fail on `('macos', 1)`.
- Red, TypeScript: the unchanged test with the same fake through `deps.fixHardwareConcurrency`. 8 passes; 10 and 20 fail with the message above.
- Green: the fixed Python test passes with the host faked to 2, 10, 20 and 56 cores, and the fixed TypeScript test and the whole of `launch.test.ts` pass on an Apple M1 Mac with 10 cores.

**What misled the investigation.** The failure appeared only on a Mac, and the filed cause (the launcher claiming the host GPU) fitted that. Faking a Linux host with 10 cores reproduced it, which showed the Mac was incidental.

## #265: the reference Firefox's service worker registration ran out of the page's 8 s budget on Windows

**Fixed by:** the PR that adds `reference_verdict` to `e2e/util.py` and gives the service worker probe in `e2e/web/pages/apps.html` its own 20 s budget. **Found by:** e2e run 39734508472, Windows leg.

**Symptom.** `test_web_apis_behave_like_the_reference` failed for `pkg`, `pw` and `go`: `serviceworker: camoufox=True reference='error: Error'`, with the page's out-of-band errors reading `reference={"serviceworker":"timeout at register",...}`. The same build passed in run 39741085315.

**Root cause.** The probe's `within(8000, ...)` (`apps.html`, `t()`) was chosen when the suite was scaffolded (fd4e47f) and never measured. It bounds the whole registration, and on a GitHub Windows runner `navigator.serviceWorker.register()` is slow and spread widely: over 40 fresh headful launches of the same Windows build (20 of Playwright's Firefox 153.0, 20 of Camoufox, alternating which went first, probe run 39788884625), the time to `register()` resolving ranged from 0.19 s to 4.55 s for both browsers (reference median 2.07 s, Camoufox median 0.51 s with a tail to 4.36 s). None passed 8 s there, but run 39734508472 did, so the tail is longer than 40 samples show. The reference is measured once per module and compared by all three drivers, so one slow registration fails all three.

**Not the cause.** A cold first launch: the first launch of each browser in the probe was not the slowest, and later launches in the same process were as slow. Camoufox: it registers faster than the reference (median 0.51 s against 2.07 s) and its slowest samples (about 4.4 s) match the reference's, so the spread belongs to the runner; the probe did not establish which part of registration is slow.

**Fix.** Two changes, neither a retry or a skip.
- The service worker step gets a 20 s budget (`t(name, fn, ms)`): the budget only tells a hang from an answer, and the observed maximum is 4.55 s.
- A reference that ran out of the page's budget while Camoufox answered is scored by `reference_verdict` as "reference-invalid" and fails with `REFERENCE INVALID ...: not a Camoufox difference`, so it is neither blamed on Camoufox nor passed silently. Equal results and real differences score as before; Camoufox timing out where the reference answered is still Camoufox's difference.

**Evidence.**
- Red: `oracle/test_oracle.py::test_a_reference_that_timed_out_is_invalid_not_a_camoufox_difference` failed with `ImportError: cannot import name 'reference_verdict'`, fed with the exact errors strings of run 39734508472. The slow registration itself cannot be forced on demand, so the red is the scoring, not the browser.
- Green: the same file, 23 passed.

**What misled the investigation.** The first guess was a cold start: the reference is the first Playwright Firefox launch of the session and Defender scans fresh binaries. The alternating-order probe showed the reference and Camoufox are equally slow at any position.

## #267: the TypeScript tests used, and could wipe, the real camoufox cache on macOS

**Fixed by:** the PR that adds `typescript/tests/cache-home.ts` and `typescript/tests/isolate-cache.ts`. **Found by:** running five TypeScript test files on a Mac whose `~/Library/Caches/camoufox` held `addons/` and `Profiles/`.

**Symptom.** After the run, `addons/` and `Profiles/` were gone from the real cache, and `browsers/`, `config.json`, `repo_cache.json` and `.0.5_FLAG` had appeared in it. With only `HOME` redirected to protect the cache, the tests shared one directory and failed on each other's leftovers (`multiversion.test.ts` "removeVersion prunes empty parents and re-points the active version", and three tests in `browser-pin.test.ts`).

**Root cause.** `userCacheDir` in `typescript/src/paths.ts` reads `XDG_CACHE_HOME` on Linux only; on macOS the directory is `os.homedir()/Library/Caches/camoufox` and on Windows it comes from `LOCALAPPDATA`. `INSTALL_DIR` is computed from it once, at import. Eight test files copied the same setup (set `XDG_CACHE_HOME`, `vi.resetModules()`, import), so on a Mac they imported the real directory, and `removeIncompatibleData()` (`pkgman.ts`) deletes the whole directory when `.0.5_FLAG` is missing. `launch-host.ts` and `launch-golden.test.ts` redirected the same single variable, and the Python golden script `launch_golden.py` asserted a Linux-only path, so the golden setup could not run on a Mac at all.

**Fix.** The tests changed, not the product: `paths.ts` keeps following `platformdirs`, so the TypeScript and Python launchers still share one install directory. `cache-home.ts` has one function, `isolateCacheAt(root)`, which sets `HOME`, `USERPROFILE`, `LOCALAPPDATA` and `XDG_CACHE_HOME` under `root`, re-imports `paths.ts` and throws unless `INSTALL_DIR` is under `root`. `isolate-cache.ts` is a vitest setup file that calls it for every test file, so a file that forgets to isolate itself still cannot reach the real cache. `freshCachePerTest()` gives each test of a file an empty directory and replaces the eight copies. `launch_golden.py` redirects the same variables and reads `INSTALL_DIR` back instead of assuming a Linux path. An alternative that was rejected: making `paths.ts` honour `XDG_CACHE_HOME` on every OS, which would move real users' installs and drift from Python.

**Evidence.**
- Red, on the Mac, before the fix, with `~/Library/Caches/camoufox` empty before and after: `tests/cache-isolation.test.ts` computed the path and wrote nothing, and failed with `INSTALL_DIR is /Users/lang/Library/Caches/camoufox`.
- Green: the same file, four tests, including one that leaves a file for the next test to look for, and a negative control that makes `INSTALL_DIR` fall outside the directory and expects `isolateCacheAt` to reject.
- The whole suite on the Mac with the real `HOME`: the real cache listing was empty before and after. 589 passed, 138 skipped and 1 failed. The failure, `launch.test.ts` "every bundled macos preset launches with its own GPU" (`Apple M1` where the preset says `Intel(R) HD Graphics 400`), also fails on `main` with `HOME` redirected, so it is not caused by this change.

**What misled the investigation.** Redirecting `HOME` looked like the whole fix, and it made the cache safe but not the suite: tests that share a directory fail on each other's leftovers, so each test needs a directory of its own, not only a different one from the real cache. The tests that already redirected `XDG_CACHE_HOME` passed on Linux CI, so nothing there suggested the variable was Linux-only.

## #266: the launchers installed upstream's browser, and a fork release that reused a version could not replace another

**Fixed by:** the PR that adds the `lang315` entry to `repos.yml`, makes it the default, and makes `camoufox fetch` compare the asset's sha256. **Found by:** reading the repository list while planning how a fork install should pair with a browser.

**Symptom.** `camoufox fetch` and every launch without `executable_path` installed `daijro/camoufox`'s browser, which has none of this fork's patches. And once the default named the fork, a machine holding `v158.0-beta.33-fork.1` printed "Camoufox binaries up to date!" and never reached `fork.2`, because both ship `camoufox-158.0-beta.33-<os>.<arch>.zip`.

**Root cause.**
- `python/src/camoufox/repos.yml` set `default.browser: Official`, and `Official` is `daijro/camoufox, camoufox/camoufox`. `browser-pin.json` is not the lever: `main` carries `{}` by design (`browser_pin.py`, `test_browser_pin.py`), and `ci.release stamp` writes the real pin only in `release.yml`, which runs only on `daijro/camoufox`.
- `CamoufoxFetcher.get_asset` (`pkgman.py`) tries the next repository whenever one yields no matching asset, not only on an error. The fork publishes no Linux package, so a comma list in the fork's entry would install upstream's unpatched browser on Linux without a word.
- `CamoufoxUpdate.is_updated_needed` (`__main__.py`, and `isUpdatedNeeded` in `__main__.ts`) compared only the `version-build` string. The install folder is keyed by the asset's sha256 (`browsers/<repo>/<version>-<build>-<sha8>`), so the two fork releases land in different folders, but the decision to install never got that far.

**Fix.** The `lang315` entry names `lang315/camoufox` alone and is the default; Linux raises `MissingRelease`, which now names the repositories it looked in. `update_needed` (`pkgman.py`, `pkgman.ts`) replaces the comparison and takes the sha256 into account when both sides know it, for every repository: no fork-only branch. The entry has no browser bounds: fork releases are stable and their builds sit between the library's floor (`alpha.1`) and ceiling (`1`), which `Version.is_supported` still enforces at install. Tried and rejected: a comma list with upstream behind the fork (the Linux fallback above), and stamping `browser-pin.json` (not the lever, and `main` must keep `{}`). The rule is `launcher-default-browser-is-the-fork-alone` in `ci/tribal-rules.yml`.

What the change does not do: an installed upstream browser is kept. Installs are scoped by repository name (`browsers/official/...` against `browsers/lang315/...`), and `remove_incompatible_data()` removes the cache only when the versioned-layout flag is missing, not when the default changes. A machine whose active browser is an upstream one keeps launching it until `camoufox fetch` installs the fork's and makes it active; a launch does not update an existing install.

**Evidence.**
- Red, Python, before the change: `test_the_default_browser_is_this_forks_releases_alone`, `test_the_other_browser_sources_are_still_chosen_by_name`, `test_the_fetcher_takes_the_newest_fork_release` (mac and win), `test_linux_has_no_fork_package_and_never_falls_back_to_upstream`, `test_a_fork_release_that_reuses_the_version_and_build_still_updates`: 6 failed. Red, TypeScript: 11 failed in `fork-default-browser.test.ts`, among them Linux, where the promise resolved instead of rejecting.
- Green: the same tests, 13 Python and 12 TypeScript.
- Live, on an Apple-silicon Mac with the cache redirected to a scratch directory (`camoufox path` printed it first): `camoufox sync` listed `lang315... 11 versions`; `camoufox fetch` installed `browsers/lang315/158.0-beta.33-07328be4`, whose `version.json` holds `sha256` `07328be434daaac2e0e8b605196de539b8d106e57307b217411df7664f5af468`, the digest `gh release view v158.0-beta.33-fork.2` shows; a launch through the package with no `executable_path` ran BuildID `20261022041804`; a second `fetch` said "Camoufox binaries up to date!".
- Not run live: a machine moving from fork.1 to fork.2 (the unit tests cover the decision), and Linux and Windows.

**What misled the investigation.** The asset names suggested the two releases were indistinguishable everywhere, when the install folder already told them apart and only the up-to-date decision did not. And running the TypeScript suite on a Mac used and wiped the real cache, because `userCacheDir` ignores `XDG_CACHE_HOME` there (#267); the cache is now cleaned, and the suite ran with `HOME` pointed at a scratch directory.

## #263: under a macOS identity on a Mac, system-ui drew the default serif

**Fixed by:** the PR that adds `CamouIsNativeSystemUIName` and `CamouIsNativeSystemUIFamily` to `system-ui-font-spoofing.patch`. **Found by:** a width comparison of `system-ui` against `-apple-system` while re-checking fork.1 on a Mac. The two guards `context-os-system-font` and `system-ui-font-spoofing` had been reporting it since #188.

**Symptom.** Under `os="macos"` on a Mac, `system-ui` text drew in the default serif face while `-apple-system` on the next line drew San Francisco. Stock Firefox 158.0 on the same Mac draws both as one face (431 px for the probe string), so one width comparison told the two apart. Measured on fork.6, fork.7 and 158.0-beta.33 fork.1; by code it is in fork.1 to fork.5 as well. A launch with no `CAMOU_CONFIG` was not affected.

**Root cause.** #188 (`41b0944`) sent a native identity's `system-ui` down the pref path and filtered its family like every pref font. On a Mac that family is the hidden `.SF NS`: `LookAndFeel::GetFont(Menu)` names `-apple-system`, and `CoreTextFontList::FindAndAddFamiliesLocked` answers that name before the Camoufox mask, which is why the CSS name still drew San Francisco. No font list names `.SF NS` (`fonts.json` has 567 macOS names and `essential-fonts.json` 369, none dot-named), so `MaskedFontListBlocks` refused it in the `AddGenericFonts` pref loop: `CAMOU-FL pref-fallback ctx=6 key=.sf ns allowed=0`, then `step=system-ui key=none`. With no family, `system-ui` fell to the default serif. The same refusal happens earlier on Windows, in the name lookup in `FindAndAddFamiliesLocked`, because DirectWrite has no early answer.

**Fix.** `CamouIsNativeSystemUIName` skips both refusals at the name lookup for the name `GetSystemUIFontFamilies` gives under a native identity, and `CamouIsNativeSystemUIFamily` skips the read filter in the pref loop for the family that name resolved to. Only that family is exempt, and its `pref-fallback` line reads `allowed=1 exempt=native-system-ui`. Tried and rejected: adding `.SF NS` to the Python font lists (the hidden name varies with the macOS version and only that launcher would carry it), and exempting every `system-ui` pref family (a user-set `font.name-list.system-ui` would be exempt too). `WhichPrefFontSupportsChar` is unchanged: the family it would offer for a `system-ui` run is the one the primary lookup already tried. The rule is `native-system-ui-family-never-masked` in `ci/tribal-rules.yml`.

**Evidence.**
- Red: `test_system_ui_resolves_to_the_system_font_of_a_mac` on the fork.1 build (BuildID `20261021190420`), all three drivers: `system-ui` 391.367 with a serif fallback and 500.933 with a monospace one, `-apple-system` 431, with its negative control green. Both guards exit 1 with the new expectation (`system-ui` at the monospace baseline, `-apple-system` 624.08 at 72px).
- Green on the macOS build of the branch (BuildID `20261022041804`, run 39717616228): e2e run 39734496451, 111 passed (108 before plus the three drivers of the new test); both guards exit 0, including the mixed-OS arm (`step system-ui key=.sf ns`, `none` before). Probe: `os="macos"` 431 equal to `-apple-system` 431, `os="windows"` 425.883 as before, a launch with no `CAMOU_CONFIG` 431 as before.
- Windows, on a real Windows 10 host: stock Firefox 158.0 measures `system-ui` 425.883, equal to its `Segoe UI` row. On fork.1, the identity's own font list without `Segoe UI` makes `system-ui` fall through (391.35 and 457.6 under the two fallbacks) with no `pref-fallback` line at all: it was refused at the name lookup. On the Windows build of the branch (BuildID `20261022034911`, run 39717619720) the same list resolves `system-ui` to 425.883 with `pref-fallback ... key=segoe ui allowed=1 exempt=native-system-ui`, while the named `Segoe UI` row still falls through. `os="windows"`, `os="macos"` and a raw launch read the same as on fork.1. The e2e Windows leg on that build, run 39741085315, passed with 108 passed and 25 skipped (the new test skips off macOS). An earlier run of the same build, 39734508472, failed three tests on the reference Firefox's own `serviceworker: timeout at register` while Camoufox read `True`; that is #265, not this change.

**What misled the investigation.** "A macOS context on a Mac is native and gets no `system-ui` override" was written into #263's body and two releases' notes without a stock measurement. The two guards were read as wrong, because they expected Helvetica, when they were reporting the defect. The "bare launch" runs were `Camoufox()` with no `os=`, which draws a whole identity, not a launch with no `CAMOU_CONFIG`. And e2e and build-tester read page values and the chrome, but nothing compared `system-ui` with `-apple-system`.

## #259: on a Mac, the system UI font drew the wrong glyphs

**Fixed by:** the PR that changes `package-macos` back to `--fonts windows linux`. **Found by:** the maintainer, launching the installed fork.6 app.

**Symptom.** On a macOS host, every string in the system UI font drew wrong glyphs, mostly accented Latin letters in no meaningful order. That covered tab titles, the address bar, the urlbar popup, and page text in `system-ui` or `-apple-system`. `sans-serif`, `Helvetica` and `menu` drew correctly. It showed in two cases:
- a bare launch with a fresh profile and no `CAMOU_CONFIG`;
- a Windows identity through the Python launcher.

Affected builds: fork.6 (BuildID `20261017141913`) and fork.5 (`20261016094712`). `150.0.2-beta.25` drew correctly.

**Root cause.** Upstream #779 (6daae88) changed `package-macos` from `--fonts windows linux` to `--fonts windows macos linux`. The macOS package then carried the `M` group: 311 faces, ten of them San Francisco (`42__SFNS.ttf`, `34__SFNSItalic.ttf`, `41__SFNSMono.ttf`, ...). They are not the host's copies. The bundled `SFNS.ttf` is 7,909,644 bytes; the host's `/System/Library/Fonts/SFNS.ttf` on macOS 15.7.4 is 8,330,740.

`font-hijacker.patch` skips `ActivateBundledFonts()` only when `MaskConfig::GetSpoofedOS()` is macOS. Every other launch registers the bundle with CoreText, so the process holds a second, different SF under the system font's names, and the system UI font draws glyph ids from the wrong one. The chrome uses that font whatever the identity claims.

**Fix.** `package-macos` ships the Windows and Linux groups again: 1202 faces, `L+LM+LMW+LW+MW+W`. A macOS identity on a Mac never activates the bundle, so `M` was never read there. `browser/assets/macos.mozconfig` and `CLAUDE.md` already described the package this way. The rule is `macos-package-ships-no-macos-only-fonts` in `ci/tribal-rules.yml`, so an upstream sync cannot quietly bring the line back.

Alternative, not taken: filter the target's own OS group in `package.py`. The tribal test guards the Makefile line just as well, with no code. Changing the C++ gate needs a rebuild and does not remove the duplicate faces.

**Evidence.** All on the same Mac (arm64, macOS 15.7.4), each with a fresh profile:
- `test_the_macos_package_ships_no_macos_only_fonts` fails on `main` (`['windows', 'macos', 'linux'] == ['windows', 'linux']`) and passes after the change.
- The installed fork.6 with only `gfx.bundled-fonts.activate=0` drew correctly.
- A fork.5 copy with only the ten `*__SF*` files removed, and the bundle still on, drew correctly.
- A copy of fork.6 with the 311 `M` files removed is exactly this fix's file set (read from the pinned `fonts-bundle-v1.tar.xz`). It drew correctly both bare and under a Windows identity through the launcher. Unchanged fork.6 drew wrong glyphs in both.

The macOS arm64 package built from this branch (build run 39097137899, BuildID `20261018051233`) holds the same 1202 files. It drew correctly both bare and under a Windows identity, and its e2e run (39103040059) passed: 108 passed on macOS.

**What misled the investigation.** e2e (108 passed on macOS) and build-tester (grade A) read pages, never the chrome. Whether any of their checks draws `system-ui` text was not looked into. Two guards that read `system-ui` on a macOS host, `context-os-system-font` and `system-ui-font-spoofing`, fail on this Mac. It was tempting to blame this bug. They fail identically on the fixed file set: a macOS context on a Mac is native and gets no `system-ui` override (`('system-ui', 'none')`), while the guards expect Helvetica, as on Linux CI. That is a separate, host-dependent expectation.

## #258: the tracking panel registered a chrome package that pages can detect

**Fixed by:** the PR that deletes `browser/additions/observer/jar.mn` and the panel. **Found by:** reading the sync with upstream #847 (#256) against the observer additions.

**Symptom.** None observed in a browser. Upstream's `contentaccessible-parity.py` compares the registered chrome names of a build with a stock Firefox 156.0.1 and reports any extra one as `EXTRA vs stock -- <name> (pages can detect it)`. Camoufox registered `camoufox`.

**Root cause.** `browser/additions/observer/jar.mn` began with `% content camoufox %content/` and `0-playwright.patch` packaged `chrome/camoufox.jar` and `chrome/camoufox.manifest` in every build, whether or not `CAMOU_OBSERVE=1` was set. Content processes receive every registered chrome package, and `new Worker('chrome://camoufox/...')` returns for a registered name and throws a SecurityError for an absent one (#847, `juggler-is-not-a-chrome-package`). The only user of the package was the tracking panel, which has no button and was opened by typing its URL. No test opened it: `build-tester/observer` reads `getCollector().snapshot()` through Marionette chrome context.

**Fix.** The package, the four panel files and their unit test are deleted, along with the `camoufox` lines of `package-manifest.in` in `0-playwright.patch` and the `camoufox-observer:update` notification that only the panel listened to. The observer modules stay in `EXTRA_JS_MODULES`, so they are served from `resource://gre/modules/`, a host every Firefox registers. The rule is `additions-register-no-new-chrome-package` in `ci/tribal-rules.yml`. Alternatives, from reading the Firefox 156.0.1 sources and not run: serving the page from `resource://` does not work, because `nsChromeProtocolHandler.cpp` gives the system principal only to `chrome://` paths under `/content/` or `/skin/` and `nsResProtocolHandler.cpp` sets no owner, so the panel's `ChromeUtils` and `Services` would be undefined; a build flag keeps a second build flavor for a page nobody opens; a file in a stock package that is not contentaccessible (`mozapps`, `remote`) was not tried.

**Evidence.** `test_additions_register_no_new_chrome_package` reads every `jar.mn` under `browser/additions` and checks each `% content|locale|skin|resource` name against `browser/scripts/data/contentaccessible-manifest.json`. Before the fix it fails with `['browser/additions/observer/jar.mn: content camoufox']`; after, it passes. It reads source, so it shows the package is no longer declared, not that a built browser registers no extra name. The browser-side check is `contentaccessible-parity.py` on a build, not run for this change.

**What misled the investigation.** #847's fix and guard were written for Juggler, so the guard reads as if it closes the whole class; it only fails once a build carries the extra name. The observer's own docs say it is off by default, which is true of its data and false of its package.

## #247: a legacy font family name drew the fallback for the first seconds of a launch

**Fixed by:** the PR that adds `browser/patches/font-other-names-sync.patch`. **Found by:** explaining a width mismatch listed in #246.

**Symptom.** On the fork.4 macOS arm64 build, a Windows identity that listed `DejaVu Sans Condensed`, `DejaVu Sans Light` or `DejaVu Serif Condensed` (the `libreoffice` unit) measured them as the fallback font: 473.52 for all three, the width of a family that does not exist, under both `monospace` and `sans-serif`. A measurement a few seconds later gave the files' own advances, 468.17, 517.95 and 475.73.

**Root cause.** macOS registers these faces under their typographic family (`DejaVu Sans`, `DejaVu Serif`, name ID 16). Firefox finds the legacy name (name ID 1) through "other family names", which `gfxPlatformFontList::FindAndAddFamiliesLocked` loads lazily: the first lookup of a name whose base name exists calls `InitOtherFamilyNames(mayDefer)` with `mayDefer` true, which queues the load and returns, and the lookup answers "no such family". The name resolves once the font loader has run, 8 s after launch by default (`gfx.font_loader.delay`).

**Fix.** The lookup passes `mayDefer` false when `CamouGenericTableApplies` is true, the predicate the generic-family table already uses for "a Camoufox font list applies to this page" (the launch-level `fonts` list, or the current context's own). A masked page's first lookup reads the names at once. Chrome, and a launch with no font list, keep the stock deferral, and startup and the font loader are unchanged. `MOZ_LOG=fontinit:5` shows what the first lookup now does: `InitOtherFamilyNames without deferring took 2104.24 ms` on the parent's main thread, which is `ReadOtherFamilyNames` for every family. The first lookup took 2.17 to 2.24 s on all 8 launches here (macOS arm64), where fork.4's took 2 to 3 ms when it missed and 0.9 to 1.6 s when it blocked. `e2e/probes/other_names_stall.py` (#253), run on GitHub's hosted runners on the exact artifacts, read the first call at 1 to 3 ms (and 195 ms once) on Windows x64 (fork.5, BuildID `20261016091018`), 3 to 6 ms on Linux x86_64 (a `main` build at `28279bb`, BuildID `20261016130937`, not a release package) and 3.8 to 5.6 s on macOS arm64 (fork.5, BuildID `20261016094712`; 1.78 to 1.84 s on the maintainer's machine). The stall is a macOS effect, and the probe times the call without reading widths, so a fast first call on Linux or Windows is not evidence that the names resolved there. Windows has no stall for a `windows` identity because `SharedFontList::FindFamily` answers a legacy name base-family-first there (the `#ifdef XP_WIN` branch), so the first lookup never reaches the load; a `linux` or `macos` identity on Windows does take it, see #319.

**Alternatives.** `gfx.font_loader.delay=0` also resolves the names (0 launches in 8 miss), but it is read in three places in `gfxPlatformFontList.cpp`: it starts the loader at once, lifts the loader's time limit and makes the other names synchronous. Launch took 1.7 s longer (9.13 s to 10.85 s, same binary, 8 alternating launches). By reading the code, the loader would also read every cmap at startup, which `fallback-miss-while-cmaps-load.py` needs pending; that guard was not run with the pref. The decision is in `ci/tribal-rules.yml`. The `#ifdef XP_WIN` branch of `SharedFontList::FindFamily` reads only the face names of the base family (milliseconds) and returns the base family's regular face first, as Windows does, and corrects it once the loader has run. It was not looked at here, and on a Windows host it is the reason this fix did not work for a `linux` or `macos` identity: see #319.

**Evidence.** `legacy-family-names-first-measure.py` launches a Windows identity whose `fonts` are the three names, measures them once, then again every 2 s until the widths stop changing, and fails if a first width differs from the settled one. On the fork.4 build (`2ab689f`, macOS arm64) it fails: the first widths are 473.52 for all three names, the settled ones 468.17, 517.95 and 475.73. On a macOS arm64 build of this branch (build run 38853342981, head `186c7e3`, whose condition is the same expression this patch now takes from `CamouGenericTableApplies`) it passes: first and settled are identical. On the Linux x86_64 build the Tests run makes from the head of the pull request it passes (see the pull request for the run). The builds differ in more than this patch (`main` moved by the font-unit rates, their script and tests, none of which is compiled into the browser).

**What the guard cannot see.** It has been seen to fail only on macOS: no build without the patch was available for Linux or Windows, so a green there says the names resolve at once, not that the guard can catch a miss. A Windows host defaults `gfx.font_loader.delay` to 60 s (`modules/libpref/init/StaticPrefList.yaml:7833` in the Firefox 156.0.1 tree), longer than the guard waits, so there a miss reads as "names never resolved" instead of a late resolution. The per-context list (`setFontList`) is not exercised on its own: a context's list is intersected with the launch-level one, which every `launch_options()` browser carries, so the launch-level arm covers the same lookup.

**What misled the investigation.** The first table in #247 measured right after launch and read a late resolution as a naming problem (name ID 1 against name ID 16), and `docs/fonts-gating.md` repeated it. `font: condensed 72px "DejaVu Sans"` measured the right width at that moment because that name needs no lazy load, which looked like a confirmation. Measuring again four seconds later in the same browser was the check that broke it. The guard's first version scored each name against the width of a name no font has, and went red on Linux without a miss: with `fonts` limited to the three names, the generics resolve to the first allowed face, so `monospace` drew `DejaVu Sans Condensed` and the "absent" reference was that face. A second arm for the per-context path never passed on any build, because the context's list was cut down to the launch-level one; it was a wrong setup, not a failure of the patch.

## #246: the Windows font units' rates had no source

**Fixed by:** the PR that adds `browser/scripts/measure-font-units.py`. **Found by:** comparing 10000 draws with 4000 fpgen Windows samples while answering #244.

**Symptom.** A Windows identity carried `HoloLens MDL2 Assets` on 59% of draws; the pinned fpgen model puts it on 29%, and on 22% to 31% in every browser subgroup (Chrome 0.31, Firefox 0.22, Edge 0.22, Opera 0.31).

**Root cause.** `font-manifests.json` gave each unit `prob` and `"measured": true` with no corpus, model or date behind it, and nothing in `browser/scripts/` computed them (`gen-font-groups.py` only copies them). The pinned model disagreed on four more: `office` 0.602 against 0.501, `web` 0.088 against 0.158, `dev` 0.038 against 0.017, `libreoffice` 0.066 against 0.075.

**Fix.** `measure-font-units.py` draws seeded Windows samples from the pinned model and writes the six units it can see, with the model's tag, into the manifest; `gen-font-groups.py` and a copy to `goapi/pkg/fingerprint/data/` follow. `ci/tests/test_font_units.py` pins the maths and fails when the manifest was measured against another model than `fpgen-model.json`'s. The first run also rewrote `cjk-tc` from 0.9 to 0.023, because its rate is conditional on `zh-TW` and the samples ignore locale; it is now skipped by `skip_reason`, with a test.

**Evidence.** The new tests failed before the script existed (5 failed or errored) and pass after (8 passed); `python/tests/test_font_distribution.py` 31 passed and `go test ./pkg/fingerprint/` ok on the new rates.

**What misled the investigation.** Counting a unit by all its fonts: `Roboto` is in `libreoffice` and `web`, so the joint rate read seven times too high until each unit was counted by the fonts only it carries. And a bundle counted by one font: `office` reads 0.626 that way, close to the old 0.602, against 0.503 at half the fonts; that may be where the old number came from, but nothing records it. Not explained by this: `hololens` reads 0.30 under any threshold, so the old 0.592 stays unexplained.

## #242: one GitHub 5xx failed a whole model or browser download

**Fixed by:** the PR that retries a transient answer in `webdl`. **Found by:** Tests run 38610977407, attempt 1, failing in setup; the same job passed when re-run.

**Symptom.** The pinned fpgen model download got an HTTP 500 from GitHub, and `python/scripts/pin-fpgen-model.py` failed the job before any test ran.

**Root cause.**
- Python `webdl` (`python/src/camoufox/pkgman.py`) made one `requests.get` and called `raise_for_status()`, so any 5xx or dropped connection ended the download.
- TypeScript `request` (`typescript/src/pkgman.ts`) retried a request that failed without a response but returned every HTTP answer, a 5xx included, to `raiseForStatus`.

**Fix.** Both retry twice, after 1 s and 2 s, on a connection error, a 429 or a 5xx, and then raise the last one. Any other 4xx is returned at once. The request is an idempotent GET of a sha256-pinned file, so a retry cannot change what is installed. `AGENTS.md` bars retrying a flaky test; a host outage is not the behaviour under test.

**Evidence.** `python/tests/test_webdl_retry.py`: 7 of 10 fail on `origin/main` (the three 4xx controls pass there), 10 pass with the fix. `typescript/tests/pkgman.test.ts`: 4 new tests fail on `origin/main`, all 34 pass with the fix.

**What misled the investigation.** Nothing. The TypeScript comment "HTTP errors are responses, never retried" stood in the way of the same fix there and was rewritten with it.

## #231: a per-context value over 4 KiB never reached other content processes

**Fixed by:** the PR that chunks oversized values in `cross-process-storage.patch`. **Found by:** `context-list-every-process.py` failing on PR #225, whose change was test-only.

**Symptom.** `FAIL flush: no content process logged CAMOU-FL flush ctx=7 with its font list live`. 1 of 13 CI runs and 1 of 15 local runs (fork.3, macOS arm64). In the failing run no content process logged any `CAMOU-FL flush`; only the parent did.

**Root cause.**
- `RoverfoxStorageManager` kept each per-context value as one `roverfox.s.<key>` pref.
- Firefox sends no string pref longer than `MAX_ADVISABLE_PREF_LENGTH` (4 KiB, `modules/libpref/Preferences.cpp:172`) to another process. `Pref::HasAdvisablySizedValues()` (`:843-860`) gates both `SerializePreferences` (`:4869`), the snapshot a new process starts with, and `Preferences::GetPreference` (`:5269`), which `ContentParent::Observe` uses for every update.
- A font list of about 280 names is over 4 KiB. In every other process the `roverfox.s.` callback never ran, so nothing flushed the font caches (`FontListManager::OnFontListStored`), updated the worker mirror (`MirrorPref`) or cleared the miss cache. A process created later had no copy in its snapshot either.
- Pages of the context still refused the probe, because `ReadValue` falls back to a sync IPC read on the main thread. A worker reads only the mirror, and a process that had missed the key before the put kept answering from its miss cache.

**Fix.**
- A value over 3 KiB is written as chunk prefs `roverfox.c.<key>.<i>`, cut on UTF-8 code point boundaries, and then `roverfox.s.<key>` as a header: `0x01`, the count, `:`, a generation. Shorter values keep the single pref.
- Only the header matches the callback. `ContentParent::Observe` (`dom/ipc/ContentParent.cpp:3920`) sends each change as an async `PreferenceUpdate` on the one PContent channel (`:3961`), or queues it and flushes the queue in order (`:1648`). So the callback runs after every chunk has arrived.
- libpref notifies only when a value changes (`Preferences.cpp:2505`). The generation makes every header new, so a second value with the same chunk count still reaches other processes.
- No stored value starts with `0x01`: numbers, `0`/`1` and the launcher's strings never do, and `StorePref` chunks any value that does. So a header cannot be mistaken for a value.
- `StorePref` and `LoadPref` are the one writer and reader: the parent's put, the IPC put, the main-thread read, the parent's IPC get, `MirrorPref` and `EnsureMirror`'s snapshot. Off the main thread reads stay mutex-only.
- Chunks a later, shorter value leaves behind are not removed. The header's count bounds every read, so they are never read.
- Rejected: a custom IPC broadcast of the value. It reaches only the processes alive at the put, so a process created later still starts without it.

**Evidence.**
- `context-list-every-process.py` now gives context A the whole Windows list from `fonts.json` (334 names, 4794 bytes) instead of a preset's draw.
- Red: against fork.3 (macOS arm64) it failed 3 of 3 runs on the flush line above, exit 1.
- Green: the PR's Tests run, which builds the Linux browser from the branch and runs the patch guards.

**What misled.** It looked like a flaky guard: it failed 1 time in 13 on CI. The only variable that tracked the failure was the length of the preset's font list: lists of 124 to 242 names passed, and the one run that drew 284 names failed.

## #183: a worker's canvas and a transferred canvas read back unnoised

**Fixed by:** the PR that gives worker and transferred canvases their context's seed in `canvas-spoofing.patch`. **Found by:** the FF156 sync review (#179), which pointed at `ImageEncoder`'s offscreen branch.

**Symptom.** On a launch the canvas placeholder does not cover (the launchers seed it), four readbacks carried no noise. A page could draw the same thing in a worker and on the page, then compare, which showed both the noise and the canvas under it. Measured on fork.3 against a launch with no seed:
- `getImageData` of a worker's `OffscreenCanvas` came back unperturbed;
- so did `readPixels` of a worker's WebGL context;
- so did `toDataURL` and `toBlob` of a canvas whose control went to a worker.

**Root cause.**
- `CanvasSeedManager::SeedFromDocument` returned 0 for a null document. A worker canvas has no document (`CanvasSeedDocumentFor` finds no owner window), and `ReadPixels` skipped the lookup without an owner document.
- A transferred canvas is read back through `OffscreenCanvasDisplayHelper`: `GetImageBuffer` for `toBlob`, and `ImageEncoder`'s offscreen branch for `toDataURL`. Both ran only Firefox's own randomisation.

**Fix.**
- `SeedFromDocument(nullptr)` on a worker thread uses the worker's user context, which is its page's (`ClientWebGLContext::GetUserContextId` already does the same). `RoverfoxStorageManager` reads are already safe off the main thread.
- `ReadPixels` asks even without an owner document.
- `MaybeRandomizePixels` adds the element's noise, except under the placeholder. `ImageEncoder`'s offscreen branch always copies, so `toDataURL` passes through it.

**Evidence.**
- `canvas-spoofing.py` arm 3: a worker's canvas must hash like the page's, and a transferred canvas's two reads must log `perturb seed=S1`.
  - On fork.3 it failed on both.
  - On this branch it passes, on Linux CI (Tests 38554469075) and on the macOS build (run 38554185647).
- A probe on the macOS build: with seed `111`, `worker_getImageData` and `main_getImageData` are both `87a6eaf0204c`, and `worker_readPixels` and `main_readPixels` are both `0131af06eef0`. Both transferred reads differ from the unseeded launch and are stable across launches with one seed.

**What misled.**
- The issue placed the gap in a worker, but `ImageEncoder`'s offscreen branch runs on the main thread, for a canvas handed to a worker. The worker's own reads were a second, separate gap.
- `toDataURL` and `toBlob` differ between launches even with no seed (Firefox's session randomisation key), so their hashes cannot show the fork's noise. The guard reads the patch's log lines for them instead.
- The arm 3 guard cannot see WebGL: headless Firefox on Linux has no GL context. `readPixels` in a worker is measured on macOS only.

## #226: the Tracking Observer recorded nothing from web pages on Firefox 156

**Fixed by:** the PR that marks the observer's window actor `safeForUntrustedWebProcess`. **Found by:** #199's covered-launch test, whose uncovered arm also failed.

**Symptom.** `browser/tests/build-tester/observer/test_observer_records.py` on `v156.0.1-beta.32-fork.3`: `observer recorded: []`, with all seven surfaces missing. The snapshot still listed the page's requests, so the parent side worked.

**Root cause.**
- The surfaces were recorded. A process script draining every content process found the page's canvas and WebGL records still in the web process's buffer.
- The page's window had no `TrackingObserverChild`, so nothing drained it. Forcing one threw `Window protocol 'TrackingObserver' doesn't match remote type 'web'`.
- Firefox 156 sets `dom.jsipc.check_safeForUntrustedWebProcess`. `JSActorProtocol::RemoteTypePrefixMatches` then refuses, in `web` and `file` processes, any actor not registered with `safeForUntrustedWebProcess: true`. `browser/additions/observer/TrackingObserver.sys.mjs` registered without it.

**Fix.** The registration sets `safeForUntrustedWebProcess: true`, as Juggler's actors already do (`browser/additions/juggler/components/Juggler.js`).

**Evidence.**
- Red on fork.3: `observer recorded: []`.
- Re-registering the actor at runtime with the flag, on the same binary, recorded `['canvas', 'webgl']` for a page that reads both.
- Green on this branch's macOS build (run 38554181799): `PASS: all 7 surfaces recorded`.

**What misled.** `REPORT.md` measured 7/7 before the Firefox 156 sync, and nothing in CI runs the observer harness, so the regression went unseen. Switching the actor's creation event from `DOMWindowCreated` to `DOMDocElementInserted` changed nothing: the actor was refused before any event could create it.

## #199: a covered launch's getImageData and readPixels went unrecorded

**Fixed by:** the PR that moves the observer record above the placeholder branch in `canvas-spoofing.patch`. **Found by:** the upstream sync review (#188).

**Symptom.** On a launch whose canvas the RFP placeholder covers, the Tracking Observer recorded no canvas read for `getImageData` and no WebGL read for `readPixels`. `toBlob` was recorded (`toDataURL` was not: #825).

**Root cause.** `CanvasRenderingContext2D::GetImageDataArray` and `ClientWebGLContext::ReadPixels` take Firefox's placeholder branch before the fork's block. That block held both the perturb and `RecordSurfaceFromDocument`, so a covered read skipped the record along with the noise. #188 had already split `GetImageBuffer` this way.

**Fix.** Both functions record the read before the placeholder branch. The perturb stays off the placeholder path.

**Evidence.**
- The new covered-launch arm of `test_observer_records.py` uses `probe_readback.html`, which makes only those two reads, so a `toDataURL` record cannot stand in for them.
- On fork.3, with the #226 actor fixed at runtime: covered launch `[]`, uncovered `['canvas', 'webgl']`.
- On this branch's macOS build (run 38554181799): `observer recorded (covered launch): ['canvas', 'webgl']`.

**What misled.** The issue could not be reproduced until #226 was found: on Firefox 156 the observer recorded nothing at all, covered or not.

## #180: smoke's cross-context leak arms were green without sharing a process

**Fixed by:** the PR that moves arms (b), (b2), (b2r) and (n5) to `file:` pages. **Found by:** #179's shared-process audit.

**Symptom.** Smoke run 36884274972 (build 36837150848, Firefox 156) scored (b2), (b2r) and (n5) GREEN, while its own non-scoring audit printed `shared-process: NO` for all seven two-context pairs, e.g. `shared-process: NO  (b2)   A ['7884'] / B ['7915']`.

**Root cause.** Firefox 156 gives every `web` document the remote type `web=^userContextId=<N>` (`SharedWebRemoteType` in `dom/ipc/ProcessIsolation.cpp`), one process pool per container. These arms still loaded their pages from `data:` URLs, so `dom.ipc.processCount=1` no longer put the donor and the recipient in one process. A leak through a per-process cache (`mFcSubstituteCache`, the speech registry mirror) could not reach the recipient, so a clean recipient was guaranteed. (b2)'s re-probe gate compared `tab_pids()` before and after, which also counts processes that lay out no document.

**Fix.**
- The arms load `page_uri()` `file:` pages (the `file` remote type carries no container, `dom.ipc.processCount.file=1`) and read `docs_share_process` on both documents, as #179 did for (i), (i2), (j) and (n4).
- A pair laid out by two processes is registered as unmeasured through the arm's tripwire, after the leak verdict, so a leak seen across processes is still reported as a leak. (b2)'s re-probe half is gated on win's and the re-probe's documents sharing a process.
- The disc and pid probes use `file:` pages too and stay print-only. The audit and the dump step's `(b2)/(b2r)` slice match `/<name>.html`.
- (b2r) and (n5) check that their one-shot setter ran on the page under test. They now load a first `file:` page before adding the init script. From about:blank, the process switch spent the setter in the file process before the page under test read it.
- Arm (b) closes its donor first, and in run 38539979038 the `file` process did not outlive that, so its cross-context half is in `KNOWN_UNMEASURABLE` with run 38539979038's signature. (b2) measures the same claim with the donor alive.

**Evidence.**
- Red: run 36884274972, job 110443482493, `shared-process: NO` on (b), (b2), (b2r), (n5), disc, pid and pid2.
- First fix attempt, run 38539979038 (job 115772049528): `shared-process: yes` on (b2), (b2r), (n5), disc and pid2, and (b2) GREEN. Three arms came back unmeasured and failed the step:
  - (b): pids 6777 / 6866. The pid probe's donor-closed pair saw file process 14601 gone by the time the recipient's page loaded in 14655.
  - (b2r): `data-fl='{"saw":false,"applied":false}'` on both pages.
  - (n5): `data-sv='{"saw":false,"applied":false,"err":null}'` on both pages.
  In (b2r) and (n5) the list was installed anyway: (b2r)'s `CAMOU-FL set ctx=6 n=567` and `gate ctx=6 hasList=1 key=segoe ui allowed=0` both came from the file process (pid 8438) that laid out the page, and each n5 context read only its own half. The setter was spent on another document, not in another process or context.
- Green: a second dispatch on the fix branch against build 38495081436, run id in the PR (pending at the time of writing).

**What misled.** Each arm's own verdict read GREEN, and the EXPECTED_GREEN table explained it as #83 and #90 being fixed. Only a reading of which process wrote each document's group line showed the two contexts never met. The first fix run's final assert opens with `0 arm(s) red for a reason this guard does not already know about:`, which reads as a contradiction. That count is the `unexpected` bucket. The step failed on the second list in the same message, the arms whose own preconditions failed.

## #236: TestScrollToBottom required a scroll position the drawn window could not reach

**Fixed by:** the PR that changes `goapi/scroll_test.go`. **Found by:** smoke run 38568534252.

**Symptom.** `scroll_test.go:66: expected scrollY >= 4000, got 3722` in smoke's goapi step.

**Root cause.** The test loads a 5000 px page and required `window.scrollY >= 4000`. The furthest a page scrolls is `scrollHeight - innerHeight`, and the launch draws a random identity, so `innerHeight` varies. That run drew a window 1278 px tall: the page was at its bottom, 3722, and the bound was out of reach. The test passed only for windows at most 1000 px tall.

**Fix.** The test reads `scrollHeight - innerHeight` from the page and requires `scrollY` to reach it. It fails first if the page is not scrollable at all.

**Evidence.** Red: the run above. Green: 5 of 5 local runs on the fork.3 macOS arm64 build. A `ScrollToBottom` that did not scroll leaves `scrollY` at 0, below any bottom, so the check still fails for the bug it is about.

**What misled.** Nothing; the number alone gave it away.

## #234: the TypeScript launcher started Xvfb without Composite

**Fixed by:** the PR that turns Composite on in `typescript/src/virtdisplay.ts`. **Found by:** the #232 fix, which compared the two `virtdisplay` twins.

**Symptom.** Under `headless: "virtual"`, the TypeScript launcher started Xvfb with `-extension COMPOSITE` unless `CAMOUFOX_VIRTUAL_DISPLAY_COMPOSITE` was `1` or `true`. pythonlib has started it with `+extension COMPOSITE` since #140.

**Root cause.**
- #136 measured that Playwright 1.55 under Xvfb records a 110-byte video with no frames when Composite is off. With Composite on, it records 54370 bytes. #140 turned Composite on in pythonlib and changed nothing in TypeScript.
- The TypeScript default stayed `["1", "true"].includes((process.env[COMPOSITE_ENV_VAR] ?? "0").trim())`. Its comment said Composite on crashed the browser, which #136 found does not reproduce.
- The TypeScript package also allows Playwright below 1.63. So a TypeScript user on Playwright 1.57 or older recorded empty videos under a virtual display.

**Fix.**
- The default is now `!["0", "false"].includes((process.env[COMPOSITE_ENV_VAR] ?? "1").trim())`, which is pythonlib's expression.
- The comment points to the Python twin's measurement.
- A unit test runs pythonlib's `VirtualDisplay().composite` over nine env values (unset, `""`, `0`, ` 0 `, `false`, `False`, `1`, `true`, `no`) and requires the TypeScript launcher to give the same answers.

**Evidence.**
- Against main, two tests failed. `enables COMPOSITE by default` got `-extension`. The parity test differed on unset, `""`, `False` and `no`, where pythonlib reads on and TypeScript read off. With the fix, both pass.
- Not measured: an empty video from the TypeScript launcher itself. The mechanism is #136's measurement, made on the same binary with the same Xvfb arguments.

**What misled.** The tribal rule `composite-extension-on` is automated and was green. Its tests import only the Python module, so the rule read as covering a behaviour that half the launchers did not have.

## #232: the TypeScript launcher gave a cold Xvfb 10 s, where pythonlib gives 30

**Fixed by:** the PR that sets `DISPLAYFD_READ_TIMEOUT_MS` to 30 s. **Found by:** the `typescript` job of Tests run 38553266734 (job 115816505596).

**Symptom.** `virtdisplay.test.ts > Xvfb lifecycle > single launch returns a valid display and kill terminates Xvfb` failed with `CannotExecuteXvfb: Xvfb did not report a display within 10000ms`. It was the job's first Xvfb launch, on a PR that changed no TypeScript.

**Root cause.** #157 (d83360a) measured a cold first Xvfb launch on fresh ubuntu-24.04 runners at 603-8434 ms, and raised pythonlib's `DISPLAYFD_READ_TIMEOUT_S` from 10 to 30. It left the twin in `typescript/src/virtdisplay.ts` at `DISPLAYFD_READ_TIMEOUT_MS = 10_000`. In the failing job the next test, two `get()` calls on one display where #157 measured a warm launch at 25-39 ms, took 3039 ms, so the runner was loaded (`webgl.test.ts` ran beside it).

**Fix.**
- `DISPLAYFD_READ_TIMEOUT_MS` is 30 s and exported.
- A unit test reads `python/src/camoufox/virtdisplay.py` and requires the two bounds to match.
- The `Xvfb lifecycle` block gets a 60 s test budget. The suite's 30 s `testTimeout` equalled the new bound, so a stalled launch would have reported vitest's timeout instead of `CannotExecuteXvfb`.

**Evidence.**
- Against main's value the new test failed with `expected 10000 to be 30000`. With the fix it passes.
- Not measured: that this run's launch would have finished under 30 s. The mechanism, a bound below a healthy cold start, is #157's finding.

**What misled.** The tribal rule `displayfd-read-timeout` is automated and was green, so the bound read as enforced. Its `expect` names only `camoufox.virtdisplay`, so it never saw the TypeScript twin.


## #224: smoke's goapi step went red on two stale TestRuntimeSpoofs expectations

**Fixed by:** the PR that updates `goapi/runtime_spoof_test.go`. **Found by:** smoke run 38541963024, the first smoke on a branch carrying #215 and #219.

**Symptom.** `touch_trio` failed with `window.TouchEvent should be undefined (desktop)`, and `readpixels_deterministic` with `readPixels hash not deterministic in-context`. Smoke on main fa0cafc, the same browser, had passed.

**Root cause.** The test draws its identity with a pinned RNG. After #215 changed the preset pool, that draw is a touch device (`navigator.maxTouchPoints` 5) naming a Windows Intel GPU.
- `touchscreen-fingerprint-spoofing.patch` defines `window.TouchEvent` exactly when `navigator.maxTouchPoints` is above zero, so "always undefined" was only true of the old draw.
- #219 covers the canvas of every goapi identity naming a GPU, so both reads were RFP's random placeholder. The subtest is about the per-seed noise of an uncovered launch.

**Fix.** `touch_trio` asserts `TouchEvent` is defined exactly when `maxTouchPoints` is above zero. The test's launch passes `WithCanvasPlaceholder(false)`, so `readpixels_deterministic` measures the seeded noise again.

**Evidence.** On the fork.3 macOS arm64 build (`7b50dec4…`): the old test fails the same two subtests (`950045696 vs 1657080320`), the new one passes all ten.

**What misled.** Two unrelated subtests failing together read like one browser regression. Both came from the pinned draw moving under the test.

## #193: on a Windows host, a macOS or Linux identity rendered Windows-only families

**Fixed by:** the PR that adds `browser/patches/font-substitutes-gate.patch`. **Found by:** e2e on `windows-2025`.

**Symptom.** `fonts_no_foreign_os` failed on the Windows leg of e2e run 38274480396, in every driver. A macOS identity rendered `MS Sans Serif`, `MS Serif`, `Roman` and `Small Fonts`; a Linux identity rendered the last three.

**Root cause.** `gfxDWriteFontList::FindAndAddFamiliesLocked` (Firefox 156 `gfx/thebes/gfxDWriteFontList.cpp:2140`) swaps the requested name for its substitute before it calls the base `gfxPlatformFontList::FindAndAddFamiliesLocked` (`:2178`), where both font gates sit. The shared-list branch rewrites `keyName` (`:2159`). The non-shared branch returns the substitute family directly (`:2168`), without reaching the base gates at all. The substitutes come from `sDirectWriteSubs` (`:2086`: `MS Sans Serif` to `Microsoft Sans Serif`; `MS Serif` and `Roman` to `Times New Roman`; `Small Fonts` to `Arial`), plus `kFontSubstitutes` and the registry `FontSubstitutes` key (`GetFontSubstitutes`, `:1989`). So the gates were asked about `times new roman`, `arial` and `microsoft sans serif`, which the mac and lin lists allow, and never about the name the page asked for. `Microsoft Sans Serif` is on the mac list but not the lin list, which is why `MS Sans Serif` rendered only under the macOS identity.

**Fix.** The rule follows the context's spoofed OS, because substitution is Windows behaviour.
- When a substitution applies under a macOS, Linux or other non-Windows identity, both branches ask `CamouIsFamilyAllowed` about the requested name. If the identity's list does not allow it, the lookup is refused. A real machine of that OS does the same, because it has no font of that name.
- A Windows identity, a lookup with no identity, and chrome keep stock substitution exactly. The OS is resolved the way `system-ui-font-spoofing.patch` resolves it: `NavigatorManager::GetSpoofedOS(FontListManager::ContextIdFor(provider))`, after a chrome provider has been excluded.
- A refusal logs `CAMOU-FL dwrite-subst os=<n> key=<name> allowed=0`. The launch mask alone can refuse, and it short-circuits the `CAMOU-FL gate` line, so this line is the only record of the refusal.

**Alternative rejected.** The first version of the fix asked the gate under every identity. A Windows identity on a Windows host then refused every alias missing from the `win` list of `fonts.json`, where stock Firefox renders the substitute. That covered `Script`, 45 of the 48 entries in `kFontSubstitutes` (`StandardFonts-win10.inc`, for example `Arial CE` and `MS Shell Dlg 2`), and any alias the registry adds. A page probing those names could have told the identity from stock Windows Firefox. Adding the aliases to the font lists was also rejected: they are not fonts, only Windows' answer to a name.

**Evidence.**
- Red: e2e run 38274480396, Windows leg (strict entry in `e2e/known.py`).
- The patch applies to the tree with every earlier patch applied using GNU `patch -p1 --forward -l --binary`, with no fuzz or offset.
- Green: pending. It needs a Windows build and an e2e run on it. The strict `e2e/known.py` entry is removed, so that run fails if any of the four families still renders.

**What misled.** The issue offered two hypotheses. The first, substitution, was correct, and it explains all four names, not only `MS Sans Serif`. The second was wrong: host bitmap `.fon` fonts reached outside the whitelist. DirectWrite cannot load `.fon` fonts at all, and that is why Firefox substitutes them (bug 642093). The Firefox 152 pass was no evidence either way, because none of the four names was a marker then. Also, `font-list-spoofing.patch` already describes `gfxDWriteFontList`'s substitution tables as filled at init, never from a gate answer. That is true, but it answers only the cross-context cache question. It does not cover a name rewritten above the gate. This is CLAUDE.md lesson 7 again.


## #195: build-tester launched headless whatever display it was given

**Fixed by:** the PR that makes `browser/tests/build-tester/scripts/runner.py` launch headful. **Found by:** the upstream sync review (#188).

**Symptom.** #75 added an `xvfb` fallback to `run_tests.sh` so the WebGL checks would run against a real GL context. The browser stayed headless anyway, and with neither a display nor `xvfb-run` the script printed a warning and ran.

**Root cause.**
- `runner.py` passed `headless=True` to both `firefox.launch()` calls and never read `DISPLAY`. The `BUILDTESTER_HEADLESS` switch that `run_tests.sh` set was read by nothing.
- The WebGL checks in `src/lib/checks/extended.ts` and `workers.ts` returned `{ passed: true, detail: "WebGL not available" }`. A run with no GL context therefore scored them as green.

**Fix.**
- Both launches are `headless=False`. On Linux, `run_tests()` returns 1 before building anything when `DISPLAY` is unset.
- `run_tests.sh` drops `BUILDTESTER_HEADLESS`, runs directly off Linux, and exits 1 when Linux has neither a display nor `xvfb-run`.
- Every "WebGL not available" branch, and the render-hash `catch`, now fails its check.
- CI's `xvfb-run` gets the `1920x1080x24` screen `run_tests.sh` uses, because a headful window can see the screen.

**Evidence.**
- `test_build_tester_is_headful_and_webgl_absence_fails` in `browser/tests/native/test_tribal_rules.py`, rule `build-tester-is-headful-and-webgl-absence-fails`.
- Against main's sources it failed on `runner.py must launch every browser headful`. With only the launches fixed, it failed on `exit 1, 'ran without a display'`. With the fix it passes.
- Score before: main's Tests run 38524819436 (job 115725063597, 47ba70a), `OVERALL: [A] 1056/1064 checks passed (8 profiles)`. The after score is on the PR's Tests run.

**What misled.** The issue expected the denominator to grow, from #75's measurement: headless 124/125 against headful 136/137. Main no longer behaves like #75's headless arm. Its run above was headless under `xvfb-run`, and all 8 profiles report a WebGL render hash and a full `webglExtended` block, with no "not available" detail anywhere. Per-context profiles already score 137/138 (macOS) and 136/137 (Linux). The likely difference is that #75's headless arm had no display at all, while CI's step was already wrapped in `xvfb-run`; this was not isolated. So the fail-open was latent on CI, not live, and the after score may equal the before.


## #196: a goapi launch read the host's real canvas under a foreign identity

**Fixed by:** the PR that adds `goapi/rendering.go`. **Found by:** the upstream sync (#188), which ledgered it in `e2e/known.py`.

**Symptom.** `test_a_covered_launch_reads_the_canvas_placeholder[go]` failed on every host. A goapi launch on another OS read the same `toDataURL` twice, where the Python and TypeScript launchers return RFP's random placeholder.

**Root cause.** goapi had no rendering plan. `Generate` always drew `canvas:seed`, and the launch never set `privacy.baselineFingerprintingProtection.overrides`. So the page read the host's real pixels, with keyed noise, under an identity naming another OS and GPU.

**Fix.**
- pythonlib's `plan_rendering` covers the canvas of any identity that names a GPU, and every goapi identity names its preset's. So `Launch` turns on the placeholder by default, sends no canvas seed under it, and warns, as `LeakWarning('canvas_noise')` does.
- `WithCanvasPlaceholder(false)` keeps the host canvas with a seeded noise (`canvas_noise=False`).
- WebGPU follows `set_webgpu` with no host GPU known: enabled where Firefox ships it, with the adapter blocked.

**Evidence.**
- The ledger entry (strict) and its two oracle tests are removed, and the e2e journey must pass for go on every host.
- Unit tests cover the plan, the override merge, the WebGPU prefs and the warning.

**What misled.** goapi already has `WithCanvasNoise`, which tunes the fork's noise density and is unrelated to pythonlib's `canvas_noise`. Hence the new option's different name.

## #185: goapi's voice lists were never one real machine's

**Fixed by:** the PR that adds `goapi/pkg/fingerprint/voices.go`. **Found by:** the #185 drift review.

**Symptom.** None in a run. Measured with a test on the old code (seed 1, 2):
- a Windows `fr-FR` identity claimed 53 voices from every language pack at once;
- a Linux identity claimed none;
- every identity marked its first voice as the default.

**Root cause.** goapi read its own flat `voices.json`, which pythonlib does not have. It kept every Windows voice whatever the locale, drew a random 40-80% of macOS voices, and gave Linux nothing. pythonlib's `_generate_random_voice_subset` draws from `voice-manifests.json` instead:
- the OS base;
- the display locale's Windows pack, its legacy Desktop voices and extra packs at their measured probabilities;
- macOS downloads.

It builds each `voiceUri` the way the OS backend does and marks no voice default, as stock Firefox does.

**Fix.**
- goapi embeds pythonlib's `voice-manifests.json` and `voice-uris.json`, with drift tests, and ports the draw and `_voice_uri`.
- The locale comes from `locale:language`/`locale:region`, or else `navigator.language`.
- `voices.json` and its loader are removed.

**Evidence.**
- The same test on the new code: Windows `fr-FR` 3 voices, all French; Linux 131; no default.
- `TestVoiceURIMatchesPythonlib` checks nine URIs `_voice_uri` returned.
- `TestVoicesFollowTheManifest` checks 100 draws per case for the base, the locale's pack and no default.

**What misled.** Python NFKD-folds a macOS name outside the URI catalogue, which Go would need `golang.org/x/text` for. Every such name in the data is ASCII, so a test pins that instead of adding a dependency.

## #185: goapi's font lists were never one real machine's

**Fixed by:** the PR that adds `goapi/pkg/fingerprint/font_draw_test.go`. **Found by:** the #185 drift review.

**Symptom.** No run showed it. Measured on main's code: in 300 draws per OS, no goapi font list contained a whole OS base. Every identity claimed a partial install of its OS, which no real machine has.

**Root cause.** `RandomFontSubset` (`goapi/pkg/fingerprint/fonts.go`) was a twin of an older pythonlib draw: 30-78% of `fonts.json` over a 9-17 family essential list. pythonlib's `_generate_random_font_subset` had since become:
- one OS-version base by weight (`font-bases.json`), kept whole;
- the essential floor (`essential-fonts.json`);
- addition units at measured probabilities (`font-groups.json`);
- the marker fonts.

goapi also ignored `native` (the host's own macOS or Windows claims only its essential fonts), and its marker lists had drifted from `launcher-constants.json`.

**Fix.**
- goapi embeds pythonlib's `font-bases.json`, `font-groups.json`, `essential-fonts.json` and `launcher-constants.json`, with byte-equality drift tests, and draws as pythonlib does.
- `Options.HostOS`, set from `config.HostOS()` at launch, decides `native`.
- The taskbar and touch-point constants added in #208 now come from the same embedded file.

**Evidence.** On the old code a throwaway test read 0/300 whole-base draws on each OS. After the fix:
- `TestFontDrawIsOneMachineOfPythonlibsModel` passes for 300 draws per OS: a whole base, the essentials and markers present, and nothing outside base, unit, marker or essential lists;
- the native and Windows-10-host tests pass;
- `TestGenericFontPrefsNameOnlyFamiliesEveryIdentityClaims` still holds for 200 draws per OS, native and not.

**What misled.** Ubuntu 24.04's base is a subset of 26.04's, so a check that took the first base present in full blamed 26.04-only families as strays.

## #190: a TypeScript NewContext could report innerWidth > outerWidth

**Fixed by:** the PR that adds `typescript/tests/context-geometry.test.ts`. **Found by:** porting #164's pythonlib fix (#191).

**Symptom.** The same as #164a, through the TypeScript launcher. A `NewContext` sized its viewport from the drawn screen alone, while the window it lives in is the launch's own: one real window per process, which browser-init.patch sizes once.

**Root cause.** `generateContextFingerprint` (`typescript/src/fingerprints.ts`) had no record of the launch window. `NewBrowser` kept none, unlike pythonlib's `attach_launch_window`.

**Fix.**
- `NewBrowser` records the launch window from its own CAMOU_CONFIG (`attachLaunchWindow`).
- `NewContext` passes the record to `generateContextFingerprint`, which, as pythonlib does:
  - takes the launch inner size as the viewport;
  - when the launch has no inner size, clamps the preset viewport inside the launch outer window, keeping its scale factor;
  - claims the launch screen when the drawn screen cannot hold the window.
- An explicit `noViewport` or `viewport: null` drops the generated viewport and `deviceScaleFactor`, which Playwright rejects with a null viewport.

**Evidence.** `context-geometry.test.ts` mirrors `python/tests/test_context_geometry.py`: 7 of its 8 cases fail on the old code and all pass after the fix. The malformed-record case passes on both, as a control.

**What misled.** The identity golden still passed, because a launch with no record (the golden's path) is unchanged.

## #185: goapi drew presets pythonlib had removed

**Fixed by:** the PR that adds `TestEmbeddedPresetsMatchPythonlib`. **Found by:** a byte comparison while working on #185.

**Symptom.** None observed in a run. goapi's embedded `fingerprint-presets.json` held ten presets the pythonlib copy no longer had: macOS 5, Windows 4, Linux 1.

**Root cause.** `python/scripts/clean_presets.py` removes presets that fail the coherence checks, but it edits only `python/src/camoufox/fingerprint-presets.json`. goapi embeds its own copy (`goapi/pkg/fingerprint/data/`), and no test compared the two, so goapi could still draw an identity pythonlib refuses.

**Fix.** The goapi copy is refreshed from pythonlib's. A byte-equality test now fails on any future drift, as `TestEmbeddedFontsMatchPythonlib` already did for `fonts.json`.

**Evidence.** The test fails on the old copy and passes after the refresh. `go test ./pkg/...` and the root package's font and generic-prefs tests pass.

**What misled.** Both files carry the same `version` and `generated_at`, so they look identical until the preset lists are compared.

## #186: a corrupt groups.json widened the font scan to every OS

**Fixed by:** the PR that closes #186. **Found by:** review of the goapi twin in #179.

**Symptom.** None observed in a run. It was found by reading: the Python and TypeScript launchers caught any error reading `fonts/groups.json`.

**Root cause.**
- `_generate_fontconfig` (`python/src/camoufox/utils.py`) and `generateFontconfig` (`typescript/src/utils.ts`) caught any error reading `fonts/groups.json` and left the scan list empty.
- An empty list fell through to `fonts/<os>/`, which a grouped bundle does not have, and then to `fonts/` itself.
- fontconfig scans recursively, so every other OS's faces became glyph-fallback candidates. That is the leak the per-OS grouping exists to prevent.

**Fix.**
- A `groups.json` that exists but cannot be read or parsed now raises, as goapi's `fontScanDirs` already did.
- An absent one still means a legacy bundle and keeps the `fonts/<os>/` fallback.

**Evidence.** `python/tests/test_fontconfig_groups.py` and the matching `typescript/tests/utils.test.ts` block:
- the corrupt-file case fails on the old code (1 failed, 2 passed in each) and passes after the fix;
- the valid-file and missing-file cases pass on both versions, as controls.

**What misled.** Nothing at runtime: a shipped bundle always has a valid `groups.json`, so no run could show the fallback.

## #211: a first run's hanging filter-list download held every page for 30 s

**Fixed by:** PR #212. **Found by:** the e2e suite on macOS (#171, #210).

**Symptom.** `test_locale_option_reaches_navigator_and_intl` (`os="windows"`,
`locale="de-DE"`) timed out on macOS CI: in run 38456928453 on main, and in 2
of 8 later dispatches of journey 2 against the same build. The `/fp` page
loaded, but its `fetch("/fp-markers.json")` did not finish within 10 s. The
response ended 32 s after the request started.

**Root cause.** On Firefox, uBlock Origin holds every request that has a tab id
while it loads its filter lists:

- `platform/common/vapi-background.js` holds `onBeforeRequest` while
  `suspendDepth !== 0`.
- `src/js/storage.js` `loadFilterLists()` calls `vAPI.net.suspend()` whenever
  `vAPI.Net.canSuspend()` is true, which it always is on Firefox.

Every Camoufox launch is a first run, and on a first run uBO auto-selects a
regional list from the UI language. For `de-DE` that is `easylistgermany`. uBO
does not bundle it, so the first `loadFilterLists()` waits for a download. When
that download hangs, every page in every context waits for uBO's
`assetFetchTimeout` (30 s), once per mirror.

**Fix.** `browser/settings/distribution/policies.json` pins the list selection
through uBO's managed storage (`3rdparty` → `toOverwrite.filterLists`) to the
ten default lists it bundles. `restoreAdminSettings()` runs before
`loadSelectedFilterLists()`, so the first load needs no network.

- **Cost:** a non-English locale loses its regional list.
- **Upkeep:** when uBO changes its defaults, update the keys from its
  `assets.json`.

The decision is `ubo-lists-pinned-to-bundled` in `ci/tribal-rules.yml`.

**Tried and failed: `suspendUntilListsAreLoaded=false`.** It lifts only the
start-up hold. `loadFilterLists()` suspends again whatever the setting says, so
with it applied the regression test still timed out at 30 s.

**Evidence.** `test_a_hanging_filter_list_download_does_not_hold_pages` (journey
3) runs behind `Proxy(hang_outside=True)`, which never answers an outside host.

| Build | Result |
|---|---|
| main's build | `Page.goto: Timeout 30000ms exceeded` (pkg and pw) |
| same build, this `policies.json` | page loaded in 0.1–0.7 s |
| `exclude_addons=[DefaultAddons.UBO]` | page loaded in 0.05 s |

**What misled the investigation.**

- **A long silence on a thread in `MOZ_LOG` is not a blocked thread.** The
  parent main thread logged nothing for 30 s. That read as a freeze, but the
  thread had no nsHttp work to log. Only the waiting channel was evidence.
- **Correlation is not cause.** The longest silences followed the Widevine
  download, and GMP looked like the cause. A single-variable run with
  `media.gmp-manager.updateEnabled=false` still stalled, and that ruled it out.
- **A setting's name is not its behaviour.** `suspendUntilListsAreLoaded` reads
  like the off switch. Reading every `suspend()` call site in uBO showed it is
  not.
- **A timing-bound reproduction needs an event, not a delay.** Locally uBO starts
  the regional download about 20 s after launch. On CI it starts within about
  2 s. The first version of the test navigated too early and passed on the
  broken build. The test now navigates once a list download is held.
- **A control must hold before and after the fix.** The first control required
  a request to an `easylist` host. The fix removes that request, so the control
  went red on the fixed build. The control now checks that some filter-list
  download is held.
