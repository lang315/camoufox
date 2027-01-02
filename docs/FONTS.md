# Bundled fonts: what ships, what is reported, how to verify

Camoufox ships its own fonts so that font enumeration and text rendering are a
property of the *claimed* OS rather than of the host. There are two halves: a
font bundle (`browser/bundle/fonts/`) and one fontconfig per OS
(`browser/bundle/fontconfig/<os>/fonts.conf`). The data the launcher draws from
(`python/src/camoufox/font-lists.json`, `fonts.json` and `essential-fonts.json`)
is generated against that bundle and must be regenerated with it. The Windows 11
fonts, in `windows11MarkerFonts` of `python/src/camoufox/launcher-constants.json`,
are kept by hand and must name fonts the bundle has.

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

Two claimed names of macOS are in no font file: `PingFang MO`, which draws `PingFang HK`, and
`Osaka-Mono`, one face of Osaka. On Linux rules of `browser/bundle/fontconfig/macos/fonts.conf` make
them. On Windows `gfxDWriteFontList::ReadFaceNamesForFamily` (`font-hijacker.patch`) adds them to the
families DirectWrite calls `PingFang HK` and `Osaka Mono` (#905). A new name that only that conf makes
needs a line there too; `claimed-names-draw.py` fails on Windows without it.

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

## How the font data is derived (`browser/scripts/gen-fonts-json.py`)

```
font-lists.json[os]   = the whole Firefox font lists BrowserForge 2.0.1 records for <os>, with their
                        weights, less every list that is not drawable (below)
fonts.json[os]        = every name of font-lists.json
                      + names(browser/scripts/data/font-manifests.json) OS-version bases ∩ what renders
                      + ALIASES, REPORTABLE_EXTRA
essential-fonts.json  = the families every OS-version base has, and the aliases of those families

what renders          = fc-scan(the groups <os> reads)   families fontconfig publishes
                      + SCAN_FAMILIES                    Sitka * / Segoe UI Variable * (scan-time matches)
                      + SHIPPED_BY_BROWSER               Twemoji Mozilla (from the Firefox build)
```

Namespace matters here and is easy to get wrong: Windows and macOS enumerate the
**legacy family** (nameID 1), while Linux enumerates through **fontconfig**.
`system_profiler` and WPF report *typographic* families (nameID 16), a different
namespace — a list gathered that way will disagree with what a browser sees.

BrowserForge (Apache-2.0) is an input of the generator only. No launcher depends
on it. Version 2.1.0 returns no font lists, so the generator refuses any version
but 2.0.1.

Regenerate whenever the bundle, a fonts.conf or the manifest changes:

```
pip install browserforge==2.0.1
python3 browser/scripts/gen-fonts-json.py       # the three files
cp python/src/camoufox/{font-lists,essential-fonts}.json goapi/pkg/fingerprint/data/
python3 browser/scripts/verify-fonts.py         # must pass before committing
```

After a change to the Linux names or `fontconfig/linux/fonts.conf`, also run
`browser/scripts/gen-font-aliases.py` on Linux (`docs/fonts-gating.md`).

Deliberate choices:

- **An alias renders only for an identity whose list has it.** The confs rewrite
  names with no file of their own to a bundled family (`Courier -> Courier New`,
  `Calibri Light -> Calibri`, `Futura Bold -> Futura`, `Arial -> Liberation Sans`
  on Linux). The browser asks the identity's list about the name first
  (`font-substitutes-gate.patch`). Two kinds of name are let through although no
  recorded list has them. For a context that claims Windows, 21 names its registry
  substitutes, which stock Windows Firefox answers for a page: `MS Shell Dlg 2`, the
  font of buttons and fields, is Tahoma there, and `Arial CE` is Arial. And, for one that claims Linux, seven quoted
  generics (`"monospace"`) and 28 aliases such as `ITC Bookman`, which stock Firefox
  on Ubuntu draws ([fonts-gating.md](fonts-gating.md)).
- **Eight CJK aliases on Linux do as Ubuntu does.** `MS Gothic`, `MS PGothic`,
  `MS UI Gothic`, `Meiryo UI`, `Microsoft YaHei`, `微软雅黑`, `ＭＳ ゴシック` and
  `ＭＳ Ｐゴシック` each name the one bundled family Ubuntu draws them with. The fact
  is from its `language-selector-common` 0.225, whose GPL-2+ rules are not copied.
  The commonest Ubuntu list names all eight. That package also aliases nine more names that
  BrowserForge's lists of other machines show (`AppleGothic`, `Malgun Gothic`,
  `맑은 고딕`, `Microsoft JhengHei`, `微軟正黑體`, `SimSun`, `宋体`, `NSimSun`,
  `新宋体`). No list with the eight reports them, although it has their targets,
  and we do not know why. They are left out.
- **macOS TTC weight names are reported.** The confs rewrite `American
  Typewriter Semibold`, `Futura Bold`, `STIX Two Math Regular`, ... to their base
  family. A real Mac registers those as families but `fc-scan` cannot see them.
