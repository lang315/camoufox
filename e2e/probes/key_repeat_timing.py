"""#535 diagnostic: where do the repeats of a held key land, on the client, in the parent and in the page?

    python e2e/probes/key_repeat_timing.py --zip ZIP [--runs N]

Runs driven-key-repeat's arms (its page, holds and bounds) N*3 times per drawable identity and
prints one `KR {json}` line per arm. Each launch of the instrumented build ("patched") is followed
by one of an untouched copy of the same package ("plain", the guard's own page, counts only), so
the two count distributions can be set side by side. Juggler's PageHandler.js in the unpacked build is
patched at run time to log, in the parent, each key command, each repeat timer fire (and when it
was due) and every gap of 40 ms or more in a 10 ms heartbeat. The page logs Date.now() beside
each key event's timeStamp (a repeat's timeStamp is the OS's time, not the arrival) and its own
gaps. Every time is ms since the hold's press was sent, on one wall clock.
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
  beat(); };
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
PAGE = g.PAGE.replace("const seen = [];", "const seen = [], gaps = [];\n"
    "  let last = Date.now();\n"
    "  (function beat() { const n = Date.now(); if (n - last >= 40) { gaps.push([n, n - last]); document.body.dataset.gaps = JSON.stringify(gaps); }"
    " last = n; setTimeout(beat, 5); })();").replace(
    "e.repeat, e.timeStamp]", "e.repeat, e.timeStamp, Date.now()]")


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


def drive(page, marks):
    def hold(arm, key, ms):
        t0 = now(); page.keyboard.down(key); t1 = now(); page.wait_for_timeout(ms); t2 = now(); page.keyboard.up(key); t3 = now()
        marks[arm] = (t0, t1, t2, t3)
    hold("a", "a", g.HOLD)
    hold("Shift", "Shift", g.HOLD)
    page.keyboard.down("b"); page.wait_for_timeout(700); page.keyboard.down("c"); page.wait_for_timeout(700)
    page.keyboard.up("b"); page.keyboard.up("c")
    marks["d"] = (now(),) * 4
    page.keyboard.press("d")
    page.wait_for_timeout(100)
    hold("e", "e", g.HOLD)
    hold("f", "f", g.HOLD)
    page.keyboard.press("x")  # a last command, so the parent flushes its log


def launch(binary, os_name, log, plain):
    from camoufox.sync_api import Camoufox

    prefs = {"privacy.reduceTimerPrecision": False}
    marks = {}
    with Camoufox(executable_path=str(binary), headless=False, os=os_name, firefox_user_prefs=prefs,
                  i_know_what_im_doing=True) as browser:
        page = browser.new_page()
        page.set_content(g.PAGE if plain else PAGE)
        page.click("#field")
        t = time.perf_counter()
        g.settle(page)
        settled = (time.perf_counter() - t) * 1000
        drive(page, marks)
        seen, gaps = page.evaluate("() => [JSON.parse(document.body.dataset.seen || '[]'), JSON.parse(document.body.dataset.gaps || '[]')]")
    parent = [json.loads(l) for l in log.read_text().splitlines()] if log.exists() else []
    return marks, seen, gaps, parent, settled


def report(os_name, i, plain, marks, seen, gaps, parent, settled):
    delay, interval, _ = g.REPEAT[os_name]
    expected = int((g.HOLD - delay) / interval)
    stalls = [(round(e["t"] - e["gap"]), e["gap"]) for e in parent if e["ev"] == "stall"]
    bad = 0
    for arm, (t0, t1, t2, t3) in marks.items():
        key = arm
        downs = [e for e in seen if e[0] == "keydown" and e[1] == key]
        n = len(downs) - 1
        hi = int(((t2 - t0) - delay) / interval) + 1
        row = {"build": "plain" if plain else "patched", "os": os_name, "i": i, "arm": arm, "n": n, "lo": expected - 3, "hi": hi,
               "ok": expected - 3 <= n <= hi if arm in ("a", "f") else None,
               "client": [round(t1 - t0), round(t2 - t0), round(t3 - t0)]}
        if plain:
            bad += row["ok"] is False
            print("KR " + json.dumps(row), flush=True)
            continue
        arrivals = [round(e[4] - t0) for e in downs[1:]]
        row |= {"page_first_last_maxgap": [arrivals[0], arrivals[-1], max([b - a for a, b in zip(arrivals, arrivals[1:])] or [0])] if arrivals else None}
        pe = [e for e in parent if e.get("key") == key and t0 - 100 <= e["t"] <= t3 + 3000]
        fires = [e for e in pe if e["ev"] == "fire"]
        row["parent"] = {
            "cmd_ret": [[e["ev"], e.get("type"), round(e["t"] - t0)] for e in pe if e["ev"] in ("cmd", "ret")],
            "fires": len(fires), "fired_held": sum(e["held"] for e in fires),
            "late_max": max([e["t"] - e["due"] for e in fires] or [0]),
            "fire_span": [round(fires[0]["t"] - t0), round(fires[-1]["t"] - t0)] if fires else None,
        }
        row["stalls_in_hold"] = [(s - round(t0), gap) for s, gap in stalls if t0 - 100 <= s + gap and s <= t3 + 500]
        row["page_gaps"] = [(round(t - gap - t0), round(gap)) for t, gap in gaps if t0 - 100 <= t <= t3 + 500]
        if row["ok"] is False:
            bad += 1
        print("KR " + json.dumps(row), flush=True)
    if not plain:
        print("KR " + json.dumps({"os": os_name, "i": i, "settle_ms": round(settled), "parent_stalls_all": stalls, "bad_arms": bad}), flush=True)
    return bad


def main() -> int:
    a = argparse.ArgumentParser()
    a.add_argument("--zip", required=True)
    a.add_argument("--runs", type=int, default=8)
    args = a.parse_args()
    with tempfile.TemporaryDirectory(prefix="key-repeat-") as tmp:
        tmp = Path(tmp)
        log = tmp / "parent.log"
        binary = unpack(args.zip, tmp / "build")
        plain_binary = unpack(args.zip, tmp / "plain")
        patch_juggler(tmp / "build", log)
        skipped = skipped_identity("driven-key-repeat", sys.platform)
        identities = [o for o in g.REPEAT if o != skipped]
        bad = {False: 0, True: 0}
        total = 0
        with g.hidden_display("1920x1080"):
            for i in range(args.runs * 3):
                for os_name in identities:
                    for plain in (False, True):
                        log.unlink(missing_ok=True)
                        bad[plain] += report(os_name, i, plain, *launch(plain_binary if plain else binary, os_name, log, plain))
                    total += 1
        print(f"KR-SUMMARY {total} launches each: {bad[False]} patched and {bad[True]} plain arms outside the guard's window", flush=True)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
