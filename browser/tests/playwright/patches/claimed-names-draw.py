"""
Every font name an identity claims draws, the first time a page asks for it (#903).

A claimed name that draws nothing is a tell: the list says the machine has the font, and
the page sees it does not. On a Windows host, non-ASCII names broke (lowercased byte by
byte in code page 1252), and a one-word legacy name asked before any other family with a
space in its name missed until the browser had read the other family names.

A name draws when 40 spaces in it are as wide with monospace behind it as with serif:
every font has a space, and the two fallbacks give it different widths. A name that
resolves to nothing takes the fallback's.

Arms, per OS identity:
  - the fewest recorded lists of font-lists.json that hold every recorded name (the other
    lists repeat those names), each asked in list order by a fresh launch;
  - a fresh launch per name of ASKED_FIRST, which asks for that name before any other;
  - a name no one has misses.

An identity of a Windows host's own OS draws the host's fonts, not a bundle: a server
runner lacks fonts a desktop has, so there only the names that differ from their lookup
key by non-ASCII text are judged when the runner has the family, and the rest is printed.

    python browser/tests/playwright/patches/claimed-names-draw.py
"""

import asyncio
import json
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from helpers import check, drawable, launch_kwargs  # noqa: E402

CAMOUFOX = Path(__file__).resolve().parents[4] / "python" / "src" / "camoufox"
HOST = {"linux": "linux", "win32": "windows", "darwin": "macos"}[sys.platform]
ASKED_FIRST = {"macos": ["Phosphate", "NanumGothic"]}
NOBODY = "No Such Family"
MISSES = """names => {
  const s = document.body.appendChild(document.createElement("span"));
  s.style.cssText = "white-space:pre;font-size:100px";
  s.textContent = " ".repeat(40);
  const w = f => { s.style.fontFamily = f; return s.getBoundingClientRect().width; };
  return names.filter(n => w(`"${n}", monospace`) !== w(`"${n}", serif`));
}"""


def covering(lists):
    """The fewest of `lists`, greedily, that together hold every name in them."""
    left = {n for f in lists for n in f}
    while left:
        best = max(lists, key=lambda f: len(left & set(f)))
        yield best
        left -= set(best)


async def misses(os_name, fonts, names):
    from camoufox.async_api import AsyncCamoufox

    async with AsyncCamoufox(**launch_kwargs(os=os_name, config={"fonts": fonts}, i_know_what_im_doing=True)) as browser:
        page = await browser.new_page()
        await page.set_content("<!doctype html><body></body>")
        return await page.evaluate(MISSES, names)


async def main() -> int:
    recorded = json.loads((CAMOUFOX / "font-lists.json").read_text(encoding="utf-8"))
    failures = []
    for os_name in drawable(["windows", "macos", "linux"]):
        lists = [e["fonts"] for e in recorded[{"windows": "win", "macos": "mac", "linux": "lin"}[os_name]]]
        for i, fonts in enumerate(covering(lists)):
            missed = await misses(os_name, fonts, [*fonts, NOBODY])
            check(failures, f"{os_name} cover {i}: the name no one has misses", NOBODY in missed, True)
            missed = [n for n in missed if n != NOBODY]
            label = f"{os_name} cover {i} ({len(fonts)} names): claimed names that do not draw"
            if os_name == HOST == "windows":
                print(f"    {label}, this host's own OS: {len(missed)}: {json.dumps(missed, ensure_ascii=False)}")
            else:
                check(failures, label, missed, [])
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
