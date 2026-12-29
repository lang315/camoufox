r"""
A context's system fonts follow the OS that context presents.

`system-ui` and the CSS2 system-font keywords (`font: caption` and the rest)
resolve to the claimed OS's interface font (system-ui-font-spoofing.patch,
font-system-fonts-css2.patch). They asked the launch's navigator.platform, once
for the whole browser, so a context drawn for another OS -- possible on a
browser launched with canvas_noise=True -- reported its own navigator.platform
next to the launch OS's interface font:

    AsyncNewContext(browser, os="macos") on a browser launched os="windows":
    navigator.platform "MacIntel", getComputedStyle(caption).fontFamily "Segoe UI"

Each context here is probed for its platform, the family `font: caption`
computes to, and whether `system-ui` measures as that OS's interface family.

Two Linux contexts of one browser are then read the same way, one whose font
list names "Ubuntu Sans" (Ubuntu 23.10 and later, what stock Firefox on 24.04
answers) and one whose list does not (#896): the keywords, the form controls,
canvas and a frame name their list's interface font, and system-ui measures as
it, in the page and in a worker.

    python browser/tests/playwright/patches/context-os-system-font.py
"""

import asyncio
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from helpers import (linux_list_context, resolve_binary, ubuntu_font_lists,  # noqa: E402
                     ubuntu_launch_options)

# navigator.platform -> (the family `font: caption` computes to, the family
# system-ui resolves to), as the patches spoof them. A macOS context on a Mac is
# native, so system-ui is the host's own system font, which stock names
# -apple-system, not the Helvetica a spoofed macOS context gets (#263).
EXPECTED = {
    "Win32": ("Segoe UI", "Segoe UI"),
    "MacIntel": ("-apple-system", "-apple-system" if sys.platform == "darwin" else "Helvetica"),
}

PROBE = """(uiFamily) => {
  const el = document.createElement('div');
  el.style.font = 'caption';
  document.body.appendChild(el);
  const caption = getComputedStyle(el).fontFamily;
  el.remove();
  const ctx = document.createElement('canvas').getContext('2d');
  const width = font => { ctx.font = font; return ctx.measureText('mmmmmmmmmmlli10OQ@#').width; };
  return {
    platform: navigator.platform,
    caption,
    systemUiIsUiFamily: width('40px system-ui') === width(`40px "${uiFamily}", monospace`),
    uiFamilyInstalled: width(`40px "${uiFamily}", monospace`) !== width('40px monospace'),
  };
}"""


async def run(binary):
    from camoufox.async_api import AsyncCamoufox, AsyncNewContext

    results = []
    async with AsyncCamoufox(headless=True, os="windows", canvas_noise=True,
                             fonts=["Helvetica"],  # not in every recorded Windows list
                             executable_path=str(binary), i_know_what_im_doing=True) as browser:
        launch_page = await browser.new_page()
        await launch_page.set_content("<body></body>")
        results.append(await launch_page.evaluate(PROBE, EXPECTED["Win32"][1]))

        context = await AsyncNewContext(browser, os="macos")
        page = await context.new_page()
        await page.set_content("<body></body>")
        results.append(await page.evaluate(PROBE, EXPECTED["MacIntel"][1]))
    return results


