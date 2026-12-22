"""#788 probe: is a NewContext window wider than the screen it claims?

    python3 e2e/probes/headless_context_outer_width.py (--binary BIN | --zip ZIP) [--runs 8]

A headless window has a desktop window's frame, so outerWidth is innerWidth plus
the frame. NewContext passes Playwright a viewport, the launch window's inner size,
and the browser adds the frame around it. Each run launches a fresh headless browser
on this host's OS and prints the window of the launch's own page and of a NewContext
page. A window wider or taller than screen.avail* is one no desktop shows.
It measures and does not judge: the exit status is 0 whatever it finds.
"""

import argparse
import sys
import tempfile
from pathlib import Path

from camoufox.sync_api import Camoufox, NewContext

sys.path.insert(0, str(Path(__file__).resolve().parent))
from other_names_stall import unpack  # noqa: E402

JS = """() => ({outer: [outerWidth, outerHeight], inner: [innerWidth, innerHeight],
  avail: [screen.availWidth, screen.availHeight], screenX, dpr: devicePixelRatio})"""
HOST_OS = {"darwin": "macos", "win32": "windows"}.get(sys.platform, "linux")


def main() -> int:
    a = argparse.ArgumentParser()
    src = a.add_mutually_exclusive_group(required=True)
    src.add_argument("--binary")
    src.add_argument("--zip")
    a.add_argument("--runs", type=int, default=8)
    args = a.parse_args()
    over = {"launch": 0, "context": 0}
    with tempfile.TemporaryDirectory(prefix="outer-width-") as tmp:
        binary = unpack(args.zip, Path(tmp)) if args.zip else Path(args.binary)
        for run in range(args.runs):
            with Camoufox(executable_path=str(binary), os=HOST_OS, headless=True) as browser:
                for kind, page in (("launch", browser.new_page()), ("context", NewContext(browser).new_page())):
                    page.goto("about:blank")
                    got = page.evaluate(JS)
                    too_big = any(o > s for o, s in zip(got["outer"], got["avail"]))
                    over[kind] += too_big
                    print(f"run {run} {kind:7} {'OVER' if too_big else 'fits'} {got}", flush=True)
    print(f"larger than the available screen on {HOST_OS}: launch {over['launch']}, context {over['context']} of {args.runs}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
