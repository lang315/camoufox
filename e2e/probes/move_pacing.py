"""#429 probe: what paces a driven sweep, the parent's timer or the queue ack?

    python3 e2e/probes/move_pacing.py (--binary BIN | --zip ZIP) [--runs 8]

Juggler spaces driven moves at kMoveIntervalMs (8 ms) and each move waits for the
renderer's "mousequeued" ack before page.mouse.move() sends the next. The probe
launches the browser as driven-move-coalescing.py does, with Marionette, and wraps
the handler's steps in the parent, so for each move of a 63-step sweep it reads,
on the parent's clock: the wait for the command's turn, the input gate and
activation, the APZ repaint flush, the timer _sendMove set and the time it took,
the queue-ack round trip, the rest of the command, and the client's round trip to
the next move. The page records its
pointerrawupdate and pointermove times and its requestAnimationFrame ticks, on the
page's clock; the two clocks are never compared. It also times bare 1 ms and 7 ms
parent timers with no input, for the host's timer granularity.
"""

import argparse
import http.server
import os
import statistics
import subprocess
import sys
import tempfile
import threading
import zipfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "e2e"))
sys.path.insert(0, str(ROOT / "browser/tests/playwright/patches"))
from util import build_id, find_binary  # noqa: E402
from helpers import Marionette, free_port, hidden_display, marionette_args, marionette_env  # noqa: E402

STEPS = 63
PAGE = b"""<!doctype html><html><body style="margin:0;width:1200px;height:800px"><script>
  let raws = [], moves = [], ticks = [];
  const keep = () => document.body.dataset.seen = JSON.stringify([raws, moves, ticks]);
  addEventListener('pointerrawupdate', () => { raws.push(performance.now()); keep(); }, true);
  addEventListener('pointermove', (e) => { moves.push([performance.now(), e.getCoalescedEvents().length]); keep(); }, true);
  addEventListener('keydown', () => { raws = []; moves = []; ticks = []; keep(); }, true);
  const frame = (t) => { ticks.push(t); if (ticks.length > 400) ticks.shift(); requestAnimationFrame(frame); };
  requestAnimationFrame(frame);
</script></body></html>"""
SEEN = "() => JSON.parse(document.body.dataset.seen || '[[], [], []]')"
# 60 rows of 100 px. Each click records its target, coordinates, scroll offset and
# the element the page's layout has under those coordinates at that moment.
SCROLL_PAGE = (b"""<!doctype html><html><body style="margin:0"><script>
  const clicks = [];
  addEventListener('click', (e) => {
    clicks.push([e.target.id, e.clientX, e.clientY, scrollY, document.elementFromPoint(e.clientX, e.clientY)?.id]);
    document.body.dataset.clicks = JSON.stringify(clicks);
  }, true);
</script>""" + b"".join(b'<div id="r%d" style="height:100px;background:%s"></div>' % (i, b"#ddd" if i % 2 else b"#fff")
                for i in range(60)) + b"</body></html>")
CLICKS = "() => JSON.parse(document.body.dataset.clicks || '[]')"

# Chrome context. Wraps the handler's steps once and stamps each move as it passes
# them: arrive (beforeDispatch), cmd (handler starts), apz0/apz1 (the APZ repaint
# flush wait, when there is one), enter (_sendMove), send/ack (queue ack), done
# (the command returns). The log lives on the module's class.
INSTALL = """
const {PageHandler} = ChromeUtils.importESModule("resource://gre/modules/juggler/protocol/PageHandler.js");
const {MouseDispatch} = ChromeUtils.importESModule("resource://gre/modules/juggler/input/MouseDispatch.js");
const {Helper} = ChromeUtils.importESModule("resource://gre/modules/juggler/Helper.js");
if (!PageHandler.prototype.__probe) {
  const log = [];
  const clock = performance;  // the chrome window's
  const now = () => clock.now();
  const byParams = new WeakMap();
  let cur = null;
  const wrap = (proto, name, around) => {
    const original = proto[name];
    proto[name] = function (...args) { return around.call(this, original, args); };
  };
  wrap(PageHandler.prototype, 'beforeDispatch', function (original, [method, params]) {
    if (method === 'Page.dispatchMouseEvent' && params.type === 'mousemove') {
      cur = {arrive: now()};
      byParams.set(params, cur);
      log.push(cur);
    }
    return original.call(this, method, params);
  });
  wrap(PageHandler.prototype, 'Page.dispatchMouseEvent', async function (original, [params]) {
    const entry = byParams.get(params);
    if (entry)
      entry.cmd = now();
    try {
      return await original.call(this, params);
    } finally {
      if (entry)
        entry.done = now();
    }
  });
  wrap(Helper.prototype, 'awaitTopicWithin', async function (original, [topic, ms]) {
    const entry = topic === 'apz-repaints-flushed' ? cur : null;
    if (entry)
      entry.apz0 = now();
    // The flush was still requested; only the wait for it is dropped.
    if (topic === 'apz-repaints-flushed' && PageHandler.prototype.__nowait) {
      if (entry)
        entry.apz1 = now();
      return true;
    }
    const result = await original.call(this, topic, ms);
    if (entry)
      entry.apz1 = now();
    return result;
  });
  wrap(PageHandler.prototype, '_sendMove', function (original, args) {
    cur.enter = now();
    cur.want = this._lastMoveAt + 8 - Date.now();
    return original.apply(this, args);
  });
  wrap(MouseDispatch.prototype, 'sendQueuedMove', async function (original, args) {
    const entry = cur;
    entry.send = now();
    const result = await original.apply(this, args);
    entry.ack = now();
    entry.ok = !!result;
    return result;
  });
  PageHandler.prototype.__probe = log;
}
PageHandler.prototype.__probe.length = 0;
return true;
"""
NOWAIT = """
const {PageHandler} = ChromeUtils.importESModule("resource://gre/modules/juggler/protocol/PageHandler.js");
PageHandler.prototype.__nowait = arguments[0];
return true;
"""
READ = """
const {PageHandler} = ChromeUtils.importESModule("resource://gre/modules/juggler/protocol/PageHandler.js");
return JSON.parse(JSON.stringify(PageHandler.prototype.__probe));
"""
# Bare parent timers, one after another, with no input in flight.
TIMERS = """
const {setTimeout} = ChromeUtils.importESModule("resource://gre/modules/Timer.sys.mjs");
const now = () => performance.now();
const done = arguments[arguments.length - 1];
(async () => {
  const out = {};
  for (const ms of [1, 7]) {
    out[ms] = [];
    for (let i = 0; i < 40; i++) {
      const t = now();
      await new Promise(r => setTimeout(r, ms));
      out[ms].push(now() - t);
    }
  }
  done(out);
})().catch(e => done({error: String(e)}));
"""


