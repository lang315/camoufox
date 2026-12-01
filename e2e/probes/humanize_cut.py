"""Temporary (#515): the refresh-tick arm's short-gap rate under the old and new cutoff, with a control.

Per fresh launch: myuri's long move (the arm's own), then a control that delivers
mousemoves from a page timer every 8 ms, on the same page and ticks.
"""
import argparse, asyncio, bisect, importlib.util, os, statistics, sys, tempfile
from pathlib import Path
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent)); sys.path.insert(0, str(HERE))
from other_names_stall import unpack  # noqa: E402

a = argparse.ArgumentParser(); a.add_argument("--zip", required=True); a.add_argument("--runs", type=int, default=8)
args = a.parse_args()
TIMER = """() => new Promise(resolve => {
  moves.length = 0; frames.length = 0; let n = 0;
  const id = setInterval(() => { dispatchEvent(new MouseEvent('mousemove')); if (++n === 100) { clearInterval(id); resolve(); } }, 8);
})"""
with tempfile.TemporaryDirectory() as tmp:
    os.environ["CAMOUFOX_EXECUTABLE_PATH"] = str(unpack(args.zip, Path(tmp)))
    path = HERE.parents[1] / "browser/tests/playwright/patches/humanize.py"
    sys.path.insert(0, str(path.parent))
    spec = importlib.util.spec_from_file_location("humanize_guard", path)
    g = importlib.util.module_from_spec(spec); spec.loader.exec_module(g)
    from camoufox.async_api import AsyncCamoufox

    def stats(moves, frames):
        frame = statistics.median(b - a for a, b in zip(frames, frames[1:]))
        gaps = [b - a for a, b in zip(moves, moves[1:])]
        def from_tick(t):
            i = bisect.bisect_left(frames, t)
            return min(abs(frames[j] - t) for j in (i - 1, i) if 0 <= j < len(frames))
        at = sum(from_tick(t) <= g.TICK_MS for t in moves) / len(moves)
        old = sum(x < 0.85 * frame for x in gaps) / len(gaps)
        new = sum(x < frame - 2 * g.TICK_MS for x in gaps) / len(gaps)
        one = sum(g.ONE_FRAME[0] * frame <= x <= g.ONE_FRAME[1] * frame for x in gaps) / len(gaps)
        return (f"{len(moves)} moves, frame {frame:.1f} ms, cutoff {frame - 2 * g.TICK_MS:.1f} ms, at tick {at:.0%} (need {g.AT_TICK:.0%}), "
                f"one frame {one:.0%} (need {g.MIN_ONE_FRAME:.0%}), short old {old:.0%} new {new:.0%} (at most {g.MAX_SHORT:.0%})")

    async def one(fp):
        async with AsyncCamoufox(headless=True, os="linux", humanize=True, fingerprint=fp, i_know_what_im_doing=True,
                                 executable_path=g.EXECUTABLE_PATH) as b:
            page = await b.new_page(viewport={"width": 1000, "height": 700})
            await page.set_content(g.BODY)
            await page.mouse.move(20, 20)
            await page.evaluate(g.FRAMES)
            await page.mouse.move(950, 650)
            real = await page.evaluate("[moves, frames]")
            await page.evaluate(g.FRAMES)
            await page.evaluate(TIMER)
            ctl = await page.evaluate("[moves, frames]")
            return real, ctl

    fp = g.identity()
    for i in range(max(args.runs, 12)):
        real, ctl = asyncio.run(one(fp))
        print(f"launch {i} arm:     {stats(*real)}", flush=True)
        print(f"launch {i} control: {stats(*ctl)}", flush=True)
