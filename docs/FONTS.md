# Bundled fonts: what ships, what is reported, how to verify

Camoufox ships its own fonts so that font enumeration and text rendering are a
property of the *claimed* OS rather than of the host. There are two halves: a
font bundle (`browser/bundle/fonts/`) and one fontconfig per OS
(`browser/bundle/fontconfig/<os>/fonts.conf`). The data the launcher draws from
(`python/src/camoufox/fonts.json`, `font-bases.json`, `font-groups.json` and
`essential-fonts.json`) is generated against that bundle and must be regenerated
with it. The marker fonts and Windows 11 marker fonts, in `markerFonts` and
`windows11MarkerFonts` of `python/src/camoufox/launcher-constants.json`, are
kept by hand and must name fonts the bundle has.

## Getting the bundle

The bundle is **a release asset, not repo content** — 1616 files, 2.6 GB
extracted, 1.13 GB as `.tar.xz`. It cannot live in git: GitHub caps a tracked
file at 100 MiB (`Apple Color Emoji.ttc` alone is 183 MiB) and an `.xz` archive
cannot be delta-compressed, so every font update would append another ~1.1 GB
blob to history forever. Release assets allow 2 GB per file, which fits the
whole bundle with no splitting and no LFS. It is the same trust model the build
already uses for the Firefox source itself.

```
make -C browser fetch-fonts     # download + verify the archive (browser/bundle/fonts-bundle-*.tar.xz)
make -C browser fonts-extract   # ...and unpack it to browser/bundle/fonts/   (gitignored)
make -C browser fonts-check     # verify the archive against the pin; non-zero if absent
make -C browser fonts-clean     # drop the extracted tree
```

`browser/scripts/data/font-bundle.json` pins the tag, asset name, size and **sha256**,
so a given commit expects one exact bundle and a truncated or substituted
download fails loudly instead of silently producing a browser that reports fonts
it cannot draw. `make fonts-extract` stamps the unpacked tree with that sha256
(`browser/bundle/fonts/.bundle-sha256`), so re-running it is free — which is what lets
`package-*` and `stage-fonts` depend on it unconditionally.

The asset is hosted by this repository, never by a fork: a build input that
lives in someone's personal account breaks the moment that account renames the
repo or deletes the release.

Publishing a new bundle: rebuild the archive, `python3 browser/scripts/fetch-fonts.py
--write-spec <archive> --tag font-bundle-vN`, then upload it under that tag.
Font-bundle tags do not match `release.yml`'s `vX.Y.Z` trigger, so they do not
start a release, and they carry no `manifest.json`, so no library pairs with them.

## The Windows font table