class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        self.send_response(200)
        self.send_header("Content-Type", "text/html")
        self.end_headers()
        self.wfile.write(SCROLL_PAGE if self.path == "/scroll" else PAGE)


def unpack(zp: str, dest: Path) -> Path:
    if os.name == "nt":
        zipfile.ZipFile(zp).extractall(dest)
    else:  # keeps the executable bits zipfile would drop
        subprocess.run(["unzip", "-q", "-o", zp, "-d", str(dest)], check=True)
    return find_binary(dest)


def med(xs):
    return statistics.median(xs) if xs else float("nan")


def gaps(xs):
    return [b - a for a, b in zip(xs, xs[1:])]


def fmt(xs):
    return " ".join(f"{x:.1f}" for x in xs)


def sweep(page, m, i, label=""):
    page.mouse.move(100, 100)
    page.wait_for_timeout(300)
    page.keyboard.press("Shift")  # the page starts counting afresh
    m.js(INSTALL)  # clears the parent log
    page.mouse.move(100 + STEPS * 5, 100 + STEPS * 2, steps=STEPS)
    log = m.js(READ)
    raws, moves, ticks = page.evaluate(SEEN)
    if moves:
        ticks = [t for t in ticks if t >= moves[0][0] - 50]
    log = [e for e in log if "done" in e]
    # Each phase of a move, in order; together with "client" they make the send gap.
    phases = {
        "turn": [e["cmd"] - e["arrive"] for e in log],
        "gate": [e.get("apz0", e["enter"]) - e["cmd"] for e in log],
        "apz": [e["apz1"] - e["apz0"] if "apz1" in e else 0 for e in log],
        "pre": [e["enter"] - e.get("apz1", e["enter"]) for e in log],
        "timer": [e["send"] - e["enter"] for e in log],
        "ack": [e["ack"] - e["send"] for e in log],
        "tail": [e["done"] - e["ack"] for e in log],
        "client": [b["arrive"] - a["done"] for a, b in zip(log, log[1:])],
    }
    want = [max(e["want"], 0) for e in log]
    sends = gaps([e["send"] for e in log])
    lens = [n for _, n in moves]
    print(f"{label}run {i}: parent moves {len(log)} (unacked {sum(1 for e in log if not e.get('ok'))}, "
          f"apz waits {sum(1 for e in log if 'apz1' in e)}), wait asked {med(want):.1f}, "
          + ", ".join(f"{k} {med(v):.1f}" for k, v in phases.items())
          + f", send gap {med(sends):.1f} ms | page raw {len(raws)} gap {med(gaps(raws)):.1f}, pointermove "
          f"{len(moves)} coalesced {min(lens or [0])}-{max(lens or [0])} median {med(lens)}, "
          f"tick {med(gaps(ticks)):.1f} ms", flush=True)
    if i == 0 and not label:
        print(f"  wait asked:  {fmt(want)}")
        for k, v in phases.items():
            print(f"  {k + ':':12} {fmt(v)}")
        print(f"  send gaps:   {fmt(sends)}")
        print(f"  raw gaps:    {fmt(gaps(raws))}")
        print(f"  move gaps:   {fmt(gaps([t for t, _ in moves]))}")
        print(f"  tick gaps:   {fmt(gaps(ticks))}")
    return [*phases.values(), sends, gaps(raws), gaps(ticks)]


