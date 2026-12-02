"""#535 diagnostic: does uBlock Origin's start-up work stall the parent during the first held key?

    python e2e/probes/key_repeat_timing.py --zip ZIP [--runs N]

Launches the build N*3 times per drawable identity, once with the default add-ons ("ubo": true) and once
with uBO excluded, and holds `a` as driven-key-repeat does, once. Juggler's PageHandler.js in the
unpacked build is patched at run time to log a 10 ms parent heartbeat from the moment the module
loads, and every key command. One `KR {json}` line per launch gives the repeats read, the parent's
stalls of 100 ms or more, and their start in ms after the guard's settle ended.
"""

import argparse
import importlib.util
import json
import sys
import tempfile
import time
import zipfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
sys.path[:0] = [str(ROOT), str(ROOT / "python" / "src"), str(HERE)]
from other_names_stall import unpack  # noqa: E402
from ci.run_patch_guards import skipped_identity  # noqa: E402

spec = importlib.util.spec_from_file_location("kr_guard", ROOT / "browser/tests/playwright/patches/driven-key-repeat.py")
g = importlib.util.module_from_spec(spec)
spec.loader.exec_module(g)

HELPER = """const krBuf = [];
const krPath = %s;
const krLog = o => krBuf.push(JSON.stringify({t: Date.now(), ...o}));
const krFlush = () => { if (krBuf.length) IOUtils.writeUTF8(krPath, krBuf.splice(0).join('\\n') + '\\n', {mode: 'appendOrCreate'}).catch(() => {}); };
let krBeating = false;
const krBeat = () => { if (krBeating) return; krBeating = true; let last = Date.now();
  const beat = () => { const n = Date.now(); if (n - last >= 40) krLog({ev: 'stall', gap: n - last}); last = n; setTimeout(beat, 10); };
  krLog({ev: 'beat0'}); beat(); };
krBeat();
export class PageHandler {"""
EDITS = [
    ("export class PageHandler {", HELPER),
    ("    const held = this._holdKey(params);\n",
     "    krBeat(); krFlush();\n"
     "    krLog({ev: 'cmd', type: params.type, key: params.key, heldBefore: this._heldKey?.key ?? null});\n"
     "    const held = this._holdKey(params);\n"),
    ("    // The client cannot release the key before this returns, so the repeat\n",
     "    krLog({ev: 'ret', type: params.type, key: params.key});\n"
     "    // The client cannot release the key before this returns, so the repeat\n"),
    ("    const next = k => setTimeout(() => {\n      if (this._heldKey !== held)\n",
     "    const next = k => setTimeout(() => {\n"
     "      krLog({ev: 'fire', key: params.key, k, due: start + k * os.repeatEveryMs, held: this._heldKey === held});\n"
     "      if (this._heldKey !== held)\n"),
]
def now() -> float:
    return time.time() * 1000


def patched(text: str, log: Path) -> str:
    for old, new in EDITS:
        if text.count(old) != 1:
            raise SystemExit(f"anchor not unique ({text.count(old)}): {old!r}")
        text = text.replace(old, new.replace("%s", json.dumps(str(log))) if "%s" in new else new)
    return text


def patch_juggler(root: Path, log: Path) -> None:
    """Patch PageHandler.js where the package keeps it: a loose file, or a member of an omni.ja."""
    for loose in root.rglob("PageHandler.js"):
        print(f"patching {loose}", flush=True)
        loose.write_text(patched(loose.read_text(), log))
        return
    member = "modules/juggler/protocol/PageHandler.js"
    for omni in root.rglob("omni.ja"):
        with zipfile.ZipFile(omni) as z:
            if member not in z.namelist():
                continue
            entries = [(i, z.read(i.filename)) for i in z.infolist()]
        print(f"patching {member} in {omni}", flush=True)
        tmp = omni.with_suffix(".new")
        with zipfile.ZipFile(tmp, "w", zipfile.ZIP_DEFLATED) as out:
            for info, data in entries:
                if info.filename == member:
                    data = patched(data.decode(), log).encode()
                out.writestr(info, data, compress_type=zipfile.ZIP_DEFLATED)
        tmp.replace(omni)
        return
    raise SystemExit(f"no PageHandler.js under {root}, loose or in an omni.ja")


