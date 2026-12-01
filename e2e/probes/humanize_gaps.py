"""Temporary (#515): why gaps under one frame appear in humanize.py's refresh-tick arm."""
import argparse, asyncio, bisect, importlib.util, os, statistics, sys, tempfile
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
    from camoufox.async_api import AsyncCamoufox

    async def one(fp):
        async with AsyncCamoufox(headless=True, os="linux", humanize=True, fingerprint=fp, i_know_what_im_doing=True,
                                 executable_path=g.EXECUTABLE_PATH) as b:
            page = await b.new_page(viewport={"width": 1000, "height": 700})
            await page.set_content(g.BODY)
            await page.mouse.move(20, 20)
            await page.evaluate(g.FRAMES)
            await page.mouse.move(950, 650)
            return await page.evaluate("[moves, frames]")

    fp = g.identity()
    for i in range(max(args.runs, 12)):
        moves, frames = asyncio.run(one(fp))
        frame = statistics.median(b - a for a, b in zip(frames, frames[1:]))
        tick_gaps = [b - a for a, b in zip(frames, frames[1:])]
        idx = [min(range(max(0, bisect.bisect_left(frames, t) - 1), min(len(frames), bisect.bisect_left(frames, t) + 1)),
                   key=lambda j: abs(frames[j] - t)) for t in moves]
        short = same = adj_short = other = 0
        for k in range(len(moves) - 1):
            gap = moves[k + 1] - moves[k]
            if gap >= 0.85 * frame:
                continue
            short += 1
            if idx[k] == idx[k + 1]:
                same += 1
            elif idx[k + 1] - idx[k] == 1 and frames[idx[k + 1]] - frames[idx[k]] < 0.85 * frame:
                adj_short += 1
            else:
                other += 1
        n = len(moves) - 1
        print(f"run {i}: {len(moves)} moves, frame {frame:.1f}, ticks under 0.85 frame apart {sum(t < 0.85 * frame for t in tick_gaps)}/{len(tick_gaps)}; "
              f"short gaps {short}/{n}: same tick {same}, adjacent ticks that are themselves short {adj_short}, other {other}", flush=True)
        sg = sorted(round(moves[k + 1] - moves[k], 1) for k in range(n) if moves[k + 1] - moves[k] < 0.85 * frame)
        print(f"  all short gaps ms: {sg}; under frame - 2*2.5 ms ({frame - 5:.1f}): {sum(x < frame - 5 for x in sg)}/{n}", flush=True)
