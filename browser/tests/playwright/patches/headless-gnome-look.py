"""
A Linux identity on a launch with no real desktop has Ubuntu GNOME's system colours and mouse behaviour.

Headless Firefox answers them from stand-ins (Firefox blue where Ubuntu draws Yaru orange) and a
virtual display has no desktop theme, so the launcher sets `ui.*` prefs there. Several of those
prefs are spelled with an underscore (`ui.-moz_menuhover`), and a misspelled one is silently
ignored, so this reads what the page gets, by CSS name, in both colour schemes.

Headless Firefox also starts a drag after 4 px where GNOME's takes 8, and its overlay scrollbar
fades at once, so a click on the track reaches nothing.

GNOME below is what stock Firefox 159.0 did in a GNOME session on Ubuntu 22.04 and 24.04, with
xdotool input for the drag and the track (launcher-constants.json names the runs). A drag
threshold counts device pixels, so the guard pins devicePixelRatio 1. Right-clicking the track
pages under GNOME; a Windows build does not, whatever the prefs, so only Linux checks it.

    python browser/tests/playwright/patches/headless-gnome-look.py
"""

import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from helpers import launch_kwargs, wait_until  # noqa: E402

ORANGE, WHITE, BLACK = "rgb(233, 84, 32)", "rgb(255, 255, 255)", "rgb(0, 0, 0)"
# CSS system colour: (light, dark).
GNOME = {
    "AccentColor": (ORANGE, ORANGE),
    "Highlight": (ORANGE, ORANGE),
    "HighlightText": (WHITE, WHITE),
    "SelectedItem": (ORANGE, ORANGE),
    "SelectedItemText": (WHITE, WHITE),
    "-moz-cellhighlight": ("rgb(225, 225, 225)", "rgb(9, 9, 9)"),
    "-moz-cellhighlighttext": (BLACK, WHITE),
    "-moz-dialog": ("rgb(250, 250, 250)", "rgb(44, 44, 44)"),
    "-moz-dialogtext": ("rgb(61, 61, 61)", "rgb(247, 247, 247)"),
    "-moz-menuhover": ("rgb(221, 221, 221)", "rgb(61, 61, 61)"),
    "-moz-menuhovertext": ("rgb(61, 61, 61)", "rgb(247, 247, 247)"),
    "-moz-menubarhovertext": (BLACK, BLACK),
    "-moz-oddtreerow": ("rgba(1, 0, 0, 0)", "rgba(1, 0, 0, 0)"),
}
MODES = (True, "virtual") if sys.platform.startswith("linux") else (True,)
BEHAVIOUR_HTML = (
    '<div id="d" draggable="true" style="position:fixed;left:50px;top:50px;width:100px;height:100px;background:red"></div>'
    '<div id="s" style="position:fixed;left:50px;top:200px;width:200px;height:200px;overflow:scroll">'
    '<div style="height:5000px"></div></div>')
JS = """names => {
  const el = document.body.appendChild(document.createElement('div'));
  return Object.fromEntries(names.map(name => [name, ['light', 'dark'].map(scheme => {
    el.style.colorScheme = scheme;
    el.style.color = '';
    el.style.color = name;
    return el.style.color ? getComputedStyle(el).color : 'unknown';
  })]));
}"""


def behaviour(page, headless) -> list:
    """Where a drag starts, and what a click on the overlay scrollbar's track does."""
    failures = []

    def expect(ok, what):
        if not ok:
            failures.append(f"headless={headless!r}: {what}")

    def load():
        page.goto("data:text/html,<body>")
        page.evaluate("html => { document.body.innerHTML = html; }", BEHAVIOUR_HTML)
        page.evaluate("""() => document.getElementById('d').addEventListener('dragstart', e => {
            e.dataTransfer.setData('text', 'x'); document.body.dataset.drag = '1'; })""")

    for distance, starts in ((8, False), (9, True)):
        load()
        page.mouse.move(100, 100)
        page.mouse.down()
        page.mouse.move(100 + distance, 100)
        started = wait_until(page, lambda: page.evaluate("'drag' in document.body.dataset"), 3)
        page.mouse.up()
        expect(started is starts, f"a {distance} px move {'starts' if started else 'does not start'} a drag")

    buttons = ["left"] + (["right"] if sys.platform.startswith("linux") else [])
    for button in buttons:
        load()
        page.evaluate("document.getElementById('s').scrollTop = 40")  # shows the overlay scrollbar
        page.mouse.move(246, 350)  # on the track, three quarters down
        page.mouse.down(button=button)
        page.mouse.up(button=button)
        top = lambda: page.evaluate("document.getElementById('s').scrollTop")
        moved = wait_until(page, lambda: top() != 40, 5)
        seen = [top()]

        def settled():
            page.wait_for_timeout(200)
            seen.append(top())
            return seen[-1] == seen[-2]

        wait_until(page, settled, 10)
        at = seen[-1]
        # Left jumps to the pointer (some 4000 of 4800 px), right pages (some 180).
        ok = moved and (at > 2000 if button == "left" else 40 < at < 2000)
        expect(ok, f"a {button} click on the scrollbar track scrolled 40 -> {at}")
    return failures


def main() -> int:
    from camoufox.sync_api import Camoufox

    failures = []
    for headless in MODES:
        with Camoufox(**launch_kwargs(headless=headless, os="linux", config={"window.devicePixelRatio": 1.0},
                                      i_know_what_im_doing=True)) as browser:
            page = browser.new_page()
            page.goto("data:text/html,<body>")
            read = page.evaluate(JS, list(GNOME))
            failures += behaviour(page, headless)
        for name, want in GNOME.items():
            if tuple(read[name]) != want:
                failures.append(f"headless={headless!r}: {name} is {read[name]} (light, dark), GNOME's is {list(want)}")
        print(f"  headless={headless!r}: read {len(read)} colours")
    for failure in failures:
        print(f"FAIL: {failure}")
    if failures:
        return 1
    print("PASS: a page reads Ubuntu GNOME's system colours, light and dark, and gets its drag and track clicks")
    return 0


if __name__ == "__main__":
    sys.exit(main())
