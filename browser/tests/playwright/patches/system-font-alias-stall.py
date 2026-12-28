"""
Verify no macOS font list makes font fallback pay for one face many times.

A list in font-lists.json is the family names the browser claims. Several
names can name the same physical face -- macOS exposes its UI font under a
localized name per language, and all of them live in that font's `name` table --
and the masked font list hands each one to the browser as a family of its own.

Font fallback walks that list once per codepoint the page's own fonts do not
cover, and each name of the system face costs a load and scan of that ~1 MB
face (42__SFNS.ttf), which covers no emoji. The sonoma base named it 30 times,
against once in tahoe26 and macos27, so the reflow that follows the background
cmap load on an emoji page held the content process for about 20 s instead of
under one (daijro/camoufox#832). The stall is also a tell in itself: no stock
Firefox freezes on an emoji page, and a script can time it.

The page lays out a line of emoji and a sentinel in a script that only a claimed
Noto family covers, then runs a 50 ms timer and keeps its longest interval: the
time the content process gave the page nothing. That includes the first forced
layout, because a build that resolves fallback while it lays the page out
(this fork's) pays the whole cost there, before any timer runs. The sentinel
is resolved when its width equals that of the same text set in the Noto family
by name, which is the end of the reflow on a build that defers it, so the page
reports then. The verdict is a ratio against a control launch that claims the
system face exactly once, so it reads how many times a base pays for that face
and not how fast the runner is.

What PASS means: no macOS list blocks the page MAX_RATIO times as long as a
list that claims the system face once does, and none claims it more than once
(the recorded lists do not name it at all). The second half is the cause itself, counted: a name claims the system
face when it sets three strings to the same widths as "System Font" and not as
monospace. On this fork's builds, which resolve fallback while they lay the page
out, the stall alone separates the sonoma base of #832 from a healthy one by only
about 5x to 7x against a 6x threshold (measured on an emulated amd64 host), too
thin to be the only check; the count reads 30 for that base and 1 for the rest.

    python browser/tests/playwright/patches/system-font-alias-stall.py
"""

import asyncio
import json
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from helpers import launch_kwargs  # noqa: E402

CAMOUFOX = Path(__file__).resolve().parents[4] / "python" / "src" / "camoufox"

ORIGIN = "https://camoufox.test/"
# The ratio counts the names fallback pays for the system face under. Measured
# 0.9-1.6 for every healthy base and 27-30 for sonoma before #832, idle or
# with every core busy, so the threshold sits about 4x from each.
MAX_RATIO = 6.0
# Only bounds the wait. A base that stalls past it fails like one that stalls less.
DEADLINE_MS = 120_000

# The emoji are badssl.com's section headings, the page #832 was found on.
PAGE = """<!doctype html><meta charset="utf-8"><body>
<p>&#x1F39B; &#x1F3AB; &#x1F39F; &#x1F5BC; &#x270F;&#xFE0F; &#x1F500; &#x1F511; &#x2194;&#xFE0F;
&#x1F50D; &#x2B06;&#xFE0F; &#x1F440; &#x274C; &#x2620;&#xFE0F; &#x1F6E0; &#x1F4CB;</p>
<span id="sentinel">&#x1E900;&#x1E901;</span>
<span id="adlam" style="font-family: 'Noto Sans Adlam', monospace">&#x1E900;&#x1E901;</span>
<span id="system" style="font-family: 'System Font', monospace">mmmmmmmmmmlli10OQ@#</span>
<span id="mono" style="font-family: 'No Such Family', monospace">mmmmmmmmmmlli10OQ@#</span>
<script>
const width = id => document.getElementById(id).getBoundingClientRect().width;
const resolved = () => width('sentinel') === width('adlam');
const first = performance.now();
resolved();
const start = performance.now();
let last = start, longest = start - first;
(function tick() {
  const now = performance.now();
  longest = Math.max(longest, now - last);
  last = now;
  if (!resolved()) return setTimeout(tick, 50);
  document.documentElement.dataset.result = JSON.stringify({
    longest, resolvedAt: now - start, systemFont: width('system') !== width('mono'),
  });
})();
</script>"""


# Two names of 42__SFNS.ttf, which the count must tell from one.
SYSTEM_FACE = ["System Font", "Systemschrift"]


