"""
Every font name an identity claims draws, the first time a page asks for it (#903).

A claimed name that draws nothing is a tell: the list says the machine has the font, and
the page sees it does not. On a Windows host, non-ASCII names broke (lowercased byte by
byte in code page 1252), and a one-word legacy name asked before any other family with a
space in its name missed until the browser had read the other family names.

A name draws when 40 spaces, 40 of "#" or 40 of "0" are as wide in it with monospace behind it
as with serif: the two fallbacks give both different widths, and a name that resolves to
nothing takes the fallback's. Twemoji Mozilla has no space, so "#" is for it, and the
symbol font Marlett is told apart by "0".

Arms, per OS identity:
  - the fewest recorded lists of font-lists.json that hold every recorded name (the other
    lists repeat those names), each asked in list order by a fresh launch;
  - a fresh launch per name of ASKED_FIRST, which asks for that name before any other;
  - a name no one has misses, and so does Twemoji Mozilla left out of the claimed list;
  - the second name of each ONE_FAMILY pair measures as the first does, and a FIXED_PITCH name
    draws "i" as wide as "M".

An identity of a Windows host's own OS draws the host's fonts, not a bundle, and a
server runner lacks fonts a desktop has. There a name is judged only when DirectWrite on
the runner has it, as a family name in any language or as a Win32 family name. Such a
launch reads the other family names later, as stock Firefox on the runner does (a legacy
name such as "Segoe UI Light" misses the first script and draws 2 s on), so there the
list is asked again until the runner's names draw or SETTLE seconds pass.

    python browser/tests/playwright/patches/claimed-names-draw.py
"""

import asyncio
import json
import subprocess
import sys
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from helpers import check, drawable, launch_kwargs  # noqa: E402

CAMOUFOX = Path(__file__).resolve().parents[4] / "python" / "src" / "camoufox"
HOST = {"linux": "linux", "win32": "windows", "darwin": "macos"}[sys.platform]
ASKED_FIRST = {"macos": ["Phosphate", "NanumGothic"]}
NOBODY = "No Such Family"
# Its cmap holds NUL, CR and U+11FC0 up, and fallback draws those from the same family, so no
# page can tell whether the name resolved.
UNTELLABLE = "Noto Sans Tamil Supplement"
SETTLE = 30  # seconds
# Localized names of these families: the families are the control in the same reading.
ASCII_FAMILIES = ["Microsoft JhengHei", "PMingLiU-ExtB"]
# Two names of one family. The Korean one is also in its font file for a "." family with other line
# metrics. No file holds "PingFang MO": the macOS fonts.conf makes it, and the browser on Windows (#905).
ONE_FAMILY = {"macos": [["Apple SD Gothic Neo", "Apple SD \uc0b0\ub3cc\uace0\ub515 Neo"],
                        ["PingFang HK", "PingFang MO"]]}
# Made like "PingFang MO". The face of Osaka that it names has one width, and Osaka's other face has not.
FIXED_PITCH = {"macos": ["Osaka-Mono"]}
MEASURE = """name => {
  const s = document.body.appendChild(document.createElement("span"));
  s.style.cssText = "white-space:pre;font-size:100px";
  s.style.fontFamily = `"${name}", monospace`;
  const c = document.createElement("canvas").getContext("2d");
  c.font = `100px "${name}", monospace`;
  return ["The quick brown fox 0123456789", "\\ub2e4\\ub78c\\uc950 \\ud5cc \\uccc7\\ubc14\\ud034"].map(t => {
    s.textContent = t;
    const r = s.getBoundingClientRect(), m = c.measureText(t);
    return [r.width, r.height, m.width, m.fontBoundingBoxAscent, m.fontBoundingBoxDescent];
  });
}"""
PITCH = """name => {
  const c = document.createElement("canvas").getContext("2d");
  c.font = `100px "${name}", serif`;
  return ["i", "M"].map(t => c.measureText(t).width);
}"""
MISSES = """names => {
  const s = document.body.appendChild(document.createElement("span"));
  s.style.cssText = "white-space:pre;font-size:100px";
  const w = (f, c) => { s.style.fontFamily = f; s.textContent = c.repeat(40); return s.getBoundingClientRect().width; };
  return names.filter(n => [" ", "#", "0"].every(c => w(`"${n}", monospace`, c) !== w(`"${n}", serif`, c)));
}"""
# WPF reads DirectWrite: every family name in every language, and the Win32 names, which hold the legacy ones.
HOST_NAMES = """[Console]::OutputEncoding = [Text.Encoding]::UTF8
Add-Type -AssemblyName PresentationCore
foreach ($f in [Windows.Media.Fonts]::SystemFontFamilies) {
  $f.FamilyNames.Values
  foreach ($t in $f.GetTypefaces()) {
    $g = $null
    if ($t.TryGetGlyphTypeface([ref]$g)) { $g.FamilyNames.Values; $g.Win32FamilyNames.Values }
  }
}"""