LINUX_PROBE = r"""async () => {
  const text = 'mmmmmmmmmmlli10OQ@#';
  const family = (doc, font, tag = 'div') => {
    const el = doc.body.appendChild(doc.createElement(tag));
    if (font) el.style.font = font;
    const name = getComputedStyle(el).fontFamily.replace(/"/g, '');
    el.remove();
    return name;
  };
  const named = {};
  for (const k of ['caption', 'icon', 'menu', 'message-box', 'small-caption', 'status-bar'])
    named[k] = family(document, k);
  for (const tag of ['button', 'input', 'select'])
    named[tag] = family(document, '', tag);
  // canvas reads a system font back as its keyword, so it is measured: caption
  // must draw as the named family at caption's size.
  const canvas = document.createElement('canvas').getContext('2d');
  const drawn = font => { canvas.font = font; return canvas.measureText(text).width; };
  const canvasWidths = {caption: drawn('caption'), ubuntu: drawn('14.6667px "Ubuntu"'),
                        ubuntuSans: drawn('14.6667px "Ubuntu Sans"')};
  const frame = document.body.appendChild(document.createElement('iframe'));
  named.iframe = family(frame.contentDocument, 'caption');
  frame.remove();

  const measure = `(text) => {
    const ctx = new OffscreenCanvas(9, 9).getContext('2d');
    const width = font => { ctx.font = '40px ' + font; return ctx.measureText(text).width; };
    return {systemUi: width('system-ui, monospace'), ubuntu: width('"Ubuntu", monospace'),
            ubuntuSans: width('"Ubuntu Sans", monospace'), monospace: width('monospace')};
  }`;
  const source = `onmessage = e => postMessage((${measure})(e.data));`;
  const worker = new Worker(URL.createObjectURL(new Blob([source], {type: 'text/javascript'})));
  const inWorker = await new Promise(resolve => {
    worker.onmessage = e => resolve(e.data);
    worker.postMessage(text);
  });
  worker.terminate();
  return {platform: navigator.platform, named, canvas: canvasWidths, page: eval(measure)(text), worker: inWorker};
}"""


async def run_linux(binary):
    from camoufox.async_api import AsyncCamoufox

    results = []
    async with AsyncCamoufox(**ubuntu_launch_options(binary)) as browser:
        for expected, fonts in zip(("Ubuntu Sans", "Ubuntu"), ubuntu_font_lists()):
            page = await (await linux_list_context(browser, fonts)).new_page()
            await page.goto("data:text/html,<body></body>")
            results.append((expected, await page.evaluate(LINUX_PROBE)))
    return results


def check_linux(results):
    failures = []
    for expected, got in results:
        print(expected, got)
        where = f"Linux list for {expected!r}"
        if got["platform"] != "Linux x86_64":
            failures.append(f"{where}: navigator.platform is {got['platform']!r}")
        wrong = {k: v for k, v in got["named"].items() if v != expected}
        if wrong:
            failures.append(f"{where}: system fonts name another family: {wrong}")
        canvas = got["canvas"]
        family = "ubuntuSans" if expected == "Ubuntu Sans" else "ubuntu"
        if canvas["caption"] != canvas[family]:
            failures.append(f"{where}: canvas caption does not measure as {expected}: {canvas}")
        for scope in ("page", "worker"):
            w = got[scope]
            if expected == "Ubuntu Sans":
                # The two families must measure apart, or the name is all that differs.
                if len({w["ubuntuSans"], w["ubuntu"], w["monospace"]}) != 3:
                    failures.append(f"{where}, {scope}: Ubuntu Sans does not draw its own metrics: {w}")
                drawn = w["ubuntuSans"]
            else:
                if w["ubuntuSans"] != w["monospace"] or w["ubuntu"] == w["monospace"]:
                    failures.append(f"{where}, {scope}: the list does not govern the families: {w}")
                drawn = w["ubuntu"]
            if w["systemUi"] != drawn:
                failures.append(f"{where}, {scope}: system-ui does not measure as {expected}: {w}")
    return failures


def main() -> int:
    binary = resolve_binary()
    results = asyncio.run(run(binary))
    failures = check_linux(asyncio.run(run_linux(binary)))
    for got in results:
        print(got)
        if got["platform"] not in EXPECTED:
            failures.append(f"unexpected navigator.platform {got['platform']!r}")
            continue
        caption, ui_family = EXPECTED[got["platform"]]
        if got["caption"] != caption:
            failures.append(f"{got['platform']}: font: caption computes to {got['caption']!r}, "
                            f"expected {caption!r}")
        if not got["uiFamilyInstalled"]:
            failures.append(f"{got['platform']}: {ui_family} is not available, so system-ui cannot be checked")
        elif not got["systemUiIsUiFamily"]:
            failures.append(f"{got['platform']}: system-ui does not resolve to {ui_family}")
    if [got["platform"] for got in results] != ["Win32", "MacIntel"]:
        failures.append("the launch and the context did not claim Windows and macOS")
    for failure in failures:
        print(f"FAIL: {failure}")
    if failures:
        return 1
    print("PASS: each context's system fonts follow its own OS and font list")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
