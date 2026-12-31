"""
A page's default font sizes are the claimed OS's build's, not the host's (#899).

Firefox sets `font.size.monospace.<lang>` and `font.minimum-size.th` by build platform
(all.js): a Linux build draws monospace text at 12px for most scripts where Windows and macOS
draw 13px, and Thai text no smaller than 13px where they stop at 10px. The launchers set them
by the claimed OS.

The computed `font-size` does not show the minimum, so it is read from the text's width: 8px
text is as wide as text at the minimum, and narrower than text 1px above it.

    python browser/tests/playwright/patches/default-font-sizes.py
"""

import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from helpers import launch_kwargs  # noqa: E402

# claimed OS: (monospace px, Thai minimum px)
CLAIMS = {"windows": (13, 10), "macos": (13, 10), "linux": (12, 13)}
# "" is a page with no lang, "zz" an unknown one. Japanese is 16px on every build.
LANGS = ["", "en", "ru", "el", "ar", "he", "ja", "th", "zz"]
JS = """([langs, minimum]) => {
  const add = (lang, html) => {
    const d = document.body.appendChild(document.createElement('div'));
    if (lang) d.lang = lang;
    d.innerHTML = html;
    return [...d.children];
  };
  const tags = '<textarea></textarea><pre>x</pre><code>x</code><span style="font-family: monospace">x</span>';
  const sizes = langs.map(lang => [lang, add(lang, tags).map(e => getComputedStyle(e).fontSize)]);
  const widths = add('th', [8, minimum, minimum + 1]
    .map(px => `<span style="font-size: ${px}px">MMMMMMMMMMMMMMMMMMMM</span>`).join(''))
    .map(e => e.getBoundingClientRect().width);
  return {sizes, widths};
}"""


def main() -> int:
    from camoufox.sync_api import Camoufox

    failures = []
    for claim, (monospace, minimum) in CLAIMS.items():
        with Camoufox(**launch_kwargs(headless=True, os=claim)) as browser:
            page = browser.new_page()
            page.goto("data:text/html,<!DOCTYPE html><meta charset=utf-8><body>")
            read = page.evaluate(JS, [LANGS, minimum])
        for lang, sizes in read["sizes"]:
            want = f"{16 if lang == 'ja' else 13 if lang == 'th' else monospace}px"
            if sizes != [want] * 4:
                failures.append(f"{claim}, lang {lang!r}: textarea, pre, code, monospace are {sizes}, expected {want}")
        small, at, above = read["widths"]
        # Equal widths differ by float noise on Windows; 1px more is some 16px over 20 letters.
        if not (abs(small - at) < 0.1 and above > at + 1):
            failures.append(f"{claim}: Thai text at 8px, {minimum}px and {minimum + 1}px is "
                            f"{small}, {at}, {above} wide; the minimum is not {minimum}px")
        print(f"  {claim}: read {len(read['sizes'])} languages, Thai widths {read['widths']}")
    for failure in failures:
        print(f"FAIL: {failure}")
    if failures:
        return 1
    print("PASS: a page reads the claimed OS's default monospace and Thai minimum sizes")
    return 0


if __name__ == "__main__":
    sys.exit(main())