- **`Twemoji Mozilla` is reportable on Linux** (Firefox exposes its bundled font to
  content). Not reported on macOS.

## The per-launch draw (`fingerprints._generate_random_font_subset`)

An identity claims **one whole recorded list**, drawn by its weight and never
changed. A list put together from parts, a base plus independent additions, is a
combination no real machine may have, and a page that compares an identity's fonts
with recorded ones can tell: 0 of 500 draws per OS equalled a recorded list before
(#790), and all 500 do now.

| OS | recorded lists | kept | share of the recorded weight | families per list |
|----|---------------:|-----:|-----------------------------:|------------------:|
| Windows | 55 | 54 | 98.9% | 81–282 |
| macOS | 12 | 10 | 96.1% | 415–533 |
| Linux | 67 | 17 | 70.7% | 243–288 |

A list is left out when it names a family the bundle does not render, when it
claims an alias but none of the families that would draw it, when it has no text
family at all (one Linux list is `Twemoji Mozilla` alone), or when it is a Linux list
without `Ubuntu`. The alias rule alone drops
16 Linux lists: 11 claim `Palatino`, `Helvetica Narrow` or `Calibri`, and 5 claim
`Courier`, without the family Ubuntu's fontconfig draws it with. Claiming the name
would report a font that measures as the fallback.

- **A Linux list needs `Ubuntu`**, because `font: caption` and `system-ui` answer it
  for a Linux identity whose list has no `Ubuntu Sans`
  (`linux-interface-font-follows-the-list` in `ci/tribal-rules.yml`): a page would see a system font that
  measures as missing. This drops 32 more lists, from 90.3% of the weight to 70.7%.
  It is one line in the generator (`SYSTEM_FONT`).
- **Linux weights are those of Ubuntu's user agents**, because a drawn Linux
  identity presents Ubuntu's Firefox. They are concentrated: two lists are 87.9% of
  the draws. An identity with a
  caller's own Linux user agent draws from the same weights.
- **Linux voices follow the list.** Each Linux list carries the Ubuntu release its
  families show (`release`), and the identity has that release's voices. The second
  commonest list (254 families) has no `Ubuntu Sans`, so it looks older than 24.04,
  the oldest release we have voices for, and gets 24.04's.
- **Windows scrollbars follow the list.** One with a Windows 11 font
  (`windows11MarkerFonts`) has overlay scrollbars, 83.5% of the draws; the others
  have classic ones. 15.6% (three lists) have `Sans Serif Collection` but no `Segoe
  UI Variable`, and reading them as Windows 11 is an inference
  (`font-lists-are-recorded-whole` in `ci/tribal-rules.yml`).

For a **native** identity — the host's own OS — on macOS and Windows the draw
claims `essential-fonts.json` instead, because the real system fonts are the right
ones there and `font-hijacker.patch` does not activate the bundle: a recorded list
names families the host may lack. On a Windows host the Windows 11 families are
*subtracted* when the host cannot render them; claiming one the host lacks is the
leak.

`python/tests/test_font_distribution.py` covers the draw, and its siblings in
`typescript/tests/fingerprints.test.ts` and `goapi/pkg/fingerprint` do for the
other launchers: every draw is a recorded list, each at its weight (binomial, at
5σ), and the Linux voices are the drawn list's release.
`ci/tests/test_font_data_matches_manifest.py` checks the data itself.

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

The launchers also give each claimed OS a font cache of its own,
`~/.cache/fontconfig/<os>`. fontconfig keys a cache by the font directory, and
what a conf's `scan` rules add to a family is stored in it, so one cache for all
three let a Linux identity remove names from a later macOS one (#914).

## Verifying

```
python3 browser/scripts/verify-fonts.py          # full: builds a fontconfig cache over the bundle, minutes on first run
python3 browser/scripts/verify-fonts.py --quick  # constants, draws and layout only
cd python && python3 -m pytest -q -k "font or humanize or launch_environment"
```

The full run checks, per OS: `fonts.json[os]` ⊆ what `fc-list` publishes (aliases
resolved via `fc-match`), no file reachable outside that OS's groups, generics
resolve to a reportable family, an unknown family resolves to the default sans,
essential / variant ⊆ `fonts.json`, every list of `font-lists.json` and 20 draws
stay inside `fonts.json`, each face stored exactly once, no subfolders, no
basename collisions within a package's group set, and `windows-font-table.tsv`
names exactly the bundle's files, with their sizes, and both Windows tables are for the
pinned bundle. The
release runs the full check; every pull request runs `--quick` on the fonts its build carries.

## Known residue

- **Some recorded lists are not drawable.** The bundle cannot render `ZWAdobeF`
  (Windows), `BIZ UDGothic` and `BIZ UDMincho` (macOS), or a tail of families that
  single Linux machines report. Those lists are never drawn, so identities
  under-represent them.
- **Nothing has been checked in a running browser.** Both invariants above are
  verified at the fontconfig layer, which is the gate on Linux packages. On
  macOS and Windows hosts the gate is the allowlist patch instead, and that has
  not been exercised against the flattened group layout.