def launch(binary, os_name, log, ubo):
    from camoufox import DefaultAddons
    from camoufox.sync_api import Camoufox

    prefs = {"privacy.reduceTimerPrecision": False}
    extra = {} if ubo else {"exclude_addons": [DefaultAddons.UBO]}
    t_launch = now()
    with Camoufox(executable_path=str(binary), headless=False, os=os_name, firefox_user_prefs=prefs,
                  i_know_what_im_doing=True, **extra) as browser:
        page = browser.new_page()
        t_page = now()
        page.set_content(g.PAGE)
        page.click("#field")
        g.settle(page)
        t_settled = now()
        t0 = now(); page.keyboard.down("a"); page.wait_for_timeout(g.HOLD); t2 = now(); page.keyboard.up("a"); t3 = now()
        page.keyboard.press("x")  # a last command, so the parent flushes its log
        seen = page.evaluate("() => JSON.parse(document.body.dataset.seen || '[]')")
    parent = [json.loads(l) for l in log.read_text().splitlines()] if log.exists() else []
    return t_launch, t_page, t_settled, t0, t2, t3, seen, parent


def report(os_name, i, ubo, t_launch, t_page, t_settled, t0, t2, t3, seen, parent):
    delay, interval, _ = g.REPEAT[os_name]
    n = sum(1 for e in seen if e[0] == "keydown" and e[1] == "a") - 1
    lo, hi = int((g.HOLD - delay) / interval) - 3, int(((t2 - t0) - delay) / interval) + 1
    rel = lambda t: round(t - t_settled)
    stalls = [(e["t"] - e["gap"], e["gap"]) for e in parent if e["ev"] == "stall"]
    beat0 = next((e["t"] for e in parent if e["ev"] == "beat0"), None)
    in_hold = [(rel(s), gap) for s, gap in stalls if gap >= 250 and s < t3 and s + gap > t0]
    row = {"ubo": ubo, "os": os_name, "i": i, "n": n, "ok": lo <= n <= hi,
           "launch_to_page": round(t_page - t_launch), "page_to_settled": round(t_settled - t_page),
           "beat0_rel_settled": rel(beat0) if beat0 else None, "hold_rel_settled": rel(t0),
           "client_up": round(t2 - t0), "stall_ge250_in_hold": in_hold,
           "stalls_ge100_rel_settled": [(rel(s), gap) for s, gap in stalls if gap >= 100 and s < t3]}
    print("KR " + json.dumps(row), flush=True)
    return row


def main() -> int:
    a = argparse.ArgumentParser()
    a.add_argument("--zip", required=True)
    a.add_argument("--runs", type=int, default=8)
    args = a.parse_args()
    with tempfile.TemporaryDirectory(prefix="key-repeat-") as tmp:
        tmp = Path(tmp)
        log = tmp / "parent.log"
        binary = unpack(args.zip, tmp / "build")
        patch_juggler(tmp / "build", log)
        skipped = skipped_identity("driven-key-repeat", sys.platform)
        identities = [o for o in g.REPEAT if o != skipped]
        rows = []
        with g.hidden_display("1920x1080"):
            for i in range(args.runs * 3):
                for os_name in identities:
                    for ubo in (True, False):
                        log.unlink(missing_ok=True)
                        rows.append(report(os_name, i, ubo, *launch(binary, os_name, log, ubo)))
        for ubo in (True, False):
            mine = [r for r in rows if r["ubo"] == ubo]
            print(f"KR-SUMMARY ubo={ubo}: {len(mine)} launches, {sum(bool(r['stall_ge250_in_hold']) for r in mine)} with a "
                  f"250 ms+ parent stall in the first hold, {sum(not r['ok'] for r in mine)} outside the guard's window", flush=True)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