On Windows, DirectWrite would open and parse every bundled file in each process
of a Linux or macOS identity, about 3 s of CPU each time
([#345](https://github.com/lang315/camoufox/issues/345)). The browser builds the
same collection from `browser/scripts/data/windows-font-table.tsv` instead, which
a Windows package carries beside `camoufox.exe`. The first line holds the format's
version and the sha256 of the bundle. A `file` row holds a name and a size, a
`face` row a file, the index in it, the axis values, weight, stretch, style, and
the family and face names in every language.

The browser uses the whole table or none of it. When a file name or a size in
`fonts/` differs, or on a Windows older than 10 1709, it reads the files as
before: the same fonts, only later. `MOZ_LOG=fontlist:4` shows which, in
`CAMOU-FL bundled-fonts source=table` or `source=files why=...`.

`windows-font-names.tsv`, beside it, holds what the parent process asks about every face
when a page first asks for a font by a legacy name
([#831](https://github.com/lang315/camoufox/issues/831)). A `names` row is a file, the index
in it, and in base64 the face's own `name` table cut down to what Firefox reads there: family
names (1 and 16), and Microsoft's full and PostScript names (4 and 6). Firefox decodes it with
the code that reads the font. A `face` row is a file, the index, the axis values, and the
weight, stretch, style and PostScript name DirectWrite gives for the face. The browser finds a
font's row through `IDWriteFontList1::GetFontFaceReference`, because
`IDWriteFontFamily::GetFont` loads the font. Only the parent opens this file. It is used only
when the collection came from the first table (`bundled-fonts source=table`). The log then says
`CAMOU-FL bundled-names source=table`, or `source=files why=...` when the file is missing, is not
whole or names another bundle, and every face is read from its font file. With this file in use, a
single face it has no usable row for is read from its font file too, and `MOZ_LOG=fontinit:4`
names it: `CAMOU-FL bundled-face source=file family=... index=... why=...`.

A new font bundle needs new tables, and Windows packaging fails until they are there.
No package exists at that point to take the `fonts` folder from, so make one: put the
files of all the bundle's groups in one folder, renamed as `ascii_name` in `package.py`
does. A Firefox update does not need one: the bundle has its own `TwemojiMozilla.ttf`,
which replaces Firefox's in a Windows package.

Then, on Windows, in a Visual Studio command prompt:

```
cd browser\scripts
cl /EHsc /O2 /std:c++17 /utf-8 windows-font-table.cpp dwrite.lib
windows-font-table write C:\path\to\fonts data\windows-font-table.tsv data\windows-font-names.tsv <sha256 in data\font-bundle.json>
windows-font-table check C:\path\to\fonts data\windows-font-table.tsv data\windows-font-names.tsv
```

`verify-fonts.py` compares the tables' pins, and the first table's files, with the bundle
on every pull request. `windows-bundled-font-table.py` compares the collections and the
names, and checks that the browser took both tables. Only that guard compares the contents of
the names with the fonts, so run it on every Windows build before a release: packaging reads
the file's first line, and `ci/tests/test_windows_font_table.py` only its form.

## Layout: each face stored once

A face used by several OSes is stored **once**, in a directory named for the set
of OSes that use it. `browser/bundle/fonts/groups.json` records which groups each OS
reads.

| group | faces | read by |
|-------|------:|---------|
| `LMW` | 326 | all three |
| `LM`  |  92 | Linux + macOS |
| `LW`  |  81 | Linux + Windows |
| `MW`  |  53 | macOS + Windows |
| `L`   | 344 | Linux only |
| `M`   | 353 | macOS only |
| `W`   | 367 | Windows only |

An OS reads the four groups its letter appears in: Linux `L+LM+LMW+LW` (843
faces), macOS `LM+LMW+M+MW` (824), Windows `LMW+LW+MW+W` (827). A full copy per
OS made 41% of the first bundle byte-identical duplicates (2955 files / 3.96 GB
became 1513 / 2.16 GB).

The Linux and Windows packages ship **all seven groups**, so the fingerprint is
built from the fonts actually available. The macOS package ships every group
except `M`. A macOS identity on a Mac uses the host's own fonts and never
activates the bundle. When the bundle is activated, a second copy of the San
Francisco faces under the system font's names makes CoreText draw the system
UI font with the wrong glyphs (#259, `macos-package-ships-no-macos-only-fonts`).
What differs is how the groups are gated:

- **Linux packages** keep the group subdirectories and `groups.json`.
  `utils._generate_fontconfig` reads it at launch and hands fontconfig one
  `<dir>` per group the claimed OS reads. The parent is never named, because
  fontconfig scans `<dir>` **recursively** — naming it would put every other
  OS's faces on the search path.
  The browser holds the same line: `gfxFcPlatformFontList::ActivateBundledFonts`
  (`font-hijacker.patch`) adds only the files directly in
  `fonts/`, Firefox's own, and never the directory. Upstream added the directory
  as an application font directory, which put every group on the search path
  past this conf (#329). A raw launch of the Linux binary with no
  `FONTCONFIG_FILE` therefore measures the host's fonts, not the bundle's; a
  harness that reads fonts takes the conf from `utils._generate_fontconfig`.
- **macOS and Windows packages** flatten the groups into one directory: CoreText
  and DirectWrite activate a single directory and cannot read subfolders. There
  is no directory gate on those hosts; the allowlist in
  `browser/patches/font-hijacker.patch` is what restricts a lookup. Basenames therefore
  must not collide within a package's group set, which `verify-fonts.py` checks.
- **A launch without the launcher's config gets the host's fonts.** It claims
  no OS, so it is the host's. On Linux, fontconfig uses the host's own
  configuration, and `font-hijacker.patch` adds only the files directly in
  `fonts/` (Firefox's `TwemojiMozilla.ttf`), never the group subdirectories. On
  Windows it activates only `TwemojiMozilla.ttf` from the flat directory. On
  macOS it activates nothing, as with a macOS identity: stock Firefox bundles no
  font there (`browser/fonts/moz.build` ships Twemoji on Windows and GTK only).
  Before #513, Windows and macOS activated every set in a bare launch.
  `browser/tests/playwright/patches/bare-launch-host-fonts.py` checks it.
- **On a macOS host, a file holding a hidden system face (a PostScript name
  starting with `.`) is never activated.** WebRender loads those by name and gets
  the host's copy, so the UI drew wrong glyphs (#918). Check it on a Mac with
  `browser/scripts/check-macos-hidden-fonts.py`.
- **On a macOS host the GPU process registers the bundle too.** WebRender
  rasterizes there, and it looks a font up by PostScript name and file path in a
  process that has no font list. A process that never registered the files gets
  another font back, and the bundled font's glyph ids were drawn with its
  outlines (#356). `GPUParent::RecvInit` calls the same gate and loop as the
  font list (`CoreTextFontList::ShouldActivateBundledFonts` and
  `ActivateBundledFonts`, `font-hijacker.patch`). Only the real window shows a
  failure: `Page.screenshot` and the screencast bypass WebRender.

This replaced the 455 `<glob>` duplicate-face rejects the Windows fontconfig used
to carry. They were redundant under grouping and also unsound: 114 bundled
filenames contain `[ ]` (e.g. `ReemKufi[wght].ttf`), which fontconfig parses as a
character class, so those rejects silently matched nothing.

## The two invariants

**1. Everything reported must be renderable.** Every family the launcher may
report for an OS must be one the packaged browser can draw under that OS's
bundled fontconfig. `font-hijacker.patch` prunes lookups by family name *after*
fontconfig substitution, so a reported name fontconfig cannot resolve measures
as the fallback — a **reverse leak**. The old `fonts.json[mac]` carried 70 such
names (Hiragino etc.); the current lists carry none.

**2. Nothing outside an OS's groups may be reachable.** The converse, and the
one the group layout exists to enforce: a Windows identity must not be able to
render a macOS-only face, or an emoji/CJK glyph can fall back to Segoe UI Emoji
or PingFang on a machine claiming Linux. No reported name reveals this, and no
draw test can see it — it is checked directly, by asking fontconfig for every
file it can reach under each OS's conf and requiring all of them to sit inside
that OS's own groups (828 / 825 / 844 faces, including browser-shipped
`TwemojiMozilla.ttf`).

The reverse direction of invariant 1 is deliberately loose: an OS renders more
families than it ever reports (536 published vs 335 reported on Windows, 1055 vs
538 on macOS, 653 vs 358 on Linux; `gen-fonts-json.py --dump-union` lists the
gap). Those are names a real OS never presents as a family — weight-variant
subfamilies DirectWrite folds into their parent ("Barlow Black"), the bare
`Sitka` / `Segoe UI Variable` umbrella names, and CJK families a stock install
does not report. They stay renderable but unreported.

## How `fonts.json` is derived (`browser/scripts/gen-fonts-json.py`)

```
reportable[os] = fc-scan(the groups <os> reads)          families fontconfig publishes
               + SCAN_FAMILIES                           Sitka * / Segoe UI Variable * (scan-time matches)
               + ALIASES                                 names fonts.conf rewrites to a bundled target
               + SHIPPED_BY_BROWSER                      Twemoji Mozilla (from the Firefox build)
               ∩ names(browser/scripts/data/font-manifests.json) bases + additions + marker fonts for that OS
               + ALIASES, REPORTABLE_EXTRA               forced in
```

Namespace matters here and is easy to get wrong: Windows and macOS enumerate the
**legacy family** (nameID 1), while Linux enumerates through **fontconfig**.
`system_profiler` and WPF report *typographic* families (nameID 16), a different
namespace — a list gathered that way will disagree with what a browser sees.

`--print-bases` prints the OS base lists intersected with the result and writes
them to `essential-fonts.json`. Each OS's list there is the
**intersection** of an OS's bases, never a superset: a name present in only one
version's base must not be forced onto every identity, or that version's base
becomes a no-op.

Regenerate together whenever the bundle changes:

```
python3 browser/scripts/gen-font-groups.py          # font-groups.json + font-bases.json
python3 browser/scripts/gen-fonts-json.py           # fonts.json
python3 browser/scripts/gen-fonts-json.py --print-bases   # essential-fonts.json
python3 browser/scripts/verify-fonts.py             # must pass before committing
```

Deliberate choices:

- **Windows aliases are unconditional and always reported.** The 13
  GDI-substitution / Light-Semilight rules (`Courier -> Courier New`,
  `Helvetica -> Arial`, `Calibri Light -> Calibri`, ...) are unconditional in
  `browser/bundle/fontconfig/windows/fonts.conf` because there is no per-launch
  fontconfig hook, and the names are in `essential-fonts.json`'s Windows list. That matches
  reality: every Windows install resolves all of them.
- **macOS TTC weight names are reported.** The confs rewrite `American
  Typewriter Semibold`, `Futura Bold`, `STIX Two Math Regular`, ... to their base
  family. A real Mac registers those as families but `fc-scan` cannot see them,
  so the ones whose target is bundled are forced in.
- **An alias name is essential only where its target is in every base.** A
  name fonts.conf rewrites renders only through its target, so it joins a base
  only with it. On Linux, `Calibri` and `Cambria` resolve to Carlito and
  Caladea, which come with LibreOffice (the `libreoffice` addition) and are in
  neither Ubuntu base: a draw without that bundle does not have them, as a
  stock Ubuntu without it does not. Every Linux identity used to claim both,
  and they rendered only because the bundled-font activation leaked Windows'
  own Calibri and Cambria to every OS. macOS's `Noto Sans Canadian Aboriginal
  Regular` left the floor for the same reason (its family is not in every
  macOS base).
- **`Twemoji Mozilla` is reportable on Linux** (a CreepJS Linux marker, and
  Firefox exposes its bundled font to content). Not reported on macOS.
- One name renders for every Linux identity but is not always reported
  (`Noto Sans Canadian Aboriginal Regular`) because a real Ubuntu does not report
  it. `verify-fonts.py` warns rather than fails.

## The per-launch draw (`fingerprints._generate_random_font_subset`)

Modelled on how real machines actually differ: one OS-version base, always whole,
plus independent per-unit draws. Not a uniform percentage of a pool.

1. **One base, drawn by weight, always complete.** A real machine has all of its
   OS defaults, so a base is never sampled.

   | OS | bases (weight / families) |
   |----|---------------------------|
   | Windows | `win11` 1.00 / 125 |
   | macOS | `sonoma` 0.20 / 499 · `tahoe26` 0.65 / 364 · `macos27` 0.15 / 361 |
   | Linux | `ubuntu2404` 0.45 / 257 · `ubuntu2604` 0.55 / 266 |

   Windows 10 was dropped entirely. macOS 27 differs from 26.6.2 by only three
   families and is identified by the *absence* of `Noto Sans Brahmi` /
   `Noto Sans CanAborig`.

2. **The essential floor** (`essential-fonts.json`: 125 / 368 / 272) — the
   intersection of that OS's bases, so it holds whichever base was drawn.

3. **Per-unit Bernoulli draws, per OS.** Each addition is one independent
   decision at its own measured probability. `kind: bundle` is atomic — it
   installs whole or not at all. `kind: alacarte` is piecemeal: on a hit, a
   size is drawn from its `sizes` distribution and that many families are taken.
   `requiresLocale` gates a unit on the identity's locale (e.g. `cjk-tc` on
   `zh-TW`).

   | unit | kind | Windows | macOS | Linux |
   |------|------|--------:|------:|------:|
   | `office` | bundle | 0.501 | — | — |
   | `apple-optional` | bundle | — | 0.818 | — |
   | `hololens` | bundle | 0.289 | — | — |
   | `distro-i18n` | bundle | — | — | 0.372 |
   | `libreoffice` | bundle | 0.075 | — | 0.112 |
   | `pan-euro` | bundle | 0.024 | — | — |
   | `cascadia` | bundle | 0.100 | 0.060 | 0.080 |
   | `meslo` | bundle | 0.040 | 0.040 | 0.060 |
   | `cjk-tc` | bundle (`zh-TW`) | 0.900 | — | — |
   | `dev` | à la carte | 0.017 | 0.070 | 0.174 |
   | `web` | à la carte | 0.158 | 0.270 | 0.195 |

   The Windows rates of `office`, `hololens`, `libreoffice`, `pan-euro`, `dev` and `web` are
   measured from the pinned fpgen model by `browser/scripts/measure-font-units.py` (8000 seeded
   draws; a unit is counted by the fonts only it carries; a bundle counts when half of its probed
   fonts show (a bundle installs whole, so a few of its fonts alone point at other software: one
   font reads `office` 0.626, a quarter to a half of them 0.503, and a one-font threshold on
   `libreoffice` reads 0.163 against 0.073 to 0.088 from a quarter up); an à-la-carte rate is corrected for the fonts the model never probes). Each carries
   the model's tag in the manifest, and `ci/tests/test_font_units.py` fails when the model is
   bumped and the rates are not re-measured. `meslo` and `cascadia` have no font the model probes,
   and `cjk-tc` is conditional on a locale the samples do not carry, so they keep their rates.
   The macOS and Linux columns are not re-measured. A Windows machine with only some of a bundle's
   fonts is not drawn: 12% of the model's samples show one to a quarter of Office's fonts. Units are drawn
   independently; the model pairs `web` with `dev` 4.2 times as often as independence would.

   `apple-optional` is one atomic unit rather than base because Apple ships those
   57 faces as optional Font Book downloads, and the fpgen corpus puts all of
   them on exactly 81.8% of Macs.

4. **Marker fonts** appended if missing (`_ensure_marker_fonts`).

Resulting list sizes over 20 draws (seeds 0 to 19): 125–282 of 335 (Windows),
368–492 of 538 (macOS), 276–310 of 358 (Linux).

For a **native** identity — the host's own OS — on macOS and Windows the draw
claims the OS base only, because the real system fonts are the right ones there
and `font-hijacker.patch` does not activate the bundle. On a Windows host the
Win11 marker families are *subtracted* when the host cannot render them, rather
than added when it can; claiming a marker the host lacks is the leak.

`python/tests/test_font_distribution.py` covers this: base
completeness and weights, per-unit probability, bundle atomicity, à-la-carte
sizing, locale gating, determinism, renderable-only, and that the draw actually
varies (distinct lists, no single list dominating). Tolerances are binomial, at
5σ, so they fail on a real shift rather than on noise.

## fontconfig parity

Linux: generics resolve as a stock Ubuntu does (`sans-serif` → Noto Sans,
`serif` → Noto Serif, `monospace` → DejaVu Sans Mono, `cursive` → Z003),
`hintstyle` is `hintslight`, and the stock metric aliases (30-metric-aliases),
49-sansserif, urw-base35 and the non-Latin rule files are merged in stock
`conf.d` order. Windows: `sans-serif` → Arial, `serif` → Times New Roman,
`monospace` → Consolas, `cursive` → Comic Sans MS, plus `MS Shell Dlg 2 ->
Tahoma`, the `Sitka` / `Segoe UI Variable` scan-time instance families and the
alias block above. macOS: Helvetica / Times / Menlo / Apple Chancery / Zapfino.
`system-ui` is left to Gecko, which resolves it itself. The
`<dir prefix="cwd">fonts</dir>` line that `utils.py` rewrites is kept in all
three — `verify-fonts.py` fails if it is missing.

## Verifying

```
python3 browser/scripts/verify-fonts.py          # full: builds a fontconfig cache over the bundle, minutes on first run
python3 browser/scripts/verify-fonts.py --quick  # constants, draws and layout only
cd python && python3 -m pytest -q -k "font or humanize or launch_environment"
```

The full run checks, per OS: `fonts.json[os]` ⊆ what `fc-list` publishes (aliases
resolved via `fc-match`), no file reachable outside that OS's groups, generics
resolve to a reportable family, an unknown family resolves to the default sans,
essential / variant / marker ⊆ `fonts.json`, every OS version that reports an
alias's target reports the alias, 20 draws stay
inside `fonts.json`, each face stored exactly once, no subfolders, no
basename collisions within a package's group set, and `windows-font-table.tsv`
names exactly the bundle's files, with their sizes, and both Windows tables are for the
pinned bundle. The
release runs the full check; every pull request runs `--quick` on the fonts its build carries.

## Known residue

- **The Linux base over-claims against the recorded corpus.** A draw reports a
  median ~287 families where real Linux machines in the corpus report ~100. The
  cause is that the bundle ships fontconfig's `30-metric-aliases`, so
  Arial/Times/Courier always resolve and must therefore always be reported.
  Closing it needs either distro base variants or a change to which aliases ship.
- **The macOS base weights (0.20 / 0.65 / 0.15) are estimates.** There is no
  version-share data source behind them, unlike the addition probabilities,
  which are measured. Sonoma's base is inherited and not re-verifiable on
  current hardware.
- **Nothing has been checked in a running browser.** Both invariants above are
  verified at the fontconfig layer, which is the gate on Linux packages. On
  macOS and Windows hosts the gate is the allowlist patch instead, and that has
  not been exercised against the flattened group layout.
