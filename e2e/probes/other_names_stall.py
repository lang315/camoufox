"""#253 probe: how long does the first lookup of a legacy family name block?

    python3 e2e/probes/other_names_stall.py (--binary BIN | --zip ZIP) [--runs 5]

font-other-names-sync.patch (#247) reads the "other family names" on a masked
page's first lookup, so that lookup blocks while the names load. Each run launches a
fresh browser with an identity (`--os`, default `windows`) whose `fonts` are DejaVu Sans
and the three DejaVu legacy names, then measures the four in that order in one page, each
name once. DejaVu Sans is a primary name: it takes the cost of the page's first text. The
first legacy name holds the stall, and the two after it, which are new to the page too,
say what a legacy name costs without it. `read` is the browser's own time for the read
(MOZ_LOG=fontinit:5), or None when it did none. uBlock Origin is left out, because its
filter lists compete for the same process. `--zip` unpacks a release or build zip, which is how
the e2e workflow runs it (`gh workflow run e2e.yml -f run_id=<build> -f probe=other_names_stall.py`).
A fast first call is not proof the names
resolved: without the patch a miss returns in a few ms. That question belongs to
patches/legacy-family-names-first-measure.py.
"""

import argparse
import os
import re
import statistics
import subprocess
import sys
import tempfile
import zipfile
from pathlib import Path

from camoufox import DefaultAddons
from camoufox.sync_api import Camoufox

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from util import build_id, find_binary  # noqa: E402

NAMES = ["DejaVu Sans", "DejaVu Sans Condensed", "DejaVu Sans Light", "DejaVu Serif Condensed"]
READ = re.compile(r"InitOtherFamilyNames without deferring took\s+([\d.]+) ms")
JS = """(names) => {
  const c = document.createElement('canvas').getContext('2d');
  return names.map(n => {
    const t0 = performance.now();
    c.font = `72px "${n}", monospace`;
    c.measureText('HxmW0 .8Qgy');
    return performance.now() - t0;
  });
}"""


def unpack(zp: str, dest: Path) -> Path:
    if os.name == "nt":
        zipfile.ZipFile(zp).extractall(dest)
    else:  # keeps the executable bits zipfile would drop
        subprocess.run(["unzip", "-q", "-o", zp, "-d", str(dest)], check=True)
    return find_binary(dest)


def main() -> int:
    a = argparse.ArgumentParser()
    src = a.add_mutually_exclusive_group(required=True)
    src.add_argument("--binary")
    src.add_argument("--zip")
    a.add_argument("--runs", type=int, default=5)
    a.add_argument("--os", default="windows", choices=["windows", "macos", "linux"],
                   help="identity OS; on a Windows host `windows` is the host's own and never takes the sync load")
    args = a.parse_args()
    with tempfile.TemporaryDirectory(prefix="stall-probe-") as tmp:
        binary = unpack(args.zip, Path(tmp)) if args.zip else Path(args.binary)
        print(f"binary: {binary}  BuildID={build_id(binary)}", flush=True)
        return measure(binary, args.runs, args.os)


def measure(binary: Path, runs: int, identity: str) -> int:
    firsts, laters = [], []
    for i in range(runs):
        with tempfile.TemporaryDirectory(prefix="stall-log-", ignore_cleanup_errors=True) as logs:
            env = {**os.environ, "MOZ_LOG": "sync,fontinit:5", "MOZ_LOG_FILE": str(Path(logs) / "log")}
            with Camoufox(executable_path=str(binary), os=identity, headless=True, config={"fonts": NAMES}, env=env,
                          exclude_addons=[DefaultAddons.UBO], i_know_what_im_doing=True) as b:
                page = b.new_page()
                page.goto("about:blank")
                _, first, *later = page.evaluate(JS, NAMES)
            text = "".join(f.read_text(encoding="utf-8", errors="replace") for f in Path(logs).iterdir())
        read = READ.search(text)
        firsts.append(first)
        laters += later
        print(f"run {i}: first legacy name {first:.1f} ms, later ones {[round(x, 1) for x in later]} ms, "
              f"read {read and float(read[1])} ms", flush=True)
    for what, ms in (("first legacy name", firsts), ("later ones", laters)):
        print(f"{what}: median {statistics.median(ms):.1f} ms, min {min(ms):.1f}, max {max(ms):.1f}, {runs} fresh browsers")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
