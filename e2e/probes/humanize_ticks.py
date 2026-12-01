"""Temporary (#515): humanize.py's refresh-tick arm, run on one build several times."""
import argparse, asyncio, importlib.util, os, sys, tempfile
from pathlib import Path
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent)); sys.path.insert(0, str(HERE))
from other_names_stall import unpack  # noqa: E402

a = argparse.ArgumentParser(); a.add_argument("--zip", required=True); a.add_argument("--runs", type=int, default=8)
args = a.parse_args()
with tempfile.TemporaryDirectory() as tmp:
    os.environ["CAMOUFOX_EXECUTABLE_PATH"] = str(unpack(args.zip, Path(tmp)))
    path = HERE.parents[1] / "browser/tests/playwright/patches/humanize.py"
    sys.path.insert(0, str(path.parent))
    spec = importlib.util.spec_from_file_location("humanize_guard", path)
    g = importlib.util.module_from_spec(spec); spec.loader.exec_module(g)
    fingerprint = g.identity()
    bad = 0
    for i in range(args.runs):
        failures = []
        asyncio.run(g.refresh_ticks(fingerprint, failures))
        print(f"run {i}: {'FAIL ' + failures[0] if failures else 'ok'}", flush=True)
        bad += bool(failures)
    print(f"{bad} of {args.runs} runs failed the arm")
