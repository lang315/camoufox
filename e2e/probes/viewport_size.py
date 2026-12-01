"""Temporary: the viewport driven-move-coalescing.py gets on this host (#429)."""
import argparse, sys, tempfile
from pathlib import Path
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent)); sys.path.insert(0, str(HERE))
sys.path.insert(0, str(HERE.parents[1] / "browser/tests/playwright/patches"))
from other_names_stall import unpack  # noqa: E402
from helpers import hidden_display  # noqa: E402

a = argparse.ArgumentParser(); a.add_argument("--zip", required=True); a.add_argument("--runs", type=int, default=0)
args = a.parse_args()
from camoufox.sync_api import Camoufox  # noqa: E402
with tempfile.TemporaryDirectory() as tmp:
    binary = unpack(args.zip, Path(tmp))
    for h in (640, 700):
        with hidden_display("1920x1080"), Camoufox(executable_path=str(binary), headless=False, os="linux", window=(1000, h),
                                                    config={"window.devicePixelRatio": 1.25}, i_know_what_im_doing=True) as b:
            p = b.new_page(); p.goto("about:blank")
            print(h, p.evaluate("() => [innerWidth, innerHeight, outerWidth, outerHeight, screen.availHeight, devicePixelRatio]"), flush=True)