def host_names():
    """The runner's family names, lowercased."""
    out = subprocess.run(["powershell", "-NoProfile", "-Command", HOST_NAMES], capture_output=True,
                         encoding="utf-8", check=True).stdout
    names = {line.strip().lower() for line in out.splitlines() if line.strip()}
    if "arial" not in names:
        raise SystemExit(f"DirectWrite listed no Arial among {len(names)} names")
    return names


def covering(lists):
    """The fewest of `lists`, greedily, that together hold every name in them."""
    left = {n for f in lists for n in f}
    while left:
        best = max(lists, key=lambda f: len(left & set(f)))
        yield best
        left -= set(best)


async def misses(os_name, fonts, names, settle=frozenset()):
    """The names that miss; asked again while one of `settle` does."""
    from camoufox.async_api import AsyncCamoufox

    async with AsyncCamoufox(**launch_kwargs(os=os_name, config={"fonts": fonts}, i_know_what_im_doing=True)) as browser:
        page = await browser.new_page()
        await page.set_content("<!doctype html><body></body>")
        deadline = time.monotonic() + SETTLE
        while True:
            missed = await page.evaluate(MISSES, names)
            if not settle.intersection(n.lower() for n in missed) or time.monotonic() > deadline:
                return missed
            await page.wait_for_timeout(250)


async def measures(os_name, fonts, names, script=MEASURE):
    """Each name's sizes, all read by one launch."""
    from camoufox.async_api import AsyncCamoufox

    async with AsyncCamoufox(**launch_kwargs(os=os_name, config={"fonts": fonts}, i_know_what_im_doing=True)) as browser:
        page = await browser.new_page()
        await page.set_content("<!doctype html><body></body>")
        return [await page.evaluate(script, name) for name in names]


async def main() -> int:
    recorded = json.loads((CAMOUFOX / "font-lists.json").read_text(encoding="utf-8"))
    failures = []
    # Linux first: its fontconfig cache once left the names only the macOS conf makes out of the macOS arms (#914).
    for os_name in drawable(["linux", "windows", "macos"]):
        lists = [e["fonts"] for e in recorded[{"windows": "win", "macos": "mac", "linux": "lin"}[os_name]]]
        for i, fonts in enumerate(covering(lists)):
            native = os_name == HOST == "windows"
            host = host_names() if native else frozenset()
            missed = await misses(os_name, fonts, [*(n for n in fonts if n != UNTELLABLE), NOBODY], host)
            check(failures, f"{os_name} cover {i}: the name no one has misses", NOBODY in missed, True)
            missed = [n for n in missed if n != NOBODY]
            label = f"{os_name} cover {i} ({len(fonts)} names): claimed names that do not draw"
            if native:
                absent = [n for n in missed if n.lower() not in host]
                print(f"    {label}, not on this host: {len(absent)}: {json.dumps(absent, ensure_ascii=False)}")
                present = [n for n in missed if n.lower() in host]
                check(failures, f"{label}, which this host has", present, [])
                check(failures, f"{os_name} cover {i}: the ASCII families of the localized names that do not draw",
                      [n for n in ASCII_FAMILIES if n in missed], [])
            else:
                check(failures, label, sorted(missed), [])
        if os_name == "linux":
            fonts = [n for n in next(f for f in lists if "Twemoji Mozilla" in f) if n != "Twemoji Mozilla"]
            check(failures, "linux: Twemoji Mozilla, left out of the list, misses",
                  await misses(os_name, fonts, ["Twemoji Mozilla"]), ["Twemoji Mozilla"])
        for names in ONE_FAMILY.get(os_name, []):
            family, other = await measures(os_name, next(f for f in lists if set(names) <= set(f)), names)
            check(failures, f"{os_name}: {names[1]!r} measures as {names[0]!r} does", other, family)
        for name in FIXED_PITCH.get(os_name, []):
            [[narrow, wide]] = await measures(os_name, next(f for f in lists if name in f), [name], PITCH)
            check(failures, f"{os_name}: the width of \"M\" in {name!r}, as of \"i\"", wide, narrow)
        for name in ASKED_FIRST.get(os_name, []):
            fonts = next(f for f in lists if name in f)
            check(failures, f"{os_name}: {name!r} asked first misses", await misses(os_name, fonts, [name]), [])
    if failures:
        print(f"FAIL: {len(failures)} checks: {failures}")
        return 1
    print("PASS: every recorded name an identity claims draws")
    return 0


if __name__ == "__main__":
    sys.stdout.reconfigure(encoding="utf-8")
    sys.exit(asyncio.run(main()))
