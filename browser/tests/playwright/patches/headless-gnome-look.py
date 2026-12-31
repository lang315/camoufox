"""
A launch with no real desktop has the claimed desktop's system colours and mouse behaviour:
Ubuntu GNOME's for a Linux identity, Windows' for a Windows one.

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

WINDOWS below is what stock Firefox 159.0 read on Windows 11 (#898). A Linux host gets it from
`ui.*` prefs; a Windows host answers it itself, so there it follows the host's own theme and
this expects a runner's default. A Linux host also shows Windows 10's values, for a font list
that presents Windows 10. Dark `HighlightText` is `currentcolor` there, so the probe element
inherits a colour that is not black.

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
TINT = "rgb(10, 20, 30)"  # the inherited colour, which `currentcolor` reads back
BLUE, MENU = "rgb(0, 120, 212)", "rgb(21, 20, 26)"
DARK_TEXT, DARK_FACE, DARK_SELECTED = "rgb(251, 251, 254)", "rgb(43, 42, 51)", "rgb(0, 221, 255)"
WINDOWS = {
    "AccentColor": ("rgb(0, 96, 223)", "rgb(0, 96, 223)"),
    "Highlight": (BLUE, "rgba(0, 221, 255, 0.306)"),
    "HighlightText": (WHITE, TINT),
    "SelectedItem": (BLUE, DARK_SELECTED),
    "SelectedItemText": (WHITE, DARK_FACE),
    "-moz-cellhighlight": ("rgb(206, 206, 206)", DARK_SELECTED),
    "-moz-cellhighlighttext": (BLACK, DARK_FACE),
    "-moz-dialog": (WHITE, "rgb(35, 34, 43)"),
    "-moz-dialogtext": (BLACK, DARK_TEXT),
    "-moz-menuhover": ("rgba(0, 0, 0, 0.118)", "rgba(255, 255, 255, 0.118)"),
    "-moz-menuhovertext": (MENU, DARK_TEXT),
    "-moz-menubarhovertext": (MENU, DARK_TEXT),
    "-moz-oddtreerow": (WHITE, "rgb(35, 34, 43)"),
}
WINDOWS_10 = {
    **WINDOWS,
    "Highlight": ("rgb(0, 120, 215)", WINDOWS["Highlight"][1]),
    "SelectedItem": ("rgb(0, 120, 215)", DARK_SELECTED),
    "-moz-menuhover": ("rgb(224, 224, 230)", "rgb(82, 82, 94)"),
}
# Segoe Fluent Icons is one of the launcher's Windows 11 marker fonts.
FONTS_11, FONTS_10 = ["Arial", "Segoe UI", "Segoe Fluent Icons"], ["Arial", "Segoe UI"]
# (label, claimed OS, more config, colours, the drag distances around its threshold)
ARMS = [("Linux", "linux", {}, GNOME, (8, 9)), ("Windows 11", "windows", {"fonts": FONTS_11}, WINDOWS, (3, 4))]
if sys.platform.startswith("linux"):
    ARMS.append(("Windows 10", "windows", {"fonts": FONTS_10}, WINDOWS_10, (3, 4)))
MODES = (True, "virtual") if sys.platform.startswith("linux") else (True,)
BEHAVIOUR_HTML = (
    '<div id="d" draggable="true" style="position:fixed;left:50px;top:50px;width:100px;height:100px;background:red"></div>'
    '<div id="s" style="position:fixed;left:50px;top:200px;width:200px;height:200px;overflow:scroll">'
    '<div style="height:5000px"></div></div>')
JS = """([names, tint]) => {
  document.body.style.color = tint;
  const el = document.body.appendChild(document.createElement('div'));
  return Object.fromEntries(names.map(name => [name, ['light', 'dark'].map(scheme => {
    el.style.colorScheme = scheme;
    el.style.color = '';
    el.style.color = name;
    return el.style.color ? getComputedStyle(el).color : 'unknown';
  })]));
}"""


def behaviour(page, arm, os_name, distances) -> list:
    """Where a drag starts, and what a click on the overlay scrollbar's track does."""
    failures = []

    def expect(ok, what):
        if not ok:
            failures.append(f"{arm}: {what}")

    def load():
        page.goto("data:text/html,<body>")
        page.evaluate("html => { document.body.innerHTML = html; }", BEHAVIOUR_HTML)
        page.evaluate("""() => document.getElementById('d').addEventListener('dragstart', e => {
            e.dataTransfer.setData('text', 'x'); document.body.dataset.drag = '1'; })""")

    for distance, starts in zip(distances, (False, True)):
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
        # A jump to the pointer is some 4000 of 4800 px, a page some 180. GNOME's left click jumps and
        # its right one pages; Windows' left click pages, and its right one does nothing.
        if os_name == "linux":
            ok = moved and (at > 2000 if button == "left" else 40 < at < 2000)
        else:
            ok = 40 < at < 2000 if button == "left" else at == 40
        expect(ok, f"a {button} click on the scrollbar track scrolled 40 -> {at}")
    return failures


def main() -> int:
    from camoufox.sync_api import Camoufox

    failures = []
    for label, os_name, config, colours, distances in ARMS:
        for headless in MODES:
            arm = f"{label}, headless={headless!r}"
            with Camoufox(**launch_kwargs(headless=headless, os=os_name,
                                          config={"window.devicePixelRatio": 1.0, **config},
                                          i_know_what_im_doing=True)) as browser:
                page = browser.new_page()
                page.goto("data:text/html,<body>")
                read = page.evaluate(JS, [list(colours), TINT])
                failures += behaviour(page, arm, os_name, distances)
            for name, want in colours.items():
                if tuple(read[name]) != want:
                    failures.append(f"{arm}: {name} is {read[name]} (light, dark), expected {list(want)}")
            print(f"  {arm}: read {len(read)} colours")
    for failure in failures:
        print(f"FAIL: {failure}")
    if failures:
        return 1
    print("PASS: a page reads the claimed desktop's system colours, light and dark, and gets its drag and track clicks")
    return 0


if __name__ == "__main__":
    sys.exit(main())
