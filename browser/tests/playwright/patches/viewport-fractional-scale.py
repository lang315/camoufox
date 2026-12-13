"""
page.set_viewport_size() returns at a fractional devicePixelRatio.

Juggler answers Page.setViewportSize once the page's innerWidth and innerHeight
equal the request. At a fractional ratio a size need not be a whole number of
device pixels (601 CSS px at 1.25 is 751.25), and the call never returned: 1.25
is a common Windows display scale (#693).

The guard pins each ratio through window.devicePixelRatio and sets consecutive
heights, then widths, on one page. Every call must return. The page must read
the request exactly when it is a whole number of device pixels, and within one
CSS px otherwise. What it reads when the call returns must be what it still
reads SETTLE_MS later: consecutive sizes differ by one CSS px, so a wait that
only tolerated one px would return before the window had moved.

It cannot see: a headful window, Windows or macOS widgets unless it runs there,
the un-awaited size update when a tab opens, a page without a viewport, a page
zoom other than 1, or a ratio set by the context's device_scale_factor.

    python browser/tests/playwright/patches/viewport-fractional-scale.py
"""

import asyncio
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from helpers import resolve_binary  # noqa: E402

RATIOS = (1.0, 1.25, 1.5, 1.75)
SIZES = [(1000, h) for h in (600, 601, 602, 603)] + [(w, 600) for w in (1001, 1002, 1003)]
DEADLINE_S = 15  # a resize takes well under a second; the hang never ends
SETTLE_MS = 500
READ = """() => ({
  inner: [innerWidth, innerHeight],
  client: [document.documentElement.clientWidth, document.documentElement.clientHeight],
  visual: [visualViewport.width, visualViewport.height],
  outer: [outerWidth, outerHeight],
  dpr: devicePixelRatio,
})"""


def failures_for(ratio, want, got, later):
    if got["inner"] != later["inner"]:
        yield f"not settled: read {got['inner']} when the call returned, {later['inner']} {SETTLE_MS} ms later"
    for axis, size, read in zip(("width", "height"), want, later["inner"]):
        whole = (size * ratio).is_integer()  # every ratio here is a multiple of 1/4, so this is exact
        if abs(read - size) > (0 if whole else 1):
            yield f"{axis} reads {read} for {size}, {'a whole number' if whole else 'not a whole number'} of device pixels"


async def probe(binary, ratio):
    from camoufox.async_api import AsyncCamoufox

    failures = []
    async with AsyncCamoufox(executable_path=str(binary), headless=True, os="linux",
                             config={"window.devicePixelRatio": ratio},
                             i_know_what_im_doing=True) as browser:
        # no_viewport: a context viewport would override the ratio with its device_scale_factor.
        page = await browser.new_page(no_viewport=True)
        await page.set_content("<!doctype html><body></body>")
        if not await page.evaluate("r => matchMedia(`(resolution: ${r}dppx)`).matches", ratio):
            return [f"SETUP-INVALID: ratio {ratio} is not pinned: {await page.evaluate(READ)}"]
        for want in SIZES:
            label = f"ratio {ratio}, {want[0]}x{want[1]}"
            # A hung call stays pending: closing the browser fails it, and nothing waits for that.
            call = asyncio.ensure_future(page.set_viewport_size({"width": want[0], "height": want[1]}))
            call.add_done_callback(lambda c: c.cancelled() or c.exception())
            done, _ = await asyncio.wait({call}, timeout=DEADLINE_S)
            got = await page.evaluate(READ)
            await page.wait_for_timeout(SETTLE_MS)
            later = await page.evaluate(READ)
            print(f"  {label}: {'returned' if done else 'HUNG'} {got}"
                  + ("" if got == later else f", later {later}"))
            if not done:
                failures.append(f"{label}: set_viewport_size did not return in {DEADLINE_S} s, page reads {later['inner']}")
                continue
            call.result()
            failures += [f"{label}: {f}" for f in failures_for(ratio, want, got, later)]
    return failures


async def run() -> list:
    binary = resolve_binary()
    failures = []
    for ratio in RATIOS:
        failures += await probe(binary, ratio)
    return failures


def main() -> int:
    failures = asyncio.run(run())
    for failure in failures:
        print(f"FAIL: {failure}")
    if failures:
        return 1
    print(f"PASS: every set_viewport_size returned at ratios {', '.join(map(str, RATIOS))} with the size the window holds")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