def lands(x, y, dpr=1.25):
    """The CSS point a pointer moved to (x, y) reports: the nearest device pixel."""
    return [round(v * dpr) / dpr for v in (x, y)]


def scroll_checks(page, url, label, trials=4):
    """A click right after a wheel or a smooth scroll the page started: does it land on
    the element the page's layout has under the click, at the point asked for, and
    does an element click hit its element? Returns the number of misses."""
    misses = 0
    cases = [
        ("wheel, then click(300, 350)", lambda: page.mouse.wheel(0, 1200), lambda: page.mouse.click(300, 350), None),
        ("wheel, then click #r25", lambda: page.mouse.wheel(0, 800), lambda: page.click("#r25"), "r25"),
        ("smooth scroll, then click(300, 350)",
         lambda: page.evaluate("() => scrollTo({top: 2000, behavior: 'smooth'})"), lambda: page.mouse.click(300, 350), None),
        ("smooth scroll, then click #r40",
         lambda: page.evaluate("() => scrollTo({top: 3000, behavior: 'smooth'})"), lambda: page.click("#r40"), "r40"),
    ]
    want = lands(300, 350)
    for name, scroll, click, target in cases:
        rows = []
        for _ in range(trials):
            page.goto(url)
            page.mouse.move(300, 300)
            scroll()
            click()
            page.wait_for_timeout(200)
            got = page.evaluate(CLICKS)
            ok = len(got) == 1 and got[0][0] == got[0][4] and (
                got[0][0] == target if target else abs(got[0][1] - want[0]) < 0.5 and abs(got[0][2] - want[1]) < 0.5)
            misses += not ok
            rows.append(("ok " if ok else "MISS ") + (str(got[0]) if len(got) == 1 else f"{len(got)} clicks {got}"))
        print(f"{label} {name}: " + "; ".join(rows), flush=True)
    return misses


def measure(binary: Path, runs: int) -> int:
    from camoufox.sync_api import Camoufox

    server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    port = free_port()
    names = ["turn", "gate", "apz", "pre", "timer", "queue ack", "tail", "client",
             "parent send gap", "page raw gap", "page tick"]
    totals = [[] for _ in names]
    try:
        with hidden_display("1920x1080"), Camoufox(
                executable_path=str(binary), headless=False, os="linux", window=(1000, 600),
                config={"window.devicePixelRatio": 1.25}, i_know_what_im_doing=True,
                args=marionette_args(), env=marionette_env(), firefox_user_prefs={"marionette.port": port}) as browser:
            page = browser.new_page()
            page.goto(f"http://127.0.0.1:{server.server_address[1]}/")
            m = Marionette(port)
            try:
                try:
                    bare = m.call("WebDriver:ExecuteAsyncScript", {"script": TIMERS, "args": []})["value"]
                except RuntimeError as e:
                    bare = {"error": str(e)[:300]}
                for ms, xs in bare.items():
                    if ms == "error":
                        print(f"bare parent timers failed: {xs}")
                    else:
                        print(f"bare parent setTimeout({ms}): median {med(xs):.1f}, min {min(xs):.1f}, max {max(xs):.1f} ms")
                for i in range(runs):
                    for total, xs in zip(totals, sweep(page, m, i)):
                        total.extend(xs)
                # The same sweep with the flush requested but its wait dropped: what the
                # page gets when nothing holds a move for the chrome's paint.
                m.call("WebDriver:ExecuteScript", {"script": NOWAIT, "args": [True]})
                for i in range(max(runs // 2, 1)):
                    sweep(page, m, i, label="no flush wait, ")
                base = f"http://127.0.0.1:{server.server_address[1]}/scroll"
                missed = {"no flush wait": scroll_checks(page, base, "no flush wait:")}
                m.call("WebDriver:ExecuteScript", {"script": NOWAIT, "args": [False]})
                missed["flush wait"] = scroll_checks(page, base, "flush wait:")
                print(f"scroll checks, misses: {missed}")
            finally:
                m.close()
    finally:
        server.shutdown()
    for name, xs in zip(names, totals):
        if xs:
            q = statistics.quantiles(xs, n=10)
            print(f"all runs, {name}: median {med(xs):.1f}, p10 {q[0]:.1f}, p90 {q[-1]:.1f} ms (n={len(xs)})")
    return 0


def main() -> int:
    a = argparse.ArgumentParser()
    src = a.add_mutually_exclusive_group(required=True)
    src.add_argument("--binary")
    src.add_argument("--zip")
    a.add_argument("--runs", type=int, default=8)
    args = a.parse_args()
    with tempfile.TemporaryDirectory(prefix="pacing-probe-") as tmp:
        binary = unpack(args.zip, Path(tmp)) if args.zip else Path(args.binary)
        print(f"binary: {binary}  BuildID={build_id(binary)}  host={sys.platform}", flush=True)
        return measure(binary, args.runs)


if __name__ == "__main__":
    raise SystemExit(main())