def lists():
    """The control, then each macOS list a launch can draw.

    The control claims the system face once, next to the essential Noto
    families: enough families that fallback waits for their cmaps, as it does
    for a drawn list, and none that names the system face again.
    """
    recorded = json.loads((CAMOUFOX / "font-lists.json").read_text(encoding="utf-8"))["mac"]
    essential = json.loads((CAMOUFOX / "essential-fonts.json").read_text(encoding="utf-8"))["mac"]
    control = SYSTEM_FACE[:1] + [f for f in essential if f.startswith("Noto ")]
    return [("control", control)] + [(f"list {i}", entry["fonts"]) for i, entry in enumerate(recorded)]


# Names whose rendering of three strings equals the system face's, and is not the
# monospace fallback's. The face is measured in the control launch, because a list that
# does not claim "System Font" cannot measure it. A name nothing resolves falls to monospace, so it never counts.
ALIASES = """([names, controlWidths]) => {
  const probes = ["mmmmmmmmmmlli10OQ@#", "WWWW iiii 0123456789 gjpqy", "The quick brown fox"];
  const span = document.createElement("span");
  span.style.whiteSpace = "pre";
  document.body.appendChild(span);
  const widths = family => probes.map(t => {
    span.style.fontFamily = family;
    span.textContent = t;
    return span.getBoundingClientRect().width;
  });
  const same = (a, b) => a.every((x, i) => x === b[i]);
  const system = controlWidths || widths("'System Font', monospace");
  // Not a bare monospace: Firefox sets that at 13px, not 16px.
  const mono = widths("'No Such Family', monospace");
  const count = names.filter(n => {
    const w = widths(`"${n}", monospace`);
    return same(w, system) && !same(w, mono);
  }).length;
  return {count, system};
}"""


async def measure(fonts, system=None):
    """The page's longest unresponsive interval while fallback resolves, in ms, and the names of the system face."""
    from camoufox.async_api import AsyncCamoufox

    async with AsyncCamoufox(**launch_kwargs(os="macos", config={"fonts": fonts}, i_know_what_im_doing=True)) as browser:
        page = await browser.new_page()
        await page.route(ORIGIN, lambda route: route.fulfill(content_type="text/html", body=PAGE))
        await page.goto(ORIGIN)
        handle = await page.wait_for_function(
            "() => document.documentElement.dataset.result", timeout=DEADLINE_MS, polling=250
        )
        result = json.loads(await handle.json_value())
        counted = await page.evaluate(ALIASES, [fonts, system])
        result["aliases"], result["system"] = counted["count"], counted["system"]
    return result


async def main():
    failures = []
    control = system = None
    for name, fonts in lists():
        result = await measure(fonts, system)
        if control is None:
            if not result["systemFont"]:
                print("  FAIL: 'System Font' is not installed, so the control does not pay for the "
                      "system face (is the font bundle staged?)")
                return 1
            control, system = result["longest"], result["system"]
            print(f"  control: longest block {control:.0f}ms ({len(fonts)} fonts claimed, "
                  f"resolved at {result['resolvedAt']:.0f}ms, {result['aliases']} name for the system face)")
            if result["aliases"] != 1:
                print("  FAIL: the control must claim the system face once; the alias count reads "
                      f"{result['aliases']}, so it counts nothing")
                return 1
            twice = await measure(SYSTEM_FACE + fonts[1:], system)
            if twice["aliases"] != 2:
                print(f"  FAIL: a list with two names of the system face counts {twice['aliases']}, not 2")
                return 1
            continue
        ratio = result["longest"] / control
        bad = ratio >= MAX_RATIO or result["aliases"] > 1
        print(f"  {'FAIL' if bad else 'ok'} {name}: longest block {result['longest']:.0f}ms, {ratio:.1f}x the control "
              f"({len(fonts)} fonts claimed, resolved at {result['resolvedAt']:.0f}ms), "
              f"{result['aliases']} name(s) for the system face")
        if bad:
            failures.append(name)
    if failures:
        print(f"  FAIL: {', '.join(failures)} stalled the page {MAX_RATIO:.0f}x as long as the control or claimed the system face more than once")
        return 1
    print(f"  PASS: no macOS list blocked the page {MAX_RATIO:.0f}x as long as the control, and none claims the system face more than once")
    return 0


if __name__ == "__main__":
    sys.exit(asyncio.run(main()))
